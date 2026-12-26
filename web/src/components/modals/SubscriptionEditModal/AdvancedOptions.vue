<script lang="ts" setup>
import { computed, nextTick, ref, watch } from 'vue';
import { Plus, Trash2 } from '@lucide/vue';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { useI18n } from '@/i18n/index.js';
import {
  COMMON_CUSTOM_HEADER_NAMES,
  sanitizeCustomHeaders,
  SUBSCRIPTION_UA_PRESETS,
  validateCustomHeaderName,
  validateCustomHeaderValue,
} from '@/core/utils/custom-headers.js';
import type { SubscriptionItem } from '@/core/types.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import type { EditableSubscriptionForm } from '@/composables/useSubscriptionForms.js';

type EditableSub = EditableSubscriptionForm | StoreResourceItem | SubscriptionItem;

interface CustomHeaderRow {
  name: string;
  value: string;
}

const CUSTOM_UA_OPTION = '__custom__';
const presetUaValues = new Set(SUBSCRIPTION_UA_PRESETS.map((item) => item.value));

const { t } = useI18n();

const props = defineProps<{
  editingSubscription: EditableSub;
}>();

const emit = defineEmits<{
  'update:editingSubscription': [value: EditableSub];
}>();

const updateField = (patch: Partial<EditableSub>) => {
  emit('update:editingSubscription', {
    ...props.editingSubscription,
    ...patch,
  } as EditableSub);
};

const uaInputRef = ref<HTMLInputElement | null>(null);
const isCustomUaSelected = ref(false);
const isLocalSource = computed(() => props.editingSubscription?.sourceType === 'local');

const DEFAULT_UA_SENTINEL = '__default__';

const uaSelectOptions = computed(() => [
  { value: '', label: t('subscriptions.defaultUa') },
  ...SUBSCRIPTION_UA_PRESETS,
  { value: CUSTOM_UA_OPTION, label: t('subscriptions.customUaOption') },
]);

const selectedUaPreset = computed(() => {
  const current = props.editingSubscription.customUserAgent || '';
  if (isCustomUaSelected.value || (current && !presetUaValues.has(current))) {
    return CUSTOM_UA_OPTION;
  }
  return current;
});

watch(
  () => [
    props.editingSubscription.id,
    props.editingSubscription.configVersion,
    props.editingSubscription.customUserAgent,
  ],
  ([_id, _ver, ua], prev) => {
    const currentUa = typeof ua === 'string' ? ua : '';
    const recordChanged = !prev || _id !== prev[0] || _ver !== prev[1];
    if (recordChanged) {
      isCustomUaSelected.value = Boolean(currentUa && !presetUaValues.has(currentUa));
      return;
    }
    if (currentUa && !presetUaValues.has(currentUa)) {
      isCustomUaSelected.value = true;
    } else if (presetUaValues.has(currentUa)) {
      isCustomUaSelected.value = false;
    }
  },
  { immediate: true },
);

const handleUaPresetChange = async (value: unknown) => {
  const nextVal = String(value ?? '');
  if (nextVal === CUSTOM_UA_OPTION) {
    isCustomUaSelected.value = true;
    await nextTick();
    uaInputRef.value?.focus();
    return;
  }
  isCustomUaSelected.value = false;
  updateField({ customUserAgent: nextVal });
};

const handleCustomUaInput = (event: Event) => {
  const nextVal = (event.target as HTMLInputElement).value;
  isCustomUaSelected.value = Boolean(nextVal && !presetUaValues.has(nextVal));
  updateField({ customUserAgent: nextVal });
};

const headerRows = ref<CustomHeaderRow[]>([]);
const lastSyncedHeadersJson = ref('');

watch(
  () => [
    props.editingSubscription.id,
    props.editingSubscription.configVersion,
    props.editingSubscription.customHeaders,
  ],
  ([_id, _ver, rawHeaders], prev) => {
    const sanitized = sanitizeCustomHeaders(rawHeaders);
    const serialized = JSON.stringify(sanitized);
    const recordChanged = !prev || _id !== prev[0] || _ver !== prev[1];
    if (recordChanged || serialized !== lastSyncedHeadersJson.value) {
      headerRows.value = Object.entries(sanitized).map(([name, value]) => ({ name, value }));
      lastSyncedHeadersJson.value = serialized;
    }
  },
  { immediate: true, deep: true },
);

