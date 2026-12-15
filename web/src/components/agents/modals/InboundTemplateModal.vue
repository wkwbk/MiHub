<script lang="ts" setup>
import { computed, reactive, ref, watch } from 'vue';
import { AlertTriangle, CheckCircle2, Loader2, ShieldCheck, Wifi, WifiOff } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { deployAgentInboundTemplate } from '@/lib/agent-api.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import { BLURRED_IP_CLASS, getPublicHostText } from '../constants.js';
import type { CertInfo, WorkerInfo } from '../types.js';
import { certMatchesDomain, getCertCandidateDomains } from './inbound-editor/useInboundEditorForm.js';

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

const { t } = useI18n();

const templatePresets = computed<TemplatePresetMeta[]>(() => [
  {
    id: 'reality-vision',
    label: 'VLESS + REALITY (24443)',
    desc: t('agents.modals.inboundTemplate.presetRealityVisionDesc'),
    certMode: 'none',
  },
  {
    id: 'xhttp-reality',
    label: 'VLESS + XHTTP + REALITY (24444)',
    desc: t('agents.modals.inboundTemplate.presetXhttpRealityDesc'),
    certMode: 'none',
  },
  {
    id: 'hysteria2',
    label: 'Hysteria2 (8443 UDP)',
    desc: t('agents.modals.inboundTemplate.presetHysteria2Desc'),
    certMode: 'selfsigned',
  },
  {
    id: 'tuic',
    label: 'TUIC v5 (9443 UDP)',
    desc: t('agents.modals.inboundTemplate.presetTuicDesc'),
    certMode: 'selfsigned',
  },
  {
    id: 'anytls',
    label: 'AnyTLS (10443 TCP)',
    desc: t('agents.modals.inboundTemplate.presetAnytlsDesc'),
    certMode: 'selfsigned',
  },
  {
    id: 'ws-tls-cf',
    label: 'VLESS + WS + TLS (443)',
    desc: t('agents.modals.inboundTemplate.presetWsTlsCfDesc'),
    certMode: 'required',
  },
  {
    id: 'httpupgrade-tls-cf',
    label: 'VLESS + HTTPUpgrade + TLS (2053)',
    desc: t('agents.modals.inboundTemplate.presetHttpupgradeTlsCfDesc'),
    certMode: 'required',
  },
]);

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
  { immediate: true },
);

function getUsableCerts(wk?: WorkerInfo | null): CertInfo[] {
  if (!wk?.certs?.length) return [];
  return wk.certs.filter((c) => Boolean(c.certFile?.trim()) && Boolean(c.keyFile?.trim()) && (c.daysLeft ?? 0) >= 0);
}

function matchWorkerCert(
  wk: WorkerInfo,
  rawSNI: string,
): { ok: boolean; certDomain?: string; resolvedSni?: string; reason?: string } {
  const usable = getUsableCerts(wk);
  if (usable.length === 0) {
    return { ok: false, reason: t('agents.modals.inboundTemplate.noUsableCert') };
  }
  const allCandidates = Array.from(
    new Set(usable.flatMap((c) => getCertCandidateDomains(c))),
  );
  const sni = rawSNI.trim().toLowerCase();
  if (sni) {
    const exact = usable.find((c) => getCertCandidateDomains(c).some((d) => d.toLowerCase() === sni));
    if (exact) {
      return { ok: true, certDomain: exact.domain, resolvedSni: sni };
    }
    const wildcard = usable.find((c) => getCertCandidateDomains(c).some((d) => certMatchesDomain(d, sni)));
    if (wildcard) {
      return { ok: true, certDomain: wildcard.domain, resolvedSni: sni };
    }
    return {
      ok: false,
      reason: t('agents.modals.inboundTemplate.certDomainMismatch', {
        domains: allCandidates.join(', '),
        sni,
      }),
    };
  }
  for (const cert of usable) {
    const firstExact = getCertCandidateDomains(cert).find((d) => d && !d.startsWith('*.'));
    if (firstExact) {
      return {
        ok: true,
        certDomain: cert.domain,
        resolvedSni: firstExact.toLowerCase(),
      };
    }
  }
  return {
    ok: false,
    reason: t('agents.modals.inboundTemplate.wildcardCertNeedSni', {
      domains: allCandidates.join(', '),
    }),
  };
}

