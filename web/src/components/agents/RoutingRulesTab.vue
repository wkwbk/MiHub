<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { Code2 } from '@lucide/vue';
import { request } from '@/lib/http.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { OUTBOUND_IP_STRATEGY_OPTIONS, ROUTING_QUICK_DOMAINS, ROUTING_QUICK_IPS, splitCommaList } from './constants.js';
import type { InboundSpec, OutboundSpec, RoutingRuleSpec, WorkerInfo } from './types.js';

const props = defineProps<{
  worker: WorkerInfo | null;
  inbounds: InboundSpec[];
  outbounds: OutboundSpec[];
  rules: RoutingRuleSpec[];
}>();

const emit = defineEmits<{
  'update:rules': [rules: RoutingRuleSpec[]];
  'update:outbounds': [outbounds: OutboundSpec[]];
  'preview-config': [];
  flash: [message: string, isError?: boolean];
}>();

const presetInboundTag = ref('');
const presetOutboundTag = ref('direct');
const savingRouting = ref(false);
const customRule = reactive({
  remark: '',
  inboundTag: '',
  domain: '',
  ip: '',
  protocol: '',
  outboundTag: 'blocked',
});

watch(
  () => props.outbounds,
  (list) => {
    if (list.length > 0 && !list.some((o) => o.tag === presetOutboundTag.value)) {
      presetOutboundTag.value = list[0].tag;
    }
  },
  { immediate: true },
);

const DEFAULT_INBOUND_VALUE = '__default__';

const inboundTagOptions = computed(() => [
  { value: '', label: '选择入站（默认首个）' },
  ...props.inbounds.map((ib) => ({ value: ib.tag, label: `${ib.remark} (${ib.tag})` })),
]);

const outboundTagOptions = computed(() =>
  props.outbounds.map((ob) => ({ value: ob.tag, label: `${ob.tag} (${ob.protocol})` })),
);

const customOutboundTagOptions = computed(() =>
  props.outbounds.map((ob) => ({ value: ob.tag, label: `→ ${ob.tag}` })),
);

const defaultOutboundTag = computed(
  () => props.outbounds.find((o) => o.isDefault)?.tag || props.outbounds[0]?.tag || 'direct',
);

const directFreedomOutbound = computed(
  () =>
    props.outbounds.find((o) => o.tag === 'direct') ||
    props.outbounds.find((o) => o.protocol === 'freedom') ||
    null,
);

const directIPStrategy = computed(() => directFreedomOutbound.value?.domainStrategy || 'auto');

