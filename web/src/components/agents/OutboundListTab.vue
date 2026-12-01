<script setup lang="ts">
import { reactive, ref } from 'vue';
import { Activity, Zap } from '@lucide/vue';
import { request } from '@/lib/http.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import {
  OUTBOUND_IP_STRATEGY_OPTIONS,
  OUTBOUND_PROTOCOL_OPTIONS,
  countryCodeToFlag,
  formatIPStrategyLabel,
  formatLatencyBadgeClass,
  splitCommaList,
} from './constants.js';
import type { OutboundSpec, OutboundTestResult, WorkerInfo } from './types.js';

const props = defineProps<{
  worker: WorkerInfo | null;
  outbounds: OutboundSpec[];
}>();

const emit = defineEmits<{
  'update:outbounds': [outbounds: OutboundSpec[]];
  flash: [message: string, isError?: boolean];
}>();

const importOutboundUri = ref('');
const importOutboundTag = ref('');
const importOutboundRemark = ref('');
const importOutboundDefault = ref(false);
const savingOutbound = ref(false);
const showManualOutboundForm = ref(false);
const testingTag = ref('');
const testingAll = ref(false);
const localTests = ref<Record<string, OutboundTestResult>>({});

function getWorkerOutboundTest(ob: OutboundSpec): OutboundTestResult | undefined {
  return localTests.value[ob.tag] || ob.lastTest;
}

async function testWorkerOutbounds(tags?: string[]) {
  const wk = props.worker;
  if (!wk) return;
  if (tags?.length === 1) {
    testingTag.value = tags[0];
  } else {
    testingAll.value = true;
  }
  try {
    const res = await request<{ success: boolean; results?: OutboundTestResult[]; error?: string }>(
      `/api/agent/workers/${encodeURIComponent(wk.id)}/outbounds/test`,
      { method: 'POST', body: JSON.stringify({ tags: tags || [] }) },
    );
    if (!res.success) {
      emit('flash', res.error || '出站测速失败', true);
      return;
    }
    const next = { ...localTests.value };
    for (const r of res.results || []) {
      next[r.tag] = r;
    }
    localTests.value = next;
    const okCount = (res.results || []).filter((r) => r.ok).length;
    emit('flash', `主机 ${wk.name} 出站检测完成：${okCount}/${(res.results || []).length} 可用`);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    testingTag.value = '';
    testingAll.value = false;
  }
}

const manualOutbound = reactive({
  protocol: 'socks' as 'socks' | 'wireguard' | 'freedom' | 'blackhole',
  tag: '',
  remark: '',
  isDefault: false,
  domainStrategy: 'auto',
  socksHost: '',
  socksPort: 1080,
  socksUser: '',
  socksPass: '',
  wgSecretKey: '',
  wgLocalAddress: '172.16.0.2/32',
  wgPeerPublicKey: 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=',
  wgEndpoint: 'engage.cloudflareclient.com:2408',
  wgReserved: '',
});