const syncHeadersToParent = () => {
  const sanitized = sanitizeCustomHeaders(headerRows.value);
  lastSyncedHeadersJson.value = JSON.stringify(sanitized);
  updateField({ customHeaders: sanitized });
};

const addHeaderRow = (presetName = '') => {
  if (presetName) {
    const lower = presetName.toLowerCase();
    const existing = headerRows.value.find((row) => row.name.trim().toLowerCase() === lower);
    if (existing) return;
  }
  headerRows.value.push({ name: presetName, value: '' });
};

const updateHeaderRow = (index: number, patch: Partial<CustomHeaderRow>) => {
  const target = headerRows.value[index];
  if (!target) return;
  headerRows.value[index] = { ...target, ...patch };
  syncHeadersToParent();
};

const removeHeaderRow = (index: number) => {
  headerRows.value.splice(index, 1);
  syncHeadersToParent();
};

const getRowError = (row: CustomHeaderRow): string => {
  const trimmedName = row.name.trim();
  if (trimmedName) {
    const nameCheck = validateCustomHeaderName(trimmedName);
    if (!nameCheck.valid) {
      if (nameCheck.reason === 'forbidden') {
        return t('subscriptions.customHeaderForbiddenError', { name: trimmedName });
      }
      return t('subscriptions.customHeaderFormatError');
    }
  }
  if (row.value) {
    const valCheck = validateCustomHeaderValue(row.value);
    if (!valCheck.valid && valCheck.reason === 'control') {
      return t('subscriptions.customHeaderControlError');
    }
  }
  return '';
};
</script>

