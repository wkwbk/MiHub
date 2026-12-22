<script lang="ts" setup>
import { computed } from 'vue';
import { useI18n } from '@/i18n/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { splitCommaList, TCP_CONGESTION_OPTIONS, TPROXY_OPTIONS } from '../constants.js';
import type { SockoptSettings } from '../types.js';

const props = defineProps<{
  modelValue: SockoptSettings;
}>();

const emit = defineEmits<{
  'update:modelValue': [value: SockoptSettings];
}>();

const { t } = useI18n();
const DEFAULT_CONGESTION_VALUE = '__default__';

function patch(partial: Partial<SockoptSettings>) {
  emit('update:modelValue', { ...props.modelValue, ...partial });
}

const realClientIpPreset = computed<'off' | 'cloudflare' | 'proxy'>(() => {
  if (props.modelValue.acceptProxyProtocol) return 'proxy';
  if ((props.modelValue.trustedXForwardedFor || []).length > 0) return 'cloudflare';
  return 'off';
});

function applyRealClientIpPreset(preset: 'off' | 'cloudflare' | 'proxy') {
  if (preset === 'off') {
    patch({ acceptProxyProtocol: false, trustedXForwardedFor: [] });
  } else if (preset === 'cloudflare') {
    patch({
      enabled: true,
      acceptProxyProtocol: false,
      trustedXForwardedFor: ['CF-Connecting-IP', 'X-Real-IP'],
    });
  } else {
    patch({
      enabled: true,
      acceptProxyProtocol: true,
      trustedXForwardedFor: [],
    });
  }
}
</script>

<template>
  <div class="border-t border-line pt-3 space-y-3">
    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.sockoptLabel') }}</span>
      <div class="flex flex-wrap items-center gap-2.5">
        <Switch
          :aria-label="t('agents.modals.inboundEditor.sockoptEnableAria')"
          :model-value="Boolean(modelValue.enabled)"
          @update:model-value="(v) => patch({ enabled: Boolean(v) })"
        />
        <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.sockoptHint') }}</span>
      </div>
    </div>

    <div v-if="modelValue.enabled" class="space-y-3 pl-0 sm:pl-2">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.realClientIpLabel') }}</span>
        <div class="inline-flex max-w-full items-center gap-1 overflow-x-auto no-scrollbar rounded-md border border-line bg-inset p-1">
          <button
            v-for="item in [
              { id: 'off', label: t('agents.modals.inboundEditor.realIpOff') },
              { id: 'cloudflare', label: t('agents.modals.inboundEditor.realIpCloudflare') },
              { id: 'proxy', label: 'Proxy Protocol' },
            ]"
            :key="item.id"
            :class="realClientIpPreset === item.id ? 'bg-active text-fg shadow-xs' : 'text-fg-muted hover:text-fg'"
            class="px-2.5 py-1 whitespace-nowrap shrink-0 rounded-sm text-[11px] font-medium transition-colors"
            type="button"
            @click="applyRealClientIpPreset(item.id as 'off' | 'cloudflare' | 'proxy')"
          >
            {{ item.label }}
          </button>
        </div>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-3 gap-y-1">
          <span class="text-fg-muted sm:text-right">SO_MARK</span>
          <input
            :value="modelValue.mark ?? 0"
            class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            min="0"
            type="number"
            @input="patch({ mark: Number(($event.target as HTMLInputElement).value) || 0 })"
          />
        </label>

        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-3 gap-y-1">
          <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.tproxyModeLabel') }}</span>
          <Select
            :model-value="modelValue.tproxy || 'off'"
            @update:model-value="(v) => patch({ tproxy: String(v || 'off') as SockoptSettings['tproxy'] })"
          >
            <SelectTrigger size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="opt in TPROXY_OPTIONS" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>

        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-3 gap-y-1">
          <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.keepAliveIntervalLabel') }}</span>
          <input
            :value="modelValue.tcpKeepAliveInterval ?? 0"
            class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            min="0"
            type="number"
            @input="patch({ tcpKeepAliveInterval: Number(($event.target as HTMLInputElement).value) || 0 })"
          />
        </label>

        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-3 gap-y-1">
          <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.keepAliveIdleLabel') }}</span>
          <input
            :value="modelValue.tcpKeepAliveIdle ?? 0"
            class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            min="0"
            type="number"
            @input="patch({ tcpKeepAliveIdle: Number(($event.target as HTMLInputElement).value) || 0 })"
          />
        </label>

        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-3 gap-y-1">
          <span class="text-fg-muted sm:text-right">TCP MaxSeg</span>
          <input
            :value="modelValue.tcpMaxSeg ?? 0"
            class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            min="0"
            type="number"
            @input="patch({ tcpMaxSeg: Number(($event.target as HTMLInputElement).value) || 0 })"
          />
        </label>

        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-3 gap-y-1">
          <span class="text-fg-muted sm:text-right">UserTimeout</span>
          <input
            :value="modelValue.tcpUserTimeout ?? 0"
            class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            min="0"
            type="number"
            @input="patch({ tcpUserTimeout: Number(($event.target as HTMLInputElement).value) || 0 })"
          />
        </label>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.tcpCongestionLabel') }}</span>
        <Select
          :model-value="modelValue.tcpcongestion || DEFAULT_CONGESTION_VALUE"
          @update:model-value="(v) => patch({ tcpcongestion: v === DEFAULT_CONGESTION_VALUE ? '' : String(v || '') })"
        >
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem
              v-for="opt in TCP_CONGESTION_OPTIONS"
              :key="opt.value || DEFAULT_CONGESTION_VALUE"
              :value="opt.value || DEFAULT_CONGESTION_VALUE"
            >
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>

      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">TrustedXFF</span>
        <input
          :placeholder="t('agents.modals.inboundEditor.trustedXffPlaceholder')"
          :value="(modelValue.trustedXForwardedFor || []).join(',')"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          type="text"
          @input="patch({ trustedXForwardedFor: splitCommaList(($event.target as HTMLInputElement).value) })"
        />
      </label>

      <div class="grid grid-cols-2 sm:grid-cols-4 gap-2 pt-1">
        <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
          <Switch
            :model-value="Boolean(modelValue.acceptProxyProtocol)"
            @update:model-value="(v) => patch({ acceptProxyProtocol: Boolean(v) })"
          />
          <span>ProxyProtocol</span>
        </label>
        <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
          <Switch
            :model-value="Boolean(modelValue.tcpFastOpen)"
            @update:model-value="(v) => patch({ tcpFastOpen: Boolean(v) })"
          />
          <span>TCP FastOpen</span>
        </label>
        <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
          <Switch
            :model-value="Boolean(modelValue.penetrate)"
            @update:model-value="(v) => patch({ penetrate: Boolean(v) })"
          />
          <span>Penetrate</span>
        </label>
        <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
          <Switch
            :model-value="Boolean(modelValue.v6Only)"
            @update:model-value="(v) => patch({ v6Only: Boolean(v) })"
          />
          <span>V6Only</span>
        </label>
      </div>
    </div>
  </div>
</template>
