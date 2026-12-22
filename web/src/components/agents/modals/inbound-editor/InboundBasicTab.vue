<script lang="ts" setup>
import { computed } from 'vue';
import { useI18n } from '@/i18n/index.js';
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import type { CoreDescriptor, CoreProtocolCapability, CoreRuntimeStatus } from '../../types.js';
import DynamicSchemaFields from './DynamicSchemaFields.vue';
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
  'update-protocol-field': [key: string, value: unknown];
  'generate-wg-keys': [];
  'add-wg-peer': [];
}>();

const { t } = useI18n();

const CATEGORY_LABEL_KEYS: Record<string, string> = {
  proxy: 'agents.modals.inboundEditor.protocolCategoryProxy',
  quic: 'agents.modals.inboundEditor.protocolCategoryQuic',
  tunnel: 'agents.modals.inboundEditor.protocolCategoryTunnel',
  local: 'agents.modals.inboundEditor.protocolCategoryLocal',
};

const groupedProtocols = computed(() => {
  const groups = new Map<string, CoreProtocolCapability[]>();
  for (const proto of props.availableProtocols) {
    const category = (proto.category || 'other').trim().toLowerCase() || 'other';
    const list = groups.get(category);
    if (list) {
      list.push(proto);
    } else {
      groups.set(category, [proto]);
    }
  }
  return Array.from(groups.entries()).map(([category, items]) => {
    const labelKey = CATEGORY_LABEL_KEYS[category];
    return {
      category,
      label: labelKey ? t(labelKey) : category,
      items,
    };
  });
});

const hasInlineProtocolSection = computed(() =>
  ['shadowsocks', 'hysteria2', 'tuic', 'wireguard', 'mixed', 'http', 'dokodemo-door'].includes(
    props.currentCap.protocolSection || '',
  ),
);

const hasProtocolGuide = computed(() =>
  Boolean(props.currentCap.summary || props.currentCap.guide || props.currentCap.clientsSupported?.length),
);

