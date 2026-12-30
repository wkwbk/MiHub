<script lang="ts" setup>
import { computed } from 'vue';
import { useI18n } from '@/i18n/index.js';
import { DialogSection } from '@/components/ui/dialog/index.js';
import { Input } from '@/components/ui/input/index.js';
import { SegmentedControl } from '@/components/ui/segmented-control/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { splitCommaList, TCP_CONGESTION_OPTIONS, TPROXY_OPTIONS } from '../constants.js';
import type { SockoptSettings } from '../types.js';
import InboundFormField from './inbound-editor/InboundFormField.vue';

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
  <DialogSection :flush="!modelValue.enabled" :header-class="!modelValue.enabled ? 'border-b-0' : ''">
    <template #title>
      <span class="text-xs font-semibold text-fg truncate">{{ t('agents.modals.inboundEditor.sockoptLabel') }}</span>
      <SettingHelpTip :content="t('agents.modals.inboundEditor.sockoptHint')" />
    </template>
    <template #actions>
      <label class="inline-flex items-center gap-2 cursor-pointer select-none text-xs">
        <span class="text-fg-muted">{{ t('agents.modals.inboundEditor.enabledLabel') }}</span>
        <Switch
          :aria-label="t('agents.modals.inboundEditor.sockoptEnableAria')"
          :model-value="Boolean(modelValue.enabled)"
          @update:model-value="(v) => patch({ enabled: Boolean(v) })"
        />
      </label>
    </template>

    <div v-if="modelValue.enabled" class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
      <InboundFormField :label="t('agents.modals.inboundEditor.realClientIpLabel')" class="sm:col-span-6">
        <SegmentedControl
          :model-value="realClientIpPreset"
          :options="[
            { value: 'off', label: t('agents.modals.inboundEditor.realIpOff') },
            { value: 'cloudflare', label: t('agents.modals.inboundEditor.realIpCloudflare') },
            { value: 'proxy', label: 'Proxy Protocol' },
          ]"
          class="max-w-full overflow-x-auto no-scrollbar"
          item-class="px-2.5 text-[11px]"
          size="sm"
          @update:model-value="(val) => applyRealClientIpPreset(val as 'off' | 'cloudflare' | 'proxy')"
        />
      </InboundFormField>

      <InboundFormField class="sm:col-span-6" label="TrustedXFF">
        <Input
          :model-value="(modelValue.trustedXForwardedFor || []).join(',')"
          :placeholder="t('agents.modals.inboundEditor.trustedXffPlaceholder')"
          class="font-mono"
          size="sm"
          type="text"
          @update:model-value="(val) => patch({ trustedXForwardedFor: splitCommaList(String(val ?? '')) })"
        />
      </InboundFormField>

      <InboundFormField :label="t('agents.modals.inboundEditor.tcpCongestionLabel')" class="sm:col-span-4">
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
      </InboundFormField>

      <InboundFormField :label="t('agents.modals.inboundEditor.tproxyModeLabel')" class="sm:col-span-4">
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
      </InboundFormField>

      <InboundFormField class="sm:col-span-4" label="SO_MARK">
        <Input
          :model-value="modelValue.mark ?? 0"
          class="font-mono"
          min="0"
          size="sm"
          type="number"
          @update:model-value="(val) => patch({ mark: Number(val) || 0 })"
        />
      </InboundFormField>

      <InboundFormField :label="t('agents.modals.inboundEditor.keepAliveIntervalLabel')" class="sm:col-span-3">
        <Input
          :model-value="modelValue.tcpKeepAliveInterval ?? 0"
          class="font-mono"
          min="0"
          size="sm"
          type="number"
          @update:model-value="(val) => patch({ tcpKeepAliveInterval: Number(val) || 0 })"
        />
      </InboundFormField>

      <InboundFormField :label="t('agents.modals.inboundEditor.keepAliveIdleLabel')" class="sm:col-span-3">
        <Input
          :model-value="modelValue.tcpKeepAliveIdle ?? 0"
          class="font-mono"
          min="0"
          size="sm"
          type="number"
          @update:model-value="(val) => patch({ tcpKeepAliveIdle: Number(val) || 0 })"
        />
      </InboundFormField>

      <InboundFormField class="sm:col-span-3" label="TCP MaxSeg">
        <Input
          :model-value="modelValue.tcpMaxSeg ?? 0"
          class="font-mono"
          min="0"
          size="sm"
          type="number"
          @update:model-value="(val) => patch({ tcpMaxSeg: Number(val) || 0 })"
        />
      </InboundFormField>

      <InboundFormField class="sm:col-span-3" label="UserTimeout">
        <Input
          :model-value="modelValue.tcpUserTimeout ?? 0"
          class="font-mono"
          min="0"
          size="sm"
          type="number"
          @update:model-value="(val) => patch({ tcpUserTimeout: Number(val) || 0 })"
        />
      </InboundFormField>

      <div class="sm:col-span-6">
        <label class="setting-switch-card cursor-pointer select-none">
          <span class="text-xs font-medium text-fg">ProxyProtocol</span>
          <Switch
            :model-value="Boolean(modelValue.acceptProxyProtocol)"
            @update:model-value="(v) => patch({ acceptProxyProtocol: Boolean(v) })"
          />
        </label>
      </div>

      <div class="sm:col-span-6">
        <label class="setting-switch-card cursor-pointer select-none">
          <span class="text-xs font-medium text-fg">TCP FastOpen</span>
          <Switch
            :model-value="Boolean(modelValue.tcpFastOpen)"
            @update:model-value="(v) => patch({ tcpFastOpen: Boolean(v) })"
          />
        </label>
      </div>

      <div class="sm:col-span-6">
        <label class="setting-switch-card cursor-pointer select-none">
          <span class="text-xs font-medium text-fg">Penetrate</span>
          <Switch
            :model-value="Boolean(modelValue.penetrate)"
            @update:model-value="(v) => patch({ penetrate: Boolean(v) })"
          />
        </label>
      </div>

      <div class="sm:col-span-6">
        <label class="setting-switch-card cursor-pointer select-none">
          <span class="text-xs font-medium text-fg">V6Only</span>
          <Switch
            :model-value="Boolean(modelValue.v6Only)"
            @update:model-value="(v) => patch({ v6Only: Boolean(v) })"
          />
        </label>
      </div>
    </div>
  </DialogSection>
</template>