const hasCertRequiredPreset = computed(() =>
  form.presets.some((id) => templatePresets.value.find((p) => p.id === id)?.certMode === 'required'),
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
      for (const d of getCertCandidateDomains(c)) {
        const lower = d.toLowerCase();
        if (d && !seen.has(lower)) {
          seen.add(lower);
          out.push(d);
        }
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
    emit('flash', t('agents.modals.inboundTemplate.selectWorkerRequired'), true);
    return;
  }
  if (form.presets.length === 0) {
    emit('flash', t('agents.modals.inboundTemplate.selectPresetRequired'), true);
    return;
  }
  if (certIssues.value.length > 0) {
    const first = certIssues.value[0];
    emit(
      'flash',
      t('agents.modals.inboundTemplate.certCheckFailed', {
        workerName: first.workerName,
        reason: first.reason || '',
      }),
      true,
    );
    return;
  }
  deploying.value = true;
  try {
    const res = await deployAgentInboundTemplate<{
      success: boolean;
      createdInbounds?: Array<{ id: string }>;
      skipped?: string[];
      syncedCount?: number;
      error?: string;
    }>({
      workerIds: form.workerIds,
      presets: form.presets,
      tlsServerName: form.tlsServerName.trim() || undefined,
      shareHost: form.shareHost.trim() || undefined,
    });
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.inboundTemplate.deployFailed'), true);
      return;
    }
    const count = res.createdInbounds?.length ?? 0;
    const skipNote =
      res.skipped && res.skipped.length > 0
        ? t('agents.modals.inboundTemplate.skippedSuffix', { count: res.skipped.length })
        : '';
    emit('update:show', false);
    emit(
      'deployed',
      t('agents.modals.inboundTemplate.deploySuccess', {
        count,
        skipNote,
        synced: res.syncedCount ?? 0,
      }),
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
        <DialogTitle>{{ t('agents.modals.inboundTemplate.title') }}</DialogTitle>
        <p class="text-xs text-fg-muted mt-0.5">
          {{ t('agents.modals.inboundTemplate.subtitle') }}
        </p>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
          <!-- Target Hosts -->
          <div class="space-y-2">
            <div class="flex items-center justify-between gap-2">
              <span class="font-semibold text-fg">{{
                t('agents.modals.inboundTemplate.step1Workers', {
                  selected: form.workerIds.length,
                  total: workers.length,
                })
              }}</span>
              <div class="flex items-center gap-2">
                <button
                  class="text-[11px] text-fg-muted hover:text-fg hover:underline"
                  type="button"
                  @click="form.workerIds = workers.map((w) => w.id)"
                >
                  {{ t('agents.modals.inboundTemplate.selectAllWorkers') }}
                </button>
                <button
                  class="text-[11px] text-fg-muted hover:text-fg hover:underline"
                  type="button"
                  @click="form.workerIds = []"
                >
                  {{ t('agents.modals.inboundTemplate.clear') }}
                </button>
              </div>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 max-h-40 overflow-y-auto">
              <label
                v-for="wk in workers"
                :key="wk.id"
                :class="
                  form.workerIds.includes(wk.id)
                    ? 'border-line-strong bg-active/60'
                    : 'border-line bg-inset/40 hover:border-line-strong'
                "
                class="flex items-center justify-between gap-2 rounded-md border px-3 py-2 cursor-pointer transition-colors"
              >
                <div class="flex items-center gap-2 min-w-0">
                  <Checkbox :model-value="form.workerIds.includes(wk.id)" @update:model-value="toggleWorker(wk.id)" />
                  <Wifi
                    v-if="wk.online"
                    :title="t('agents.telemetry.online')"
                    aria-hidden="true"
                    class="h-3.5 w-3.5 text-emerald-500 shrink-0"
                  />
                  <WifiOff
                    v-else
                    :title="t('agents.telemetry.offline')"
                    aria-hidden="true"
                    class="h-3.5 w-3.5 text-fg-muted shrink-0"
                  />
                  <CountryFlag :code="wk.region" size="xs" />
                  <span :class="wk.online ? 'text-fg' : 'text-fg-muted'" class="font-medium truncate">{{ wk.name }}</span>
                </div>
                <div class="flex items-center gap-1.5 shrink-0">
                  <span
                    :class="
                      getUsableCerts(wk).length > 0
                        ? 'border-status-success-border bg-status-success-bg text-status-success'
                        : 'border-line bg-hover text-fg-muted'
                    "
                    :title="
                      getUsableCerts(wk).length > 0
                        ? t('agents.modals.inboundTemplate.usableCertsTitle', {
                            list: getUsableCerts(wk)
                              .map(
                                (c) =>
                                  `${c.domain} (${t('agents.modals.inboundTemplate.daysLeftSuffix', { days: c.daysLeft })})`,
                              )
                              .join(', '),
                          })
                        : t('agents.modals.inboundTemplate.noCertSyncedTitle')
                    "
                    class="px-1.5 py-0.5 rounded border text-[10px] font-mono"
                  >
                    {{
                      getUsableCerts(wk).length > 0
                        ? t('agents.modals.inboundTemplate.certCountBadge', { count: getUsableCerts(wk).length })
                        : t('agents.modals.inboundTemplate.noCertBadge')
                    }}
                  </span>
                  <span
                    :class="hideIp && wk.publicHost?.trim() ? BLURRED_IP_CLASS : ''"
                    class="font-mono text-[11px] text-fg-muted"
                  >
                    {{ getPublicHostText(wk.publicHost) }}
                  </span>
                </div>
              </label>
            </div>
          </div>

          <!-- Presets -->
          <div class="space-y-2">
            <span class="font-semibold text-fg block">{{
              t('agents.modals.inboundTemplate.step2Presets', { count: form.presets.length })
            }}</span>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <label
                v-for="p in templatePresets"
                :key="p.id"
                :class="
                  form.presets.includes(p.id)
                    ? 'border-line-strong bg-active/60'
                    : 'border-line bg-inset/40 hover:border-line-strong'
                "
                class="flex items-start gap-2.5 rounded-md border px-3 py-2.5 cursor-pointer transition-colors"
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
                      :class="
                        p.certMode === 'required'
                          ? 'border-amber-500/35 bg-amber-500/10 text-amber-500 dark:text-amber-400'
                          : p.certMode === 'selfsigned'
                            ? 'border-sky-500/30 bg-sky-500/10 text-sky-600 dark:text-sky-400'
                            : 'border-line bg-hover text-fg-muted'
                      "
                      class="px-1.5 py-0.5 rounded border text-[10px] font-medium shrink-0"
                    >
                      {{
                        p.certMode === 'required'
                          ? t('agents.modals.inboundTemplate.certModeRequired')
                          : p.certMode === 'selfsigned'
                            ? t('agents.modals.inboundTemplate.certModeSelfsigned')
                            : t('agents.modals.inboundTemplate.certModeNone')
                      }}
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
                    {{ t('agents.modals.inboundTemplate.certBannerTitle') }}
                  </p>
                  <ul class="space-y-0.5 text-[11px] text-fg">
                    <li v-for="issue in certIssues" :key="issue.workerId">
                      <span class="font-medium">{{ issue.workerName }}</span>：{{ issue.reason }}
                    </li>
                  </ul>
                </div>
              </div>
              <button
                class="inline-flex h-7 px-2.5 items-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-surface text-[11px] font-medium text-fg hover:bg-hover transition-colors shrink-0"
                type="button"
                @click="emit('open-cloudflare-certs')"
              >
                <ShieldCheck class="h-3.5 w-3.5" />
                {{ t('agents.modals.inboundTemplate.goIssueCerts') }}
              </button>
            </div>
          </div>

          <div
            v-else-if="hasCertRequiredPreset && form.workerIds.length > 0 && certIssues.length === 0"
            class="rounded-md border border-status-success-border bg-status-success-bg px-3 py-2 flex items-start gap-2 text-[11px] text-status-success"
          >
            <CheckCircle2 class="h-4 w-4 shrink-0 mt-0.5" />
            <div class="space-y-0.5">
              <div class="font-semibold">{{ t('agents.modals.inboundTemplate.certPreflightPass') }}</div>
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
                  {{ t('agents.modals.inboundTemplate.optionalSni') }}
                  <span v-if="hasCertRequiredPreset" class="text-fg-subtle">{{
                    t('agents.modals.inboundTemplate.wildcardRequiredHint')
                  }}</span>
                </span>
                <input
                  v-model="form.tlsServerName"
                  :placeholder="t('agents.modals.inboundTemplate.sniPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
              <div v-if="quickCertDomains.length > 0" class="flex flex-wrap items-center gap-1 text-[11px]">
                <span class="text-fg-subtle">{{ t('agents.modals.inboundTemplate.workerExistingCerts') }}</span>
                <button
                  v-for="d in quickCertDomains"
                  :key="d"
                  :title="
                    d.startsWith('*.')
                      ? t('agents.modals.inboundTemplate.clickFillWildcardTitle', { domain: d.slice(2) })
                      : t('agents.modals.inboundTemplate.clickFillDomainTitle', { domain: d })
                  "
                  class="px-1.5 py-0.5 rounded border border-line bg-inset hover:border-line-strong hover:bg-hover font-mono text-fg-muted hover:text-fg transition-colors"
                  type="button"
                  @click="applyQuickDomain(d)"
                >
                  {{ d }}
                </button>
              </div>
            </div>
            <label class="space-y-1">
              <span class="block text-fg-muted">{{ t('agents.modals.inboundTemplate.optionalShareHost') }}</span>
              <input
                v-model="form.shareHost"
                :placeholder="t('agents.modals.inboundTemplate.shareHostPlaceholder')"
                class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                type="text"
              />
            </label>
          </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.inboundTemplate.cancel') }}
        </Button>
        <Button
          :disabled="deploying || form.workerIds.length === 0 || form.presets.length === 0 || certIssues.length > 0"
          type="button"
          variant="primary"
          @click="deployTemplates"
        >
          <Loader2 v-if="deploying" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{
            deploying ? t('agents.modals.inboundTemplate.deploying') : t('agents.modals.inboundTemplate.deployAction')
          }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
