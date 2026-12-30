<script lang="ts" setup>
import { computed } from 'vue';
import { useI18n } from '@/i18n/index.js';
import { DialogSection } from '@/components/ui/dialog/index.js';
import { Input } from '@/components/ui/input/index.js';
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
import TagInput from '@/components/ui/TagInput.vue';
import { normalizeTagList } from '@/utils/tags.js';
import { splitCommaList } from '../../constants.js';
import type { CoreDescriptor, CoreProtocolCapability, CoreRuntimeStatus } from '../../types.js';
import DynamicSchemaFields from './DynamicSchemaFields.vue';
import InboundFormField from './InboundFormField.vue';
import InboundProtocolTab from './InboundProtocolTab.vue';
import { type InboundEditorFormState, NONE_SENTINEL } from './useInboundEditorForm.js';

const props = withDefaults(
  defineProps<{
    form: InboundEditorFormState;
    workerOptions: Array<{ value: string; label: string }>;
    availableCores: CoreDescriptor[];
    availableProtocols: CoreProtocolCapability[];
    currentCap: CoreProtocolCapability;
    workerCoreStatusMap: Record<string, CoreRuntimeStatus | null>;
    generatingWgKeys: boolean;
    generatingKeys?: boolean;
    selectedPreset?: string;
    presetOptions?: Array<{ value: string; label: string }>;
    tagSuggestions?: string[];
  }>(),
  {
    generatingKeys: false,
    selectedPreset: '',
    presetOptions: () => [],
    tagSuggestions: () => [],
  },
);

