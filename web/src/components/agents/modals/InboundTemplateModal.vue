<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { AlertTriangle, CheckCircle2, Loader2, ShieldCheck } from '@lucide/vue';
import { request } from '@/lib/http.js';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { formatPublicHost } from '../constants.js';
import type { CertInfo, WorkerInfo } from '../types.js';

interface TemplatePresetMeta {
  id: string;
  label: string;
  desc: string;
  certMode: 'none' | 'selfsigned' | 'required';
}

const props = defineProps<{
  show: boolean;
  workers: WorkerInfo[];
  defaultWorkerIds?: string[];
  hideIp?: boolean;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  deployed: [message: string];
  'open-cloudflare-certs': [];
  flash: [message: string, isError?: boolean];
}>();

const TEMPLATE_PRESETS: TemplatePresetMeta[] = [
  { id: 'reality-vision', label: 'VLESS + REALITY (24443)', desc: 'TCP Raw + Vision，直连抗封锁主力', certMode: 'none' },
  { id: 'xhttp-reality', label: 'VLESS + XHTTP + REALITY (24444)', desc: 'XHTTP 分片传输 + REALITY', certMode: 'none' },
  { id: 'hysteria2', label: 'Hysteria2 (8443 UDP)', desc: 'sing-box QUIC，弱网高吞吐（支持自签或绑定证书）', certMode: 'selfsigned' },
  { id: 'tuic', label: 'TUIC v5 (9443 UDP)', desc: 'sing-box BBR + QUIC h3（支持自签或绑定证书）', certMode: 'selfsigned' },
  { id: 'anytls', label: 'AnyTLS (10443 TCP)', desc: 'sing-box 抗 TLS-in-TLS 指纹特征（支持自签或绑定证书）', certMode: 'selfsigned' },
  { id: 'ws-tls-cf', label: 'VLESS + WS + TLS (443)', desc: '适配 Cloudflare CDN 过墙，需主机已安装匹配 TLS 证书', certMode: 'required' },
  { id: 'httpupgrade-tls-cf', label: 'VLESS + HTTPUpgrade + TLS (2053)', desc: '轻量级 CDN 升级传输，需主机已安装匹配 TLS 证书', certMode: 'required' },
];

const deploying = ref(false);
const form = reactive({
  workerIds: [] as string[],
  presets: ['reality-vision', 'hysteria2'] as string[],
  tlsServerName: '',
  shareHost: '',
});

watch(
  () => props.show,
  (open) => {
    if (!open) return;
    if (props.defaultWorkerIds && props.defaultWorkerIds.length > 0) {
      form.workerIds = [...props.defaultWorkerIds];
    } else if (props.workers.length > 0) {
      form.workerIds = [props.workers[0].id];
    } else {
      form.workerIds = [];
    }
    if (form.presets.length === 0) {
      form.presets = ['reality-vision', 'hysteria2'];
    }
    form.tlsServerName = '';
    form.shareHost = '';
  },
);

function getUsableCerts(wk?: WorkerInfo | null): CertInfo[] {
  if (!wk?.certs?.length) return [];
  return wk.certs.filter((c) => Boolean(c.certFile?.trim()) && Boolean(c.keyFile?.trim()) && (c.daysLeft ?? 0) >= 0);
}

function certMatchesDomain(certDomain: string, sni: string): boolean {
  const cd = certDomain.trim().toLowerCase();
  const target = sni.trim().toLowerCase();
  if (!cd || !target) return false;
  if (cd === target) return true;
  if (cd.startsWith('*.')) {
    const suffix = cd.slice(1); // ".example.com"
    if (target.endsWith(suffix)) {
      const sub = target.slice(0, target.length - suffix.length);
      return Boolean(sub) && !sub.includes('.');
    }
  }
  return false;
}