<template>
  <template v-if="!isLocalSource">
    <div>
      <div class="flex items-center gap-1.5">
        <label class="block text-xs font-medium text-fg-muted" for="sub-edit-ua">
          {{ t('subscriptions.uaLabel') }}
        </label>
        <SettingHelpTip :content="t('subscriptions.optionalDefault')" test-id="sub-ua-tip" />
      </div>
      <div class="mt-1 space-y-2">
        <Select
          id="sub-edit-ua"
          :model-value="selectedUaPreset || DEFAULT_UA_SENTINEL"
          @update:model-value="(val) => handleUaPresetChange(val === DEFAULT_UA_SENTINEL ? '' : val)"
        >
          <SelectTrigger id="sub-edit-ua" class="font-mono">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem
              v-for="opt in uaSelectOptions"
              :key="opt.value || DEFAULT_UA_SENTINEL"
              :value="opt.value || DEFAULT_UA_SENTINEL"
            >
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
        <input
          id="sub-edit-ua-input"
          ref="uaInputRef"
          :placeholder="t('subscriptions.customUaPlaceholder')"
          :value="editingSubscription.customUserAgent ?? ''"
          class="block h-8 w-full px-3 bg-inset border border-line rounded-md text-fg font-mono text-xs focus:outline-hidden focus:border-line-strong"
          data-testid="subscription-custom-ua-input"
          type="text"
          @input="handleCustomUaInput"
        />
      </div>
      <p v-if="editingSubscription.customUserAgent" class="text-xs font-mono text-fg-subtle mt-1">
        {{ t('subscriptions.currentUa', { ua: editingSubscription.customUserAgent }) }}
      </p>
    </div>

    <!-- 自定义请求头 -->
    <div class="pt-3 border-t border-line">
      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-1.5 min-w-0">
          <span class="text-xs font-medium text-fg-muted">{{ t('subscriptions.customHeadersLabel') }}</span>
          <SettingHelpTip test-id="sub-custom-headers-tip">
            <p>{{ t('subscriptions.customHeadersHint') }}</p>
            <p class="mt-1 text-fg-subtle">{{ t('subscriptions.customHeadersOptional') }}</p>
          </SettingHelpTip>
        </div>
        <button
          class="h-7 inline-flex items-center gap-1 px-2.5 text-xs font-medium rounded-md border border-line bg-transparent text-fg-muted hover:text-fg hover:bg-hover transition-colors cursor-pointer"
          data-testid="add-custom-header-btn"
          type="button"
          @click="addHeaderRow()"
        >
          <Plus class="h-3.5 w-3.5" />
          <span>{{ t('subscriptions.customHeadersAdd') }}</span>
        </button>
      </div>

      <div class="mt-2 flex flex-wrap gap-1.5">
        <button
          v-for="headerName in COMMON_CUSTOM_HEADER_NAMES"
          :key="headerName"
          :data-testid="`quick-header-chip-${headerName}`"
          class="h-6 inline-flex items-center justify-center px-2 text-xs font-mono rounded-md border border-line bg-inset text-fg-muted hover:text-fg hover:border-line-strong transition-colors cursor-pointer"
          type="button"
          @click="addHeaderRow(headerName)"
        >
          + {{ headerName }}
        </button>
      </div>

      <div v-if="headerRows.length > 0" class="mt-2 space-y-2">
        <div v-for="(row, index) in headerRows" :key="index" class="space-y-1">
          <div class="flex flex-col sm:flex-row sm:items-center gap-2">
            <input
              :data-testid="`custom-header-name-${index}`"
              :placeholder="t('subscriptions.customHeadersNamePlaceholder')"
              :value="row.name"
              class="w-full sm:w-44 sm:shrink-0 h-8 px-2.5 bg-inset border border-line rounded-md text-fg font-mono text-xs focus:outline-hidden focus:border-line-strong"
              type="text"
              @input="updateHeaderRow(index, { name: ($event.target as HTMLInputElement).value })"
            />
            <div class="flex items-center gap-2 flex-1 min-w-0">
              <input
                :data-testid="`custom-header-value-${index}`"
                :placeholder="t('subscriptions.customHeadersValuePlaceholder')"
                :value="row.value"
                class="flex-1 min-w-0 h-8 px-2.5 bg-inset border border-line rounded-md text-fg font-mono text-xs focus:outline-hidden focus:border-line-strong"
                type="text"
                @input="updateHeaderRow(index, { value: ($event.target as HTMLInputElement).value })"
              />
              <button
                :aria-label="t('subscriptions.customHeadersRemove')"
                :data-testid="`remove-custom-header-${index}`"
                class="p-1.5 rounded-md border border-line bg-transparent text-fg-muted hover:text-red-500 hover:border-red-500/40 transition-colors cursor-pointer shrink-0"
                type="button"
                @click="removeHeaderRow(index)"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
          <p
            v-if="getRowError(row)"
            :data-testid="`custom-header-error-${index}`"
            class="text-xs text-amber-600 dark:text-amber-400"
          >
            {{ getRowError(row) }}
          </p>
        </div>
      </div>
    </div>
  </template>

  <!-- 官网 -->
  <div>
    <div class="flex items-center gap-1.5">
      <label class="block text-xs font-medium text-fg-muted" for="sub-edit-website">
        {{ t('subscriptions.websiteLabel') }}
      </label>
      <SettingHelpTip :content="t('subscriptions.websiteHint')" test-id="sub-website-tip" />
    </div>
    <input
      id="sub-edit-website"
      :value="editingSubscription.website ?? ''"
      class="mt-1 block h-9 w-full px-3 bg-inset border border-line rounded-md text-fg font-mono text-sm focus:outline-hidden focus:border-line-strong"
      inputmode="url"
      placeholder="https://example.com"
      type="url"
      @input="updateField({ website: ($event.target as HTMLInputElement).value })"
    />
  </div>

  <!-- 备注 -->
  <div>
    <label class="block text-xs font-medium text-fg-muted">{{ t('subscriptions.notesLabel') }}</label>
    <Textarea
      :model-value="editingSubscription.notes"
      :placeholder="t('subscriptions.notesPlaceholder')"
      class="mt-1 px-3 py-2 text-sm text-fg"
      rows="2"
      @update:model-value="updateField({ notes: String($event ?? '') })"
    />
  </div>

  <!-- 开关选项 -->
  <div
    class="rounded-md border border-line bg-inset/20 overflow-hidden grid grid-cols-1 sm:grid-cols-2 [&>*]:border-t [&>*]:border-line-subtle [&>*:first-child]:border-t-0 sm:[&>*:nth-child(2)]:border-t-0 sm:[&>*:nth-child(even)]:border-l"
    data-testid="subscription-advanced-switches"
  >
    <div v-if="!isLocalSource" class="flex items-center justify-between gap-2 px-3 py-2.5">
      <div class="flex items-center gap-1 min-w-0">
        <span :title="t('subscriptions.autoUpdateTitle')" class="text-xs font-medium text-fg truncate">
          {{ t('subscriptions.autoUpdateTitle') }}
        </span>
        <SettingHelpTip :content="t('subscriptions.autoUpdateDesc')" test-id="sub-auto-update-tip" />
      </div>
      <Switch
        :model-value="editingSubscription.autoUpdate !== false"
        class="shrink-0"
        data-testid="subscription-auto-update-switch"
        @update:model-value="updateField({ autoUpdate: Boolean($event) })"
      />
    </div>

    <div v-if="!isLocalSource" class="flex items-center justify-between gap-2 px-3 py-2.5">
      <div class="flex items-center gap-1 min-w-0">
        <span :title="t('subscriptions.nodeCacheTitle')" class="text-xs font-medium text-fg truncate">
          {{ t('subscriptions.nodeCacheTitle') }}
        </span>
        <SettingHelpTip :content="t('subscriptions.nodeCacheDesc')" test-id="sub-node-cache-tip" />
      </div>
      <Switch
        :model-value="Boolean(editingSubscription.enableNodeCache)"
        class="shrink-0"
        @update:model-value="updateField({ enableNodeCache: Boolean($event) })"
      />
    </div>

    <div v-if="!isLocalSource" class="flex items-center justify-between gap-2 px-3 py-2.5">
      <div class="flex items-center gap-1 min-w-0">
        <span :title="t('subscriptions.skipInitialFetchTitle')" class="text-xs font-medium text-fg truncate">
          {{ t('subscriptions.skipInitialFetchTitle') }}
        </span>
        <SettingHelpTip :content="t('subscriptions.skipInitialFetchDesc')" test-id="sub-skip-initial-fetch-tip" />
      </div>
      <Switch
        :model-value="Boolean(editingSubscription.skipInitialFetch)"
        class="shrink-0"
        data-testid="subscription-skip-initial-fetch-switch"
        @update:model-value="updateField({ skipInitialFetch: Boolean($event) })"
      />
    </div>

    <div v-if="!isLocalSource" class="flex items-center justify-between gap-2 px-3 py-2.5">
      <div class="flex items-center gap-1 min-w-0">
        <span :title="t('subscriptions.clashProxyProviderTitle')" class="text-xs font-medium text-fg truncate">
          {{ t('subscriptions.clashProxyProviderTitle') }}
        </span>
        <SettingHelpTip :content="t('subscriptions.clashProxyProviderDesc')" test-id="sub-clash-provider-tip" />
      </div>
      <Switch
        :model-value="Boolean(editingSubscription.clashProxyProvider)"
        class="shrink-0"
        data-testid="subscription-clash-provider-switch"
        @update:model-value="updateField({ clashProxyProvider: Boolean($event) })"
      />
    </div>

    <div class="flex items-center justify-between gap-2 px-3 py-2.5">
      <div class="flex items-center gap-1 min-w-0">
        <span :title="t('subscriptions.plusAsSpaceTitle')" class="text-xs font-medium text-fg truncate">
          {{ t('subscriptions.plusAsSpaceTitle') }}
        </span>
        <SettingHelpTip :content="t('subscriptions.plusAsSpaceDesc')" test-id="sub-plus-as-space-tip" />
      </div>
      <Switch
        :model-value="Boolean(editingSubscription.plusAsSpace)"
        class="shrink-0"
        @update:model-value="updateField({ plusAsSpace: Boolean($event) })"
      />
    </div>

    <div class="flex items-center justify-between gap-2 px-3 py-2.5">
      <div class="flex items-center gap-1 min-w-0">
        <span :title="t('subscriptions.excludeTrafficTitle')" class="text-xs font-medium text-fg truncate">
          {{ t('subscriptions.excludeTrafficTitle') }}
        </span>
        <SettingHelpTip :content="t('subscriptions.excludeTrafficDesc')" test-id="sub-exclude-traffic-tip" />
      </div>
      <Switch
        :model-value="Boolean(editingSubscription.excludeTraffic)"
        class="shrink-0"
        @update:model-value="updateField({ excludeTraffic: Boolean($event) })"
      />
    </div>
  </div>
</template>