async function handleDirectIPStrategySelect(strategy: string) {
  const wk = props.worker;
  const ob = directFreedomOutbound.value;
  if (!wk || !ob) return;
  const normalized = strategy === 'auto' ? '' : strategy;
  if ((ob.domainStrategy || '') === normalized) return;
  savingRouting.value = true;
  try {
    const res = await request<{ success: boolean; outbounds?: OutboundSpec[]; error?: string }>(
      `/api/agent/workers/${encodeURIComponent(wk.id)}/outbounds/${encodeURIComponent(ob.id)}`,
      { method: 'PUT', body: JSON.stringify({ domainStrategy: strategy }) },
    );
    if (res.success && Array.isArray(res.outbounds)) {
      emit('update:outbounds', res.outbounds);
      emit('flash', `已更新直连出站「${ob.tag}」IP 策略并下发双内核配置`);
    } else {
      emit('flash', res.error || '更新出站 IP 策略失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingRouting.value = false;
  }
}

const isBlockBTEnabled = computed(() =>
  props.rules.some(
    (r) => r.enabled && r.outboundTag === 'blocked' && (r.protocol || []).includes('bittorrent'),
  ),
);

const isBlockPrivateEnabled = computed(() =>
  props.rules.length === 0
    ? true
    : props.rules.some(
        (r) => r.enabled && r.outboundTag === 'blocked' && (r.ip || []).includes('geoip:private'),
      ),
);

async function handleDefaultOutboundSelect(tag: string) {
  const wk = props.worker;
  const ob = props.outbounds.find((o) => o.tag === tag);
  if (!wk || !ob || ob.isDefault) return;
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

async function applyRoutingPreset(preset: 'block-bt-ads' | 'inbound-chain' | 'ai-streaming') {
  const wk = props.worker;
  if (!wk) return;
  savingRouting.value = true;
  try {
    const payload: Record<string, unknown> = { preset };
    if (preset === 'inbound-chain') {
      const ibTag = presetInboundTag.value || props.inbounds[0]?.tag;
      if (!ibTag) {
        emit('flash', '当前主机暂无入站，请先创建入站', true);
        return;
      }
      payload.inboundTag = [ibTag];
      payload.outboundTag = presetOutboundTag.value || 'direct';
    } else if (preset === 'ai-streaming') {
      payload.outboundTag = presetOutboundTag.value || 'direct';
    }
    const res = await request<{ success: boolean; rules?: RoutingRuleSpec[] }>(
      `/api/agent/workers/${encodeURIComponent(wk.id)}/routing`,
      { method: 'POST', body: JSON.stringify(payload) },
    );
    if (res.success && Array.isArray(res.rules)) {
      emit('update:rules', res.rules);
      emit('flash', '已应用分流预设规则并下发配置');
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingRouting.value = false;
  }
}

async function addCustomRoutingRule() {
  const wk = props.worker;
  if (!wk) return;
  savingRouting.value = true;
  try {
    const res = await request<{ success: boolean; rules?: RoutingRuleSpec[] }>(
      `/api/agent/workers/${encodeURIComponent(wk.id)}/routing`,
      {
        method: 'POST',
        body: JSON.stringify({
          remark: customRule.remark.trim() || '自定义路由规则',
          inboundTag: splitCommaList(customRule.inboundTag),
          domain: splitCommaList(customRule.domain),
          ip: splitCommaList(customRule.ip),
          protocol: splitCommaList(customRule.protocol),
          outboundTag: customRule.outboundTag.trim() || 'direct',
        }),
      },
    );
    if (res.success && Array.isArray(res.rules)) {
      emit('update:rules', res.rules);
      customRule.remark = '';
      customRule.inboundTag = '';
      customRule.domain = '';
      customRule.ip = '';
      customRule.protocol = '';
      emit('flash', '已添加路由规则');
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingRouting.value = false;
  }
}

async function toggleRoutingRule(rule: RoutingRuleSpec) {
  const wk = props.worker;
  if (!wk) return;
  try {
    const res = await request<{ success: boolean; rules?: RoutingRuleSpec[] }>(
      `/api/agent/workers/${encodeURIComponent(wk.id)}/routing`,
      {
        method: 'PUT',
        body: JSON.stringify({ rule: { ...rule, enabled: !rule.enabled } }),
      },
    );
    if (res.success && Array.isArray(res.rules)) {
      emit('update:rules', res.rules);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}

async function deleteRoutingRule(ruleId: string) {
  const wk = props.worker;
  if (!wk) return;
  try {
    const res = await request<{ success: boolean; rules?: RoutingRuleSpec[] }>(
      `/api/agent/workers/${encodeURIComponent(wk.id)}/routing/${encodeURIComponent(ruleId)}`,
      { method: 'DELETE' },
    );
    if (res.success && Array.isArray(res.rules)) {
      emit('update:rules', res.rules);
      emit('flash', '已删除路由规则');
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}

function hasQuickTag(field: 'domain' | 'ip', tag: string): boolean {
  return splitCommaList(customRule[field]).includes(tag);
}

function toggleQuickTag(field: 'domain' | 'ip', tag: string) {
  const list = splitCommaList(customRule[field]);
  const idx = list.indexOf(tag);
  if (idx >= 0) {
    list.splice(idx, 1);
  } else {
    list.push(tag);
  }
  customRule[field] = list.join(', ');
}

async function toggleBasicRoutingRule(kind: 'bt' | 'private', nextEnabled: boolean) {
  const wk = props.worker;
  if (!wk) return;
  savingRouting.value = true;
  try {
    const nextRules = props.rules.map((r) => ({ ...r }));
    if (nextRules.length === 0 && kind === 'bt' && nextEnabled) {
      // Preserve implicit geoip:private block before appending custom rules
      nextRules.push({
        id: 'rt-basic-block-private',
        remark: '屏蔽私有 IP (基础路由)',
        enabled: true,
        type: 'field',
        ip: ['geoip:private'],
        outboundTag: 'blocked',
      });
    }

    const isMatch = (r: RoutingRuleSpec) =>
      kind === 'bt'
        ? r.id === 'rt-basic-block-bt' ||
          (r.outboundTag === 'blocked' && (r.protocol || []).includes('bittorrent'))
        : r.id === 'rt-basic-block-private' ||
          (r.outboundTag === 'blocked' && (r.ip || []).includes('geoip:private'));

    let matched = false;
    for (const r of nextRules) {
      if (isMatch(r)) {
        r.enabled = nextEnabled;
        matched = true;
      }
    }
    if (!matched) {
      if (kind === 'bt') {
        nextRules.push({
          id: 'rt-basic-block-bt',
          remark: '屏蔽 BitTorrent (基础路由)',
          enabled: nextEnabled,
          type: 'field',
          protocol: ['bittorrent'],
          outboundTag: 'blocked',
        });
      } else {
        nextRules.push({
          id: 'rt-basic-block-private',
          remark: '屏蔽私有 IP (基础路由)',
          enabled: nextEnabled,
          type: 'field',
          ip: ['geoip:private'],
          outboundTag: 'blocked',
        });
      }
    }

    const res = await request<{ success: boolean; rules?: RoutingRuleSpec[] }>(
      `/api/agent/workers/${encodeURIComponent(wk.id)}/routing`,
      {
        method: 'PUT',
        body: JSON.stringify({ rules: nextRules }),
      },
    );
    if (res.success && Array.isArray(res.rules)) {
      emit('update:rules', res.rules);
      emit(
        'flash',
        `已${nextEnabled ? '开启' : '关闭'}「${kind === 'bt' ? '屏蔽 BitTorrent' : '屏蔽私有 IP'}」基础路由规则`,
      );
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingRouting.value = false;
  }
}
</script>

<template>
  <div class="space-y-4 text-xs">
    <div v-if="!worker" class="text-fg-muted py-4">请先选择或接入一台主机。</div>
    <template v-else>
      <!-- Basic Routing Quick Toggles & Raw JSON Preview -->
      <div class="rounded-md border border-line bg-elevated-card p-3.5 space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-semibold text-fg">基础路由快捷开关</span>
          <button
            type="button"
            class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
            @click="emit('preview-config')"
          >
            <Code2 class="h-3.5 w-3.5" />
            预览原始 JSON 配置
          </button>
        </div>
        <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3 items-center">
          <div class="space-y-1">
            <span class="block text-fg-muted">默认全局出站</span>
            <Select
              :model-value="defaultOutboundTag || undefined"
              @update:model-value="(val) => handleDefaultOutboundSelect(String(val ?? ''))"
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in outboundTagOptions" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="space-y-1">
            <span class="block text-fg-muted">直连出站 IP 策略</span>
            <Select
              :model-value="directIPStrategy || undefined"
              :disabled="!directFreedomOutbound || savingRouting"
              @update:model-value="(val) => handleDirectIPStrategySelect(String(val ?? ''))"
            >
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
          <div class="pt-3 sm:pt-4">
            <label :class="['inline-flex items-center gap-2.5 cursor-pointer select-none', savingRouting && 'opacity-50 cursor-not-allowed']">
              <Switch
                :model-value="isBlockBTEnabled"
                :disabled="savingRouting"
                @update:model-value="(val) => toggleBasicRoutingRule('bt', Boolean(val))"
              />
              <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">屏蔽 BitTorrent 下载流量</span>
            </label>
          </div>
          <div class="pt-1 sm:pt-4">
            <label :class="['inline-flex items-center gap-2.5 cursor-pointer select-none', savingRouting && 'opacity-50 cursor-not-allowed']">
              <Switch
                :model-value="isBlockPrivateEnabled"
                :disabled="savingRouting"
                @update:model-value="(val) => toggleBasicRoutingRule('private', Boolean(val))"
              />
              <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">屏蔽私有 IP (geoip:private)</span>
            </label>
          </div>
        </div>
      </div>

      <!-- Presets Bar -->
      <div class="rounded-md border border-line bg-elevated-card p-3.5 space-y-3">
        <div class="font-semibold text-fg">一键分流预设</div>
        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
            :disabled="savingRouting"
            @click="applyRoutingPreset('block-bt-ads')"
          >
            + 屏蔽 BT / 广告
          </button>
          <div class="w-48">
            <Select
              :model-value="presetInboundTag || DEFAULT_INBOUND_VALUE"
              @update:model-value="(val) => { presetInboundTag = val === DEFAULT_INBOUND_VALUE ? '' : String(val ?? ''); }"
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="opt in inboundTagOptions"
                  :key="opt.value || DEFAULT_INBOUND_VALUE"
                  :value="opt.value || DEFAULT_INBOUND_VALUE"
                >
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <span class="text-fg-muted">→</span>
          <div class="w-44">
            <Select v-model="presetOutboundTag">
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in outboundTagOptions" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <button
            type="button"
            class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
            :disabled="savingRouting"
            @click="applyRoutingPreset('inbound-chain')"
          >
            + 指定入站走该出站
          </button>
          <button
            type="button"
            class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
            :disabled="savingRouting"
            @click="applyRoutingPreset('ai-streaming')"
          >
            + OpenAI / 流媒体走该出站
          </button>
        </div>
      </div>

      <!-- Custom Rule Form -->
      <div class="rounded-md border border-line bg-elevated-card p-3.5 space-y-2.5">
        <div class="font-semibold text-fg">添加自定义路由规则</div>
        <div class="grid grid-cols-1 sm:grid-cols-6 gap-2">
          <input v-model="customRule.remark" type="text" placeholder="规则备注" class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none" />
          <input v-model="customRule.inboundTag" type="text" placeholder="inboundTag（逗号分隔）" class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none" />
          <input v-model="customRule.domain" type="text" placeholder="domain（如 geosite:openai）" class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none" />
          <input v-model="customRule.ip" type="text" placeholder="ip（如 geoip:cn）" class="h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none" />
          <Select v-model="customRule.outboundTag">
            <SelectTrigger size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="opt in customOutboundTagOptions" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
          <button
            type="button"
            class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
            :disabled="savingRouting"
            @click="addCustomRoutingRule"
          >
            添加规则
          </button>
        </div>

        <div class="pt-1 space-y-1.5">
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="text-[11px] text-fg-muted shrink-0">常用域名集 (Domain):</span>
            <button
              v-for="tag in ROUTING_QUICK_DOMAINS"
              :key="tag"
              type="button"
              class="inline-flex h-6 px-2 items-center rounded-md border font-mono text-[11px] transition-colors"
              :class="
                hasQuickTag('domain', tag)
                  ? 'border-line-strong bg-active text-fg font-semibold'
                  : 'border-line bg-inset text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
              "
              @click="toggleQuickTag('domain', tag)"
            >
              {{ tag }}
            </button>
          </div>
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="text-[11px] text-fg-muted shrink-0">常用 IP 集 (IP):</span>
            <button
              v-for="tag in ROUTING_QUICK_IPS"
              :key="tag"
              type="button"
              class="inline-flex h-6 px-2 items-center rounded-md border font-mono text-[11px] transition-colors"
              :class="
                hasQuickTag('ip', tag)
                  ? 'border-line-strong bg-active text-fg font-semibold'
                  : 'border-line bg-inset text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
              "
              @click="toggleQuickTag('ip', tag)"
            >
              {{ tag }}
            </button>
          </div>
        </div>
      </div>

      <!-- Rules List -->
      <div v-if="rules.length === 0" class="rounded-md border border-line bg-elevated-card p-4 text-fg-muted">
        当前使用默认兜底规则（屏蔽私有 IP <code class="px-1 py-0.5 rounded bg-hover font-mono text-fg">geoip:private -> blocked</code>）。上方可快速添加预设或自定义规则。
      </div>
      <div v-else class="overflow-x-auto rounded-md border border-line bg-elevated-card">
        <table class="w-full text-left border-collapse">
          <thead>
            <tr class="border-b border-line bg-inset/50 text-fg-muted">
              <th class="py-2 px-3 font-medium">备注</th>
              <th class="py-2 px-3 font-medium">匹配条件</th>
              <th class="py-2 px-3 font-medium">目标出站</th>
              <th class="py-2 px-3 font-medium">状态</th>
              <th class="py-2 px-3 font-medium text-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in rules" :key="r.id" class="border-b border-line/50 last:border-0 hover:bg-hover/40 transition-colors">
              <td class="py-2.5 px-3 font-medium text-fg">{{ r.remark || r.id }}</td>
              <td class="py-2.5 px-3 font-mono text-[11px] text-fg-muted space-x-1">
                <span v-if="r.inboundTag?.length">in:[{{ r.inboundTag.join(',') }}]</span>
                <span v-if="r.domain?.length">domain:[{{ r.domain.join(',') }}]</span>
                <span v-if="r.ip?.length">ip:[{{ r.ip.join(',') }}]</span>
                <span v-if="r.protocol?.length">proto:[{{ r.protocol.join(',') }}]</span>
              </td>
              <td class="py-2.5 px-3 font-mono text-fg font-medium">{{ r.outboundTag }}</td>
              <td class="py-2.5 px-3 whitespace-nowrap">
                <span
                  class="inline-flex items-center px-2 py-0.5 rounded-md border text-[11px] font-medium"
                  :class="
                    r.enabled
                      ? 'bg-status-success-bg text-status-success border-status-success-border'
                      : 'bg-hover text-fg-muted border-line'
                  "
                >
                  {{ r.enabled ? '启用' : '停用' }}
                </span>
              </td>
              <td class="py-2.5 px-3 text-right whitespace-nowrap space-x-1.5">
                <button
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                  @click="toggleRoutingRule(r)"
                >
                  {{ r.enabled ? '停用' : '启用' }}
                </button>
                <button
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors"
                  @click="deleteRoutingRule(r.id)"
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