async function importChainOutbound() {
  const wk = props.worker;
  if (!wk) return;
  if (!importOutboundUri.value.trim()) {
    emit('flash', '请粘贴节点分享链接（vless:// / vmess:// / trojan:// / socks5://）', true);
    return;
  }
  savingOutbound.value = true;
  try {
    const res = await request<{ success: boolean; outbounds?: OutboundSpec[]; error?: string }>(
      `/api/agent/workers/${encodeURIComponent(wk.id)}/outbounds`,
      {
        method: 'POST',
        body: JSON.stringify({
          sourceUri: importOutboundUri.value.trim(),
          tag: importOutboundTag.value.trim(),
          remark: importOutboundRemark.value.trim(),
          isDefault: importOutboundDefault.value,
        }),
      },
    );
    if (res.success) {
      if (Array.isArray(res.outbounds)) emit('update:outbounds', res.outbounds);
      importOutboundUri.value = '';
      importOutboundTag.value = '';
      importOutboundRemark.value = '';
      importOutboundDefault.value = false;
      emit('flash', '已导入链式落地出站并推送新配置版本');
    } else {
      emit('flash', res.error || '导入出站失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingOutbound.value = false;
  }
}

async function addManualOutbound() {
  const wk = props.worker;
  if (!wk) return;
  savingOutbound.value = true;
  try {
    const body: Record<string, unknown> = {
      protocol: manualOutbound.protocol,
      tag: manualOutbound.tag.trim(),
      remark: manualOutbound.remark.trim(),
      isDefault: manualOutbound.isDefault,
      ...(manualOutbound.protocol === 'freedom' ? { domainStrategy: manualOutbound.domainStrategy } : {}),
    };
    if (manualOutbound.protocol === 'socks') {
      body.settings = {
        servers: [
          {
            address: manualOutbound.socksHost.trim(),
            port: Number(manualOutbound.socksPort) || 1080,
            ...(manualOutbound.socksUser.trim()
              ? { users: [{ user: manualOutbound.socksUser.trim(), pass: manualOutbound.socksPass }] }
              : {}),
          },
        ],
      };
    } else if (manualOutbound.protocol === 'wireguard') {
      body.secretKey = manualOutbound.wgSecretKey.trim();
      body.localAddress = manualOutbound.wgLocalAddress.trim();
      body.peerPublicKey = manualOutbound.wgPeerPublicKey.trim();
      body.endpoint = manualOutbound.wgEndpoint.trim();
      const resNums = splitCommaList(manualOutbound.wgReserved)
        .map((n) => Number(n))
        .filter((n) => Number.isInteger(n));
      if (resNums.length === 3) {
        body.reserved = resNums;
      }
    }
    const res = await request<{ success: boolean; outbounds?: OutboundSpec[]; error?: string }>(
      `/api/agent/workers/${encodeURIComponent(wk.id)}/outbounds`,
      { method: 'POST', body: JSON.stringify(body) },
    );
    if (res.success) {
      if (Array.isArray(res.outbounds)) emit('update:outbounds', res.outbounds);
      showManualOutboundForm.value = false;
      manualOutbound.tag = '';
      manualOutbound.remark = '';
      emit('flash', '已添加出站并递增节点配置版本');
    } else {
      emit('flash', res.error || '添加出站失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingOutbound.value = false;
  }
}

async function setDefaultOutbound(ob: OutboundSpec) {
  const wk = props.worker;
  if (!wk) return;
  try {
    const res = await request<{ success: boolean; outbounds?: OutboundSpec[] }>(
      `/api/agent/workers/${encodeURIComponent(wk.id)}/outbounds/${encodeURIComponent(ob.id)}`,
      { method: 'PUT', body: JSON.stringify({ isDefault: true }) },
    );
    if (res.success && Array.isArray(res.outbounds)) {
      emit('update:outbounds', res.outbounds);
      emit('flash', `已将出站「${ob.tag}」设为默认出口`);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}

async function deleteOutbound(ob: OutboundSpec) {
  const wk = props.worker;
  if (!wk) return;
  try {
    const res = await request<{ success: boolean; outbounds?: OutboundSpec[] }>(
      `/api/agent/workers/${encodeURIComponent(wk.id)}/outbounds/${encodeURIComponent(ob.id)}`,
      { method: 'DELETE' },
    );
    if (res.success && Array.isArray(res.outbounds)) {
      emit('update:outbounds', res.outbounds);
      emit('flash', `已移除出站「${ob.tag}」`);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}
</script>

<template>
  <div class="space-y-4 text-xs">
    <div v-if="!worker" class="text-fg-muted py-4">请先选择或接入一台主机。</div>
    <template v-else>
      <!-- One-click URI Import -->
      <div class="rounded-md border border-line bg-elevated-card p-3.5 space-y-2.5">
        <div class="flex items-center justify-between gap-2">
          <span class="font-semibold text-fg">一键导入落地节点为链式 Outbound（中转 → 落地）</span>
          <div class="flex items-center gap-2">
            <button
              v-if="outbounds.length > 0"
              type="button"
              :disabled="testingAll"
              class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
              @click="testWorkerOutbounds()"
            >
              <Activity class="h-3.5 w-3.5" :class="testingAll ? 'animate-pulse text-emerald-500' : ''" />
              {{ testingAll ? '测速中...' : '批量检测延迟/落地' }}
            </button>
            <button
              type="button"
              class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              @click="showManualOutboundForm = !showManualOutboundForm"
            >
              {{ showManualOutboundForm ? '收起手动/WARP表单' : '+ 手动添加 / WARP' }}
            </button>
          </div>
        </div>
        <div class="grid grid-cols-1 md:grid-cols-12 gap-2.5">
          <input
            v-model="importOutboundUri"
            type="text"
            placeholder="粘贴 vless:// / vmess:// / trojan:// / socks5:// 落地节点链接"
            class="md:col-span-6 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
          />
          <input
            v-model="importOutboundTag"
            type="text"
            placeholder="Outbound Tag（如 us-exit）"
            class="md:col-span-2 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
          />
          <input
            v-model="importOutboundRemark"
            type="text"
            placeholder="备注（可选）"
            class="md:col-span-2 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
          />
          <button
            type="button"
            class="md:col-span-2 inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
            :disabled="savingOutbound"
            @click="importChainOutbound"
          >
            {{ savingOutbound ? '导入中...' : '导入出站' }}
          </button>
        </div>
        <div class="pt-0.5">
          <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
            <Switch v-model="importOutboundDefault" />
            <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">设为该节点的默认出口（全局中转落地）</span>
          </label>
        </div>
      </div>

      <!-- Manual / WARP Outbound Form -->
      <div v-if="showManualOutboundForm" class="rounded-md border border-line bg-elevated-card p-3.5 space-y-3">
        <div class="grid grid-cols-1 sm:grid-cols-4 gap-2.5 items-center">
          <Select
            :model-value="manualOutbound.protocol"
            @update:model-value="(val) => { manualOutbound.protocol = String(val) as typeof manualOutbound.protocol; }"
          >
            <SelectTrigger size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="opt in OUTBOUND_PROTOCOL_OPTIONS" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
          <input
            v-model="manualOutbound.tag"
            type="text"
            placeholder="Tag（如 warp-out）"
            class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
          />
          <input
            v-model="manualOutbound.remark"
            type="text"
            placeholder="备注名称"
            class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
          />
          <div class="px-1">
            <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
              <Switch v-model="manualOutbound.isDefault" />
              <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">设为默认出站</span>
            </label>
          </div>
        </div>

        <div v-if="manualOutbound.protocol === 'freedom'" class="grid grid-cols-1 sm:grid-cols-2 gap-2.5 items-center">
          <div class="space-y-1">
            <span class="block text-fg-muted">直连 IP 优先级策略</span>
            <Select v-model="manualOutbound.domainStrategy">
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in OUTBOUND_IP_STRATEGY_OPTIONS" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <p class="text-[11px] text-fg-muted pt-4">
            双栈主机解锁流媒体或 AI 服务时可限定优先或仅使用 IPv4 / IPv6 出口。
          </p>
        </div>

        <div v-if="manualOutbound.protocol === 'socks'" class="grid grid-cols-1 sm:grid-cols-4 gap-2.5">
          <input v-model="manualOutbound.socksHost" type="text" placeholder="SOCKS 服务器 IP/域名" class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none" />
          <input v-model.number="manualOutbound.socksPort" type="number" placeholder="端口" class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none" />
          <input v-model="manualOutbound.socksUser" type="text" placeholder="用户名（可选）" class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none" />
          <input v-model="manualOutbound.socksPass" type="password" placeholder="密码（可选）" class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none" />
        </div>

        <div v-if="manualOutbound.protocol === 'wireguard'" class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
          <input v-model="manualOutbound.wgSecretKey" type="text" placeholder="WireGuard PrivateKey (secretKey)" class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
          <input v-model="manualOutbound.wgPeerPublicKey" type="text" placeholder="Peer PublicKey" class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
          <input v-model="manualOutbound.wgLocalAddress" type="text" placeholder="本地地址，如 172.16.0.2/32" class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
          <input v-model="manualOutbound.wgEndpoint" type="text" placeholder="Endpoint，如 engage.cloudflareclient.com:2408" class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
          <input v-model="manualOutbound.wgReserved" type="text" placeholder="WARP Reserved（可选，如 1,2,3）" class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
        </div>

        <div class="flex justify-end">
          <button
            type="button"
            class="inline-flex h-8 px-4 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
            :disabled="savingOutbound"
            @click="addManualOutbound"
          >
            保存出站
          </button>
        </div>
      </div>

      <!-- Outbounds Table -->
      <div class="overflow-x-auto rounded-md border border-line bg-elevated-card">
        <table class="w-full text-left border-collapse">
          <thead>
            <tr class="border-b border-line bg-inset/50 text-fg-muted">
              <th class="py-2 px-3 font-medium">Tag</th>
              <th class="py-2 px-3 font-medium">协议</th>
              <th class="py-2 px-3 font-medium">备注</th>
              <th class="py-2 px-3 font-medium whitespace-nowrap">延迟 / 落地</th>
              <th class="py-2 px-3 font-medium">状态</th>
              <th class="py-2 px-3 font-medium text-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="ob in outbounds" :key="ob.id || ob.tag" class="border-b border-line/50 last:border-0 hover:bg-hover/40 transition-colors">
              <td class="py-2.5 px-3 font-mono font-semibold text-fg">{{ ob.tag }}</td>
              <td class="py-2.5 px-3 uppercase font-mono text-fg">{{ ob.protocol }}</td>
              <td class="py-2.5 px-3 text-fg-muted">
                <span>{{ ob.remark || '-' }}</span>
                <span
                  v-if="ob.protocol === 'freedom' && ob.domainStrategy && ob.domainStrategy !== 'auto'"
                  class="ml-1.5 inline-flex items-center px-1.5 py-0.5 rounded border border-line bg-inset text-[10px] font-mono text-fg-muted"
                >
                  {{ formatIPStrategyLabel(ob.domainStrategy) }}
                </span>
              </td>
              <td class="py-2.5 px-3 whitespace-nowrap">
                <template v-if="getWorkerOutboundTest(ob)">
                  <div
                    class="inline-flex items-center gap-1.5"
                    :title="
                      [
                        getWorkerOutboundTest(ob)?.exitIp ? `IP: ${getWorkerOutboundTest(ob)?.exitIp}` : '',
                        getWorkerOutboundTest(ob)?.org ? `Org: ${getWorkerOutboundTest(ob)?.org}` : '',
                        getWorkerOutboundTest(ob)?.error ? `Err: ${getWorkerOutboundTest(ob)?.error}` : '',
                      ]
                        .filter(Boolean)
                        .join(' · ')
                    "
                  >
                    <span
                      class="inline-flex items-center px-1.5 py-0.5 rounded border font-mono text-[11px]"
                      :class="formatLatencyBadgeClass(getWorkerOutboundTest(ob)!.latencyMs, getWorkerOutboundTest(ob)!.ok)"
                    >
                      {{
                        getWorkerOutboundTest(ob)!.probeMode === 'skipped'
                          ? '跳过'
                          : getWorkerOutboundTest(ob)!.ok
                            ? `${getWorkerOutboundTest(ob)!.latencyMs}ms`
                            : '失败'
                      }}
                    </span>
                    <span
                      v-if="getWorkerOutboundTest(ob)?.country"
                      class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-line bg-inset text-[11px] text-fg"
                    >
                      <span>{{ countryCodeToFlag(getWorkerOutboundTest(ob)!.country) }}</span>
                      <span class="font-mono">{{ getWorkerOutboundTest(ob)!.country }}</span>
                    </span>
                  </div>
                </template>
                <span v-else class="text-fg-subtle">-</span>
              </td>
              <td class="py-2.5 px-3">
                <span
                  v-if="ob.isDefault"
                  class="inline-flex items-center px-2 py-0.5 rounded-md border border-status-success-border bg-status-success-bg text-status-success text-[11px] font-medium"
                >
                  默认出口
                </span>
                <span v-else class="text-fg-muted">备用</span>
              </td>
              <td class="py-2.5 px-3 text-right whitespace-nowrap space-x-1.5">
                <button
                  type="button"
                  :disabled="testingTag === ob.tag || testingAll"
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
                  @click="testWorkerOutbounds([ob.tag])"
                >
                  <Zap class="h-3 w-3" :class="testingTag === ob.tag ? 'animate-pulse text-emerald-500' : ''" />
                  {{ testingTag === ob.tag ? '测速中' : '测速' }}
                </button>
                <button
                  v-if="!ob.isDefault"
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                  @click="setDefaultOutbound(ob)"
                >
                  设为默认
                </button>
                <button
                  v-if="ob.tag !== 'direct' && ob.tag !== 'blocked'"
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors"
                  @click="deleteOutbound(ob)"
                >
                  删除
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </div>
</template>