const emit = defineEmits<{
  'select-core': [coreId: string];
  'select-protocol': [protocolId: string];
  'select-preset': [presetId: string];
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

const hasProtocolSchemaFields = computed(() => Boolean(props.currentCap.fields?.length));

const tagList = computed(() => normalizeTagList(splitCommaList(props.form.tagsText)));

function handleTagsUpdate(nextTags: string[]) {
  props.form.tagsText = nextTags.join(', ');
}

const tagExamplePlaceholder = computed(() =>
  t('agents.modals.inboundEditor.tagShortPlaceholder', {
    example: `${props.form.protocol}-${props.form.port || 443}`,
  }),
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
  <div class="bezel-section-raw bezel-sections">
    <!-- Section 1: Target Worker, Quick Preset, Core Engine & Protocol -->
    <DialogSection :title="t('agents.modals.inboundEditor.targetAndProtocolSectionTitle')" body-class="space-y-3.5">
      <template #actions>
        <label class="inline-flex items-center gap-2 cursor-pointer select-none text-xs">
          <span class="text-fg-muted">{{ t('agents.modals.inboundEditor.enabledLabel') }}</span>
          <Switch v-model="form.enabled" :aria-label="t('agents.modals.inboundEditor.enableInboundAria')" />
        </label>
      </template>

      <!-- Row 1: Target Server + Quick Preset Paired 6+6 -->
      <div class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
        <InboundFormField
          :class="presetOptions.length > 0 ? 'sm:col-span-6' : 'sm:col-span-12'"
          :label="t('agents.modals.inboundEditor.targetWorkerLabel')"
        >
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
        </InboundFormField>

        <InboundFormField
          v-if="presetOptions.length > 0"
          :label="t('agents.modals.inboundEditor.presetLabel')"
          class="sm:col-span-6"
        >
          <div class="min-w-0" data-testid="inbound-preset-select">
            <Select
              :disabled="generatingKeys"
              :model-value="selectedPreset || NONE_SENTINEL"
              @update:model-value="(val) => emit('select-preset', val === NONE_SENTINEL ? '' : String(val ?? ''))"
            >
              <SelectTrigger :aria-label="t('agents.modals.inboundEditor.presetAria')" size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="opt in presetOptions"
                  :key="opt.value || NONE_SENTINEL"
                  :value="opt.value || NONE_SENTINEL"
                >
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
        </InboundFormField>
      </div>

      <!-- Row 2: Core Engine Selector (reflects selected Target Server's runtime status) -->
      <div>
        <div class="mb-1.5 flex min-h-4.5 items-center">
          <span class="text-xs font-medium text-fg-muted">{{ t('agents.modals.inboundEditor.coreLabel') }}</span>
        </div>
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5 min-w-0" data-testid="core-selector">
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

      <!-- Row 3: Protocol Selector -->
      <div class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
        <InboundFormField :label="t('agents.modals.inboundEditor.protocolLabel')" class="sm:col-span-12">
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
                    <SelectItem
                      v-for="proto in group.items"
                      :key="proto.id"
                      :data-protocol="proto.id"
                      :value="proto.id"
                    >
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
        </InboundFormField>
      </div>
    </DialogSection>

    <!-- Section 2: Endpoint & Identity -->
    <DialogSection :title="t('agents.modals.inboundEditor.endpointSectionTitle')">
      <div class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
        <InboundFormField :label="t('agents.modals.inboundEditor.remarkLabel')" class="sm:col-span-7">
          <Input
            v-model="form.remark"
            :placeholder="t('agents.modals.inboundEditor.remarkPlaceholder')"
            size="sm"
            type="text"
          />
        </InboundFormField>

        <InboundFormField :label="t('agents.modals.inboundEditor.portLabel')" class="sm:col-span-5">
          <Input v-model.number="form.port" class="font-mono" max="65535" min="1" size="sm" type="number" />
        </InboundFormField>

        <InboundFormField :label="t('agents.modals.inboundEditor.listenLabel')" class="sm:col-span-5">
          <Input
            v-model="form.listen"
            :placeholder="t('agents.modals.inboundEditor.listenPlaceholder')"
            class="font-mono"
            size="sm"
            type="text"
          />
        </InboundFormField>

        <InboundFormField
          :help="t('agents.modals.inboundEditor.tagHelpTip')"
          :label="t('agents.modals.inboundEditor.tagLabel')"
          class="sm:col-span-7"
        >
          <Input v-model="form.tag" :placeholder="tagExamplePlaceholder" class="font-mono" size="sm" type="text" />
        </InboundFormField>

        <InboundFormField
          :help="t('agents.modals.inboundEditor.inboundTagsHint')"
          :label="t('agents.modals.inboundEditor.inboundTagsLabel')"
          class="sm:col-span-12"
        >
          <div data-testid="inbound-tags-input">
            <TagInput
              :model-value="tagList"
              :placeholder="t('agents.modals.inboundEditor.inboundTagsPlaceholder')"
              :suggestions="tagSuggestions"
              size="sm"
              @update:model-value="handleTagsUpdate"
            />
          </div>
        </InboundFormField>
      </div>
    </DialogSection>

    <!-- Section 3: Protocol-Specific Parameters (Static & Dynamic Schema Fields seamlessly unified in ONE 12-Col Grid) -->
    <DialogSection
      v-if="hasInlineProtocolSection || hasProtocolSchemaFields"
      :title="`${currentCap.label} · ${t('agents.modals.inboundEditor.protocolSettingsTitle')}`"
    >
      <div class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
        <InboundProtocolTab
          v-if="hasInlineProtocolSection"
          :cap="currentCap"
          :form="form"
          :generating-wg-keys="generatingWgKeys"
          :has-trailing-schema="hasProtocolSchemaFields"
          bare
          mode="inline"
          @generate-wg-keys="emit('generate-wg-keys')"
          @add-wg-peer="emit('add-wg-peer')"
        />
        <DynamicSchemaFields
          v-if="hasProtocolSchemaFields"
          :key="`${form.core}:${form.protocol}`"
          :fields="currentCap.fields || []"
          :values="form.protocolSettings"
          bare
          @update-value="(key, val) => emit('update-protocol-field', key, val)"
        />
      </div>
    </DialogSection>
  </div>
</template>
