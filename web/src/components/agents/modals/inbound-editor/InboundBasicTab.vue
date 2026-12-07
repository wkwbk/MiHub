<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from '@/i18n/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import type { CoreDescriptor, CoreProtocolCapability, CoreRuntimeStatus } from '../../types.js';
import InboundProtocolTab from './InboundProtocolTab.vue';
import type { InboundEditorFormState } from './useInboundEditorForm.js';

const props = defineProps<{
  form: InboundEditorFormState;
  workerOptions: Array<{ value: string; label: string }>;
  availableCores: CoreDescriptor[];
  availableProtocols: CoreProtocolCapability[];
  currentCap: CoreProtocolCapability;
  workerCoreStatusMap: Record<string, CoreRuntimeStatus | null>;
  generatingWgKeys: boolean;
}>();

const emit = defineEmits<{
  'select-core': [coreId: string];
  'select-protocol': [protocolId: string];
  'generate-wg-keys': [];
  'add-wg-peer': [];
}>();

const { t } = useI18n();

const hasInlineProtocolSection = computed(() =>
  ['shadowsocks', 'hysteria2', 'tuic', 'wireguard', 'mixed', 'http', 'dokodemo-door'].includes(
    props.currentCap.protocolSection || '',
  ),
);

function coreStatusBadge(core: CoreDescriptor): { label: string; dotClass: string; textClass: string } {
  const st = props.workerCoreStatusMap[core.id];
  if (st?.running) {
    return {
      label: t('agents.modals.inboundEditor.coreRunning'),
      dotClass: 'bg-emerald-500',
      textClass: 'text-emerald-600 dark:text-emerald-400',
    };
  }
  if (st?.installed) {
    return {
      label: t('agents.modals.inboundEditor.coreInstalled'),
      dotClass: 'bg-amber-500',
      textClass: 'text-amber-600 dark:text-amber-400',
    };
  }
  return {
    label: t('agents.modals.inboundEditor.coreOnDemand'),
    dotClass: 'bg-fg-subtle',
    textClass: 'text-fg-muted',
  };
}
</script>

<template>
  <div class="space-y-4">
    <!-- Worker & Core Selection -->
    <div class="rounded-md border border-line bg-inset/40 p-3 space-y-3">
      <div class="grid grid-cols-1 sm:grid-cols-[110px_1fr] items-center gap-x-3 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.targetWorkerLabel') }}</span>
        <div class="flex items-center gap-3">
          <div class="flex-1 min-w-0">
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
          <label class="inline-flex items-center gap-2 shrink-0 cursor-pointer">
            <Switch v-model="form.enabled" :aria-label="t('agents.modals.inboundEditor.enableInboundAria')" />
            <span class="text-fg-muted">{{ t('agents.modals.inboundEditor.enabledLabel') }}</span>
          </label>
        </div>
      </div>

      <!-- Core Engine Selector (dynamically rendered from CoreCatalog) -->
      <div class="grid grid-cols-1 sm:grid-cols-[110px_1fr] items-start gap-x-3 gap-y-1.5">
        <span class="text-fg-muted sm:text-right sm:pt-2">{{ t('agents.modals.inboundEditor.coreLabel') }}</span>
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-2" data-testid="core-selector">
          <button
            v-for="core in availableCores"
            :key="core.id"
            type="button"
            :data-core="core.id"
            class="flex flex-col gap-1 rounded-md border px-3 py-2 text-left transition-colors"
            :class="
              form.core === core.id
                ? 'border-accent bg-accent/10 text-fg shadow-xs'
                : 'border-line bg-inset hover:border-line-strong text-fg-muted hover:text-fg'
            "
            @click="emit('select-core', core.id)"
          >
            <div class="flex items-center justify-between gap-2">
              <span class="font-semibold text-xs text-fg">{{ core.name }}</span>
              <span class="inline-flex items-center gap-1 text-[10px]" :class="coreStatusBadge(core).textClass">
                <span class="h-1.5 w-1.5 rounded-full" :class="coreStatusBadge(core).dotClass" />
                {{ coreStatusBadge(core).label }}
              </span>
            </div>
            <span class="text-[11px] text-fg-muted truncate">
              {{ t('agents.modals.inboundEditor.coreProtocolCount', { count: core.protocols.length }) }}
              <template v-if="core.description"> · {{ core.description }}</template>
            </span>
          </button>
        </div>
      </div>

      <!-- Protocol Selector (filtered strictly by selected Core) -->
      <div class="grid grid-cols-1 sm:grid-cols-[110px_1fr] items-start gap-x-3 gap-y-1.5">
        <span class="text-fg-muted sm:text-right sm:pt-1.5">{{ t('agents.modals.inboundEditor.protocolLabel') }}</span>
        <div class="flex flex-wrap gap-1.5" data-testid="protocol-selector">
          <button
            v-for="proto in availableProtocols"
            :key="proto.id"
            type="button"
            :data-protocol="proto.id"
            class="px-2.5 py-1.5 rounded-md border text-xs font-medium transition-colors"
            :class="
              form.protocol === proto.id
                ? 'border-accent bg-accent/15 text-fg'
                : 'border-line bg-inset text-fg-muted hover:border-line-strong hover:text-fg'
            "
            @click="emit('select-protocol', proto.id)"
          >
            {{ proto.label }}
          </button>
        </div>
      </div>
    </div>

    <!-- Endpoint & Identity -->
    <div class="rounded-md border border-line bg-inset/40 p-3 space-y-3">
      <div class="text-[11px] font-semibold text-fg-muted uppercase tracking-wide">
        {{ t('agents.modals.inboundEditor.endpointSectionTitle') }}
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <label class="space-y-1">
          <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.remarkLabel') }}</span>
          <input
            v-model="form.remark"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.remarkPlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.portLabel') }}</span>
          <input
            v-model.number="form.port"
            type="number"
            min="1"
            max="65535"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.listenLabel') }}</span>
          <input
            v-model="form.listen"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.listenPlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.tagLabel') }}</span>
          <input
            v-model="form.tag"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.tagPlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
          />
        </label>
      </div>
    </div>

    <!-- Inline Protocol-Specific Settings (only shown when current (core, protocol) has primary fields) -->
    <div v-if="hasInlineProtocolSection" class="rounded-md border border-line bg-inset/40 p-3 space-y-3">
      <div class="text-[11px] font-semibold text-fg-muted uppercase tracking-wide">
        {{ currentCap.label }} · {{ t('agents.modals.inboundEditor.protocolSettingsTitle') }}
      </div>
      <InboundProtocolTab
        mode="inline"
        :cap="currentCap"
        :form="form"
        :generating-wg-keys="generatingWgKeys"
        @generate-wg-keys="emit('generate-wg-keys')"
        @add-wg-peer="emit('add-wg-peer')"
      />
    </div>
  </div>
</template>
