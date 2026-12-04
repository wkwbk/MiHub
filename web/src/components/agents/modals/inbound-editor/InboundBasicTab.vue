<script setup lang="ts">
import { useI18n } from '@/i18n/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { INBOUND_PROTOCOL_OPTIONS, TRAFFIC_RESET_OPTIONS } from '../../constants.js';
import type { ProtocolName } from '../../types.js';
import type { InboundEditorFormState } from './useInboundEditorForm.js';

defineProps<{
  form: InboundEditorFormState;
  workerOptions: Array<{ value: string; label: string }>;
}>();

const { t } = useI18n();
</script>

<template>
  <div class="space-y-3">
    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.enabledLabel') }}</span>
      <div class="flex flex-wrap items-center gap-3">
        <Switch v-model="form.enabled" :aria-label="t('agents.modals.inboundEditor.enableInboundAria')" />
        <span
          v-if="form.protocol === 'hysteria2' || form.protocol === 'tuic' || form.protocol === 'anytls'"
          class="text-[11px] text-fg-muted"
        >
          <code class="px-1 py-0.5 rounded bg-hover">sing-box</code> {{ t('agents.modals.inboundEditor.singboxOnDemandSuffix') }}
        </span>
      </div>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.targetWorkerLabel') }}</span>
      <Select v-model="form.workerId">
        <SelectTrigger size="sm">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem v-for="opt in workerOptions" :key="opt.value" :value="opt.value">
            {{ opt.label }}
          </SelectItem>
        </SelectContent>
      </Select>
    </div>

    <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.remarkLabel') }}</span>
      <input
        v-model="form.remark"
        type="text"
        :placeholder="t('agents.modals.inboundEditor.remarkPlaceholder')"
        class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
      />
    </label>

    <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.tagLabel') }}</span>
      <input
        v-model="form.tag"
        type="text"
        :placeholder="t('agents.modals.inboundEditor.tagPlaceholder')"
        class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
      />
    </label>

    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.protocolLabel') }}</span>
      <Select
        :model-value="form.protocol"
        @update:model-value="(val) => { form.protocol = String(val) as ProtocolName; }"
      >
        <SelectTrigger size="sm">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem v-for="opt in INBOUND_PROTOCOL_OPTIONS" :key="opt.value" :value="opt.value">
            {{ opt.label }}
          </SelectItem>
        </SelectContent>
      </Select>
    </div>

    <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.listenLabel') }}</span>
      <input
        v-model="form.listen"
        type="text"
        :placeholder="t('agents.modals.inboundEditor.listenPlaceholder')"
        class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
      />
    </label>

    <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.portLabel') }}</span>
      <input
        v-model.number="form.port"
        type="number"
        min="1"
        max="65535"
        class="w-full sm:w-36 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
      />
    </label>

    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.totalTrafficResetLabel') }}</span>
      <div class="flex flex-wrap items-center gap-2">
        <input
          v-model.number="form.totalGBInput"
          type="number"
          min="0"
          step="1"
          class="w-28 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
        />
        <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.totalGbUnit') }}</span>
        <div class="w-full sm:w-40">
          <Select v-model="form.trafficReset">
            <SelectTrigger size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="opt in TRAFFIC_RESET_OPTIONS" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>
    </div>

    <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.expiryLabel') }}</span>
      <input
        v-model="form.expiryLocal"
        type="datetime-local"
        class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg focus:border-line-strong focus:outline-none"
      />
    </label>

    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.shareOverrideLabel') }}</span>
      <div class="flex flex-col sm:flex-row gap-2">
        <input
          v-model="form.shareHost"
          type="text"
          :placeholder="t('agents.modals.inboundEditor.shareHostPlaceholder')"
          class="flex-1 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
        />
        <input
          v-model.number="form.sharePort"
          type="number"
          min="0"
          max="65535"
          :placeholder="t('agents.modals.inboundEditor.sharePortPlaceholder')"
          class="w-full sm:w-32 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
        />
      </div>
    </div>
  </div>
</template>