function matchWorkerCert(
  wk: WorkerInfo,
  rawSNI: string,
): { ok: boolean; certDomain?: string; resolvedSni?: string; reason?: string } {
  const usable = getUsableCerts(wk);
  if (usable.length === 0) {
    return { ok: false, reason: '未检测到可用 TLS 证书' };
  }
  const sni = rawSNI.trim().toLowerCase();
  if (sni) {
    const exact = usable.find((c) => c.domain.trim().toLowerCase() === sni);
    if (exact) {
      return { ok: true, certDomain: exact.domain, resolvedSni: sni };
    }
    const wildcard = usable.find((c) => certMatchesDomain(c.domain, sni));
    if (wildcard) {
      return { ok: true, certDomain: wildcard.domain, resolvedSni: sni };
    }
    return {
      ok: false,
      reason: `已有证书（${usable.map((c) => c.domain).join(', ')}）不匹配域名 ${sni}`,
    };
  }
  const firstExact = usable.find((c) => c.domain.trim() && !c.domain.trim().startsWith('*.'));
  if (firstExact) {
    return {
      ok: true,
      certDomain: firstExact.domain,
      resolvedSni: firstExact.domain.trim().toLowerCase(),
    };
  }
  return {
    ok: false,
    reason: `仅存在泛域名证书（${usable.map((c) => c.domain).join(', ')}），请在下方填写具体子域名 SNI`,
  };
}

const hasCertRequiredPreset = computed(() =>
  form.presets.some((id) => TEMPLATE_PRESETS.find((p) => p.id === id)?.certMode === 'required'),
);

const selectedWorkers = computed(() =>
  form.workerIds.map((id) => props.workers.find((w) => w.id === id)).filter((w): w is WorkerInfo => Boolean(w)),
);

const certCheckResults = computed(() =>
  selectedWorkers.value.map((wk) => ({
    workerId: wk.id,
    workerName: wk.name,
    ...matchWorkerCert(wk, form.tlsServerName),
  })),
);

const certIssues = computed(() => {
  if (!hasCertRequiredPreset.value) return [];
  return certCheckResults.value.filter((r) => !r.ok);
});

const quickCertDomains = computed(() => {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const wk of selectedWorkers.value) {
    for (const c of getUsableCerts(wk)) {
      const d = c.domain.trim();
      if (d && !seen.has(d)) {
        seen.add(d);
        out.push(d);
      }
    }
  }
  return out;
});

function applyQuickDomain(domain: string) {
  if (domain.startsWith('*.')) {
    form.tlsServerName = `node.${domain.slice(2)}`;
  } else {
    form.tlsServerName = domain;
  }
}

function toggleWorker(id: string) {
  if (form.workerIds.includes(id)) {
    form.workerIds = form.workerIds.filter((x) => x !== id);
  } else {
    form.workerIds = [...form.workerIds, id];
  }
}

function togglePreset(id: string) {
  if (form.presets.includes(id)) {
    form.presets = form.presets.filter((x) => x !== id);
  } else {
    form.presets = [...form.presets, id];
  }
}