const hasProtocolSchemaFields = computed(() => Boolean(props.currentCap.fields?.length));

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
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 min-w-0" data-testid="core-selector">
          <button
            v-for="core in availableCores"
            :key="core.id"
            :class="
              form.core === core.id
                ? 'border-accent bg-accent/10 text-fg shadow-xs'
                : 'border-line bg-inset hover:border-line-strong text-fg-muted hover:text-fg'
            "
            :data-core="core.id"
            class="flex w-full min-w-0 flex-col items-stretch gap-1 overflow-hidden rounded-md border px-3 py-2 text-left transition-colors"
            type="button"
            @click="emit('select-core', core.id)"
          >
            <div class="flex w-full min-w-0 items-center justify-between gap-2">
              <span class="truncate font-semibold text-xs text-fg">{{ core.name }}</span>
              <span
                :class="coreStatusBadge(core).textClass"
                class="inline-flex shrink-0 whitespace-nowrap items-center gap-1 text-[10px]"
              >
                <span :class="coreStatusBadge(core).dotClass" class="h-1.5 w-1.5 rounded-full" />
                {{ coreStatusBadge(core).label }}
              </span>
            </div>
            <span
              :title="
                core.description
                  ? `${t('agents.modals.inboundEditor.coreProtocolCount', { count: core.protocols.length })} · ${core.description}`
                  : t('agents.modals.inboundEditor.coreProtocolCount', { count: core.protocols.length })
              "
              class="block w-full min-w-0 truncate text-[11px] text-fg-muted"
            >
              {{ t('agents.modals.inboundEditor.coreProtocolCount', { count: core.protocols.length }) }}
              <template v-if="core.description"> · {{ core.description }}</template>
            </span>
          </button>
        </div>
      </div>

      <!-- Protocol Selector (filtered strictly by selected Core) -->
      <div class="grid grid-cols-1 sm:grid-cols-[110px_1fr] items-center gap-x-3 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.protocolLabel') }}</span>
        <div class="min-w-0" data-testid="protocol-selector">
          <Select
            :key="form.core"
            :model-value="form.protocol"
            @update:model-value="(val) => emit('select-protocol', String(val ?? ''))"
          >
            <SelectTrigger :aria-label="t('agents.modals.inboundEditor.protocolLabel')" size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <template v-if="groupedProtocols.length > 1">
                <SelectGroup v-for="group in groupedProtocols" :key="group.category">
                  <SelectLabel class="text-[11px] font-medium text-fg-subtle">
                    {{ group.label }}
                  </SelectLabel>
                  <SelectItem v-for="proto in group.items" :key="proto.id" :data-protocol="proto.id" :value="proto.id">
                    {{ proto.label }}
                  </SelectItem>
                </SelectGroup>
              </template>
              <template v-else>
                <SelectItem
                  v-for="proto in availableProtocols"
                  :key="proto.id"
                  :data-protocol="proto.id"
                  :value="proto.id"
                >
                  {{ proto.label }}
                </SelectItem>
              </template>
            </SelectContent>
          </Select>
        </div>
      </div>
    </div>

    <!-- Endpoint & Identity -->
    <div class="rounded-md border border-line bg-inset/40 p-3 space-y-3">
      <div class="text-[11px] font-semibold text-fg-muted uppercase tracking-wide">
        {{ t('agents.modals.inboundEditor.endpointSectionTitle') }}
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <label class="flex flex-col gap-1.5">
          <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.remarkLabel') }}</span>
          <input
            v-model="form.remark"
            :placeholder="t('agents.modals.inboundEditor.remarkPlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            type="text"
          />
        </label>
        <label class="flex flex-col gap-1.5">
          <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.portLabel') }}</span>
          <input
            v-model.number="form.port"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
            max="65535"
            min="1"
            type="number"
          />
        </label>
        <label class="flex flex-col gap-1.5">
          <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.listenLabel') }}</span>
          <input
            v-model="form.listen"
            :placeholder="t('agents.modals.inboundEditor.listenPlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
            type="text"
          />
        </label>
        <label class="flex flex-col gap-1.5">
          <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.tagLabel') }}</span>
          <input
            v-model="form.tag"
            :placeholder="t('agents.modals.inboundEditor.tagPlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
            type="text"
          />
        </label>
        <label class="flex flex-col gap-1.5 sm:col-span-2">
          <span class="text-[11px] text-fg-muted">入站标签 (Tags，用于订阅组动态匹配)</span>
          <input
            v-model="form.tagsText"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            data-testid="inbound-tags-input"
            placeholder="逗号分隔，如: high-speed, udp, streaming"
            type="text"
          />
        </label>
      </div>
    </div>

    <!-- Protocol Guide & Client Support Badges -->
    <div
      v-if="hasProtocolGuide"
      class="rounded-md border border-sky-500/25 bg-sky-500/5 p-3 space-y-2"
      data-testid="protocol-guide-banner"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <span class="font-medium text-fg">{{ currentCap.label }}</span>
        <div v-if="currentCap.clientsSupported?.length" class="flex flex-wrap gap-1">
          <span
            v-for="client in currentCap.clientsSupported"
            :key="client"
            class="px-1.5 py-0.5 rounded-sm border border-sky-500/30 bg-sky-500/10 text-sky-700 dark:text-sky-300 font-mono text-[10px]"
          >
            {{ client }}
          </span>
        </div>
      </div>
      <p v-if="currentCap.summary" class="text-[11px] text-fg-muted leading-relaxed">
        {{ currentCap.summary }}
      </p>
      <p v-if="currentCap.guide" class="text-[11px] text-fg leading-relaxed border-t border-sky-500/15 pt-1.5">
        {{ currentCap.guide }}
      </p>
    </div>

    <!-- Inline Protocol-Specific Settings (custom section and/or declarative schema fields) -->
    <div
      v-if="hasInlineProtocolSection || hasProtocolSchemaFields"
      class="rounded-md border border-line bg-inset/40 p-3 space-y-3"
    >
      <div class="text-[11px] font-semibold text-fg-muted uppercase tracking-wide">
        {{ currentCap.label }} · {{ t('agents.modals.inboundEditor.protocolSettingsTitle') }}
      </div>
      <InboundProtocolTab
        v-if="hasInlineProtocolSection"
        :cap="currentCap"
        :form="form"
        :generating-wg-keys="generatingWgKeys"
        mode="inline"
        @generate-wg-keys="emit('generate-wg-keys')"
        @add-wg-peer="emit('add-wg-peer')"
      />
      <DynamicSchemaFields
        v-if="hasProtocolSchemaFields"
        :key="`${form.core}:${form.protocol}`"
        :fields="currentCap.fields || []"
        :values="form.protocolSettings"
        @update-value="(key, val) => emit('update-protocol-field', key, val)"
      />
    </div>
  </div>
</template>