async function deployTemplates() {
  if (form.workerIds.length === 0) {
    emit('flash', '请选择至少一台目标主机', true);
    return;
  }
  if (form.presets.length === 0) {
    emit('flash', '请选择至少一个入站模板预设', true);
    return;
  }
  if (certIssues.value.length > 0) {
    const first = certIssues.value[0];
    emit('flash', `证书校验未通过（${first.workerName}：${first.reason}）`, true);
    return;
  }
  deploying.value = true;
  try {
    const res = await request<{
      success: boolean;
      createdInbounds?: Array<{ id: string }>;
      skipped?: string[];
      syncedCount?: number;
      error?: string;
    }>('/api/agent/inbounds/deploy-template', {
      method: 'POST',
      body: JSON.stringify({
        workerIds: form.workerIds,
        presets: form.presets,
        tlsServerName: form.tlsServerName.trim() || undefined,
        shareHost: form.shareHost.trim() || undefined,
      }),
    });
    if (!res.success) {
      emit('flash', res.error || '部署模板失败', true);
      return;
    }
    const count = res.createdInbounds?.length ?? 0;
    const skipNote = res.skipped && res.skipped.length > 0 ? `（跳过 ${res.skipped.length} 项）` : '';
    emit('update:show', false);
    emit(
      'deployed',
      `已批量部署 ${count} 条入站${skipNote}，并同步更新 MiHub 节点（${res.syncedCount ?? 0} 条）`,
    );
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    deploying.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="xl">
      <DialogHeader>
        <DialogTitle>一键套用入站模板组</DialogTitle>
        <p class="text-xs text-fg-muted mt-0.5">
          自动生成密钥与避让已占端口，将标准化协议栈批量部署到所选主机（按规则自动授权的用户将自动继承）
        </p>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
        <!-- Target Hosts -->
        <div class="space-y-2">
          <div class="flex items-center justify-between gap-2">
            <span class="font-semibold text-fg">1. 选择目标主机 ({{ form.workerIds.length }}/{{ workers.length }})</span>
            <div class="flex items-center gap-2">
              <button
                type="button"
                class="text-[11px] text-fg-muted hover:text-fg hover:underline"
                @click="form.workerIds = workers.map((w) => w.id)"
              >
                全选主机
              </button>
              <button
                type="button"
                class="text-[11px] text-fg-muted hover:text-fg hover:underline"
                @click="form.workerIds = []"
              >
                清空
              </button>
            </div>
          </div>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 max-h-40 overflow-y-auto">
            <label
              v-for="wk in workers"
              :key="wk.id"
              class="flex items-center justify-between gap-2 rounded-md border px-3 py-2 cursor-pointer transition-colors"
              :class="
                form.workerIds.includes(wk.id)
                  ? 'border-line-strong bg-active/60'
                  : 'border-line bg-inset/40 hover:border-line-strong'
              "
            >
              <div class="flex items-center gap-2 min-w-0">
                <Checkbox
                  :model-value="form.workerIds.includes(wk.id)"
                  @update:model-value="toggleWorker(wk.id)"
                />
                <span class="font-medium text-fg truncate">{{ wk.name }}</span>
              </div>
              <div class="flex items-center gap-1.5 shrink-0">
                <span
                  class="px-1.5 py-0.5 rounded border text-[10px] font-mono"
                  :class="
                    getUsableCerts(wk).length > 0
                      ? 'border-status-success-border bg-status-success-bg text-status-success'
                      : 'border-line bg-hover text-fg-muted'
                  "
                  :title="
                    getUsableCerts(wk).length > 0
                      ? `可用证书: ${getUsableCerts(wk).map((c) => `${c.domain} (${c.daysLeft}天)`).join(', ')}`
                      : '该主机尚未同步或签发 TLS 证书'
                  "
                >
                  {{ getUsableCerts(wk).length > 0 ? `${getUsableCerts(wk).length} 张证书` : '无证书' }}
                </span>
                <span class="font-mono text-[11px] text-fg-muted">
                  {{ formatPublicHost(wk.publicHost, Boolean(hideIp)) }}
                </span>
              </div>
            </label>
          </div>
        </div>

        <!-- Presets -->
        <div class="space-y-2">
          <span class="font-semibold text-fg block">2. 选择要部署的协议栈 ({{ form.presets.length }})</span>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
            <label
              v-for="p in TEMPLATE_PRESETS"
              :key="p.id"
              class="flex items-start gap-2.5 rounded-md border px-3 py-2.5 cursor-pointer transition-colors"
              :class="
                form.presets.includes(p.id)
                  ? 'border-line-strong bg-active/60'
                  : 'border-line bg-inset/40 hover:border-line-strong'
              "
            >
              <Checkbox
                :model-value="form.presets.includes(p.id)"
                class="mt-0.5"
                @update:model-value="togglePreset(p.id)"
              />
              <div class="min-w-0 flex-1">
                <div class="flex items-center justify-between gap-1.5 flex-wrap">
                  <span class="font-medium text-fg">{{ p.label }}</span>
                  <span
                    class="px-1.5 py-0.5 rounded border text-[10px] font-medium shrink-0"
                    :class="
                      p.certMode === 'required'
                        ? 'border-amber-500/35 bg-amber-500/10 text-amber-500 dark:text-amber-400'
                        : p.certMode === 'selfsigned'
                          ? 'border-sky-500/30 bg-sky-500/10 text-sky-600 dark:text-sky-400'
                          : 'border-line bg-hover text-fg-muted'
                    "
                  >
                    {{ p.certMode === 'required' ? '需有效证书' : p.certMode === 'selfsigned' ? '自动自签' : '免证书' }}
                  </span>
                </div>
                <div class="text-[11px] text-fg-muted mt-0.5">{{ p.desc }}</div>
              </div>
            </label>
          </div>
        </div>

        <!-- TLS Certificate Preflight Banner -->
        <div
          v-if="hasCertRequiredPreset && form.workerIds.length > 0 && certIssues.length > 0"
          class="rounded-md border border-status-danger-border bg-status-danger-bg px-3 py-2.5 space-y-2"
        >
          <div class="flex flex-col sm:flex-row sm:items-start sm:justify-between gap-2.5">
            <div class="flex items-start gap-2">
              <AlertTriangle class="h-4 w-4 text-status-danger shrink-0 mt-0.5" />
              <div class="space-y-1">
                <p class="font-semibold text-status-danger">
                  所选模板包含需真实 TLS 证书的协议（WS+TLS / HTTPUpgrade+TLS），以下主机未满足证书要求：
                </p>
                <ul class="space-y-0.5 text-[11px] text-fg">
                  <li v-for="issue in certIssues" :key="issue.workerId">
                    <span class="font-medium">{{ issue.workerName }}</span>：{{ issue.reason }}
                  </li>
                </ul>
              </div>
            </div>
            <button
              type="button"
              class="inline-flex h-7 px-2.5 items-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-surface text-[11px] font-medium text-fg hover:bg-hover transition-colors shrink-0"
              @click="emit('open-cloudflare-certs')"
            >
              <ShieldCheck class="h-3.5 w-3.5" />
              去签发 / 推送证书
            </button>
          </div>
        </div>

        <div
          v-else-if="hasCertRequiredPreset && form.workerIds.length > 0 && certIssues.length === 0"
          class="rounded-md border border-status-success-border bg-status-success-bg px-3 py-2 flex items-start gap-2 text-[11px] text-status-success"
        >
          <CheckCircle2 class="h-4 w-4 shrink-0 mt-0.5" />
          <div class="space-y-0.5">
            <div class="font-semibold">证书预检通过，部署时将自动绑定对应主机证书与域名：</div>
            <div class="flex flex-wrap gap-x-3 gap-y-0.5 text-fg">
              <span v-for="res in certCheckResults" :key="res.workerId">
                {{ res.workerName }} → <span class="font-mono">{{ res.certDomain }}</span>
                <span v-if="res.resolvedSni && res.resolvedSni !== res.certDomain" class="text-fg-muted">
                  (SNI: {{ res.resolvedSni }})
                </span>
              </span>
            </div>
          </div>
        </div>

        <!-- Optional Overrides -->
        <div class="border-t border-line pt-3 grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div class="space-y-1.5">
            <label class="block space-y-1">
              <span class="block text-fg-muted">
                可选 TLS ServerName (SNI)
                <span v-if="hasCertRequiredPreset" class="text-fg-subtle">（泛域名证书必填）</span>
              </span>
              <input
                v-model="form.tlsServerName"
                type="text"
                placeholder="如 cdn.example.com（精确证书可留空自动匹配）"
                class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
              />
            </label>
            <div v-if="quickCertDomains.length > 0" class="flex flex-wrap items-center gap-1 text-[11px]">
              <span class="text-fg-subtle">主机已有证书：</span>
              <button
                v-for="d in quickCertDomains"
                :key="d"
                type="button"
                class="px-1.5 py-0.5 rounded border border-line bg-inset hover:border-line-strong hover:bg-hover font-mono text-fg-muted hover:text-fg transition-colors"
                :title="d.startsWith('*.') ? `点击填入示例子域名 node.${d.slice(2)}` : `点击填入 ${d}`"
                @click="applyQuickDomain(d)"
              >
                {{ d }}
              </button>
            </div>
          </div>
          <label class="space-y-1">
            <span class="block text-fg-muted">可选分享覆盖域名 (ShareHost)</span>
            <input
              v-model="form.shareHost"
              type="text"
              placeholder="如 NAT 域名或优选域名（留空用主机地址）"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>
        </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">取消</Button>
        <Button
          :disabled="deploying || form.workerIds.length === 0 || form.presets.length === 0 || certIssues.length > 0"
          type="button"
          variant="primary"
          @click="deployTemplates"
        >
          <Loader2 v-if="deploying" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ deploying ? '部署中...' : '一键部署入站' }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
