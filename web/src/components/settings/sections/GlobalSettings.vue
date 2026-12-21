<script lang="ts" setup>
import { computed, onMounted, ref } from 'vue';
import { getActivePinia } from 'pinia';
import type {
  NodeProbeConfig,
  NodeProbeEngine,
  NodeProbePreset,
  OperatorRule,
  ProfilePrefixSettings,
  RegionOverrideRule,
} from '@/core/types.js';
import { Cpu, Gauge, List, Map, SlidersHorizontal } from '@lucide/vue';
import OperatorChain from '@/components/operators/OperatorChain.vue';
import OperatorDiffModal from '@/components/modals/OperatorDiffModal.vue';
import { Button } from '@/components/ui/button/index.js';
import EditableSelect from '@/components/ui/EditableSelect.vue';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import SettingCard from '@/components/settings/SettingCard.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { DEFAULT_PROBE_URL } from '@/core/domain/default-settings.js';
import {
  normalizeNodeProbeConfig,
  PROBE_CONCURRENCY_OPTIONS,
  PROBE_DOWNLOAD_URL_OPTIONS,
  PROBE_TEST_URL_OPTIONS,
  PROBE_TIMEOUT_OPTIONS,
} from '@/composables/useNodeProbe.js';
import { useI18n } from '@/i18n/index.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

import CoreManagerCard from '@/components/settings/sections/CoreManagerCard.vue';

const { t } = useI18n();
const hasPinia = Boolean(getActivePinia());
const agentStore = hasPinia ? useAgentStore() : null;
const toastStore = hasPinia ? useToastStore() : null;

const availableProbeCores = computed(() => agentStore?.availableProbeCores ?? null);
const isAgentUnavailable = computed(() => availableProbeCores.value !== null && availableProbeCores.value.length === 0);
const formattedAvailableCores = computed(() =>
  (availableProbeCores.value || [])
    .map((c) => (c === 'xray' ? 'Xray' : c === 'mihomo' ? 'Mihomo' : c))
    .join(' · '),
);

onMounted(() => {
  if (agentStore) {
    void agentStore.refreshProbeCores(false);
  }
});

function handleCoreManagerFlash(message: string, isError = false): void {
  toastStore?.showToast(message, isError ? 'error' : 'success');
}

function handleCoreManagerChanged(): void {
  if (agentStore) {
    void agentStore.refreshProbeCores(true);
  }
}

const props = withDefaults(
  defineProps<{
    settings: AppSettingsConfig;
    highlightedFocusId?: string;
  }>(),
  {
    highlightedFocusId: '',
  },
);

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const buildDefaultPrefixSettings = (): ProfilePrefixSettings => ({
  enableManualNodes: true,
  enableSubscriptions: true,
  manualNodePrefix: '手动节点',
  subscriptionPrefix: '',
  prependTagName: false,
});

const defaultPrefixSettings = computed<ProfilePrefixSettings>(() => ({
  ...buildDefaultPrefixSettings(),
  ...props.settings?.defaultPrefixSettings,
}));

const defaultOperators = computed<OperatorRule[]>(() =>
  Array.isArray(props.settings?.defaultOperators) ? props.settings.defaultOperators : [],
);
const showGlobalOperatorDiff = ref(false);

const regionOverrides = computed<RegionOverrideRule[]>(() =>
  Array.isArray(props.settings?.regionOverrides) ? props.settings.regionOverrides : [],
);

function patchSettings(patch: Partial<AppSettingsConfig>): void {
  emit('update:settings', {
    ...props.settings,
    ...patch,
  });
}

function patchPrefixSettings(patch: Partial<ProfilePrefixSettings>): void {
  patchSettings({
    defaultPrefixSettings: {
      ...defaultPrefixSettings.value,
      ...patch,
    },
  });
}

const globalSwitches = computed(() => [
  {
    testId: 'global-switch-manual-node-prefix',
    labelKey: 'settings.globalManualNodePrefixSwitch',
    value: defaultPrefixSettings.value.enableManualNodes !== false,
    update: (val: boolean) => patchPrefixSettings({ enableManualNodes: val }),
  },
  {
    testId: 'global-switch-subscription-prefix',
    labelKey: 'settings.globalSubscriptionPrefixSwitch',
    value: defaultPrefixSettings.value.enableSubscriptions !== false,
    update: (val: boolean) => patchPrefixSettings({ enableSubscriptions: val }),
  },
  {
    testId: 'global-switch-prepend-tag-name',
    labelKey: 'settings.globalPrependTagNameSwitch',
    value: Boolean(defaultPrefixSettings.value.prependTagName),
    update: (val: boolean) => patchPrefixSettings({ prependTagName: val }),
  },
  {
    testId: 'global-switch-flag-emoji',
    labelKey: 'settings.globalFlagEmojiSwitch',
    value: props.settings.enableFlagEmoji !== false,
    update: (val: boolean) => patchSettings({ enableFlagEmoji: val }),
  },
]);

function addRegionOverride(): void {
  patchSettings({
    regionOverrides: [...regionOverrides.value, { pattern: '', region: '美国', flags: 'i' }],
  });
}

function updateRegionOverride(index: number, patch: Partial<RegionOverrideRule>): void {
  const next = regionOverrides.value.map((rule, idx) => (idx === index ? { ...rule, ...patch } : rule));
  patchSettings({ regionOverrides: next });
}

function removeRegionOverride(index: number): void {
  patchSettings({
    regionOverrides: regionOverrides.value.filter((_, idx) => idx !== index),
  });
}

const nodeProbeConfig = computed<NodeProbeConfig>(() => normalizeNodeProbeConfig(props.settings?.nodeProbeConfig));

function patchNodeProbeConfig(patch: Partial<NodeProbeConfig>): void {
  patchSettings({
    nodeProbeConfig: normalizeNodeProbeConfig({ ...nodeProbeConfig.value, ...patch }),
  });
}
</script>

<template>
  <div class="space-y-4">
    <SettingCard :description="t('settings.globalNodeSettingsDesc')" :title="t('settings.globalNodeSettingsTitle')">
      <template #icon>
        <List class="h-4 w-4" />
      </template>

      <div class="space-y-4">
        <div class="max-w-md">
          <Label class="mb-1.5">{{ t('settings.globalManualNodePrefix') }}</Label>
          <Input
            :model-value="defaultPrefixSettings.manualNodePrefix"
            @update:model-value="patchPrefixSettings({ manualNodePrefix: String($event ?? '') })"
          />
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
          <div v-for="item in globalSwitches" :key="item.labelKey" class="setting-switch-card">
            <span class="truncate text-xs font-medium text-fg-muted">{{ t(item.labelKey) }}</span>
            <Switch
              :data-testid="item.testId"
              :model-value="item.value"
              class="shrink-0"
              @update:model-value="item.update(Boolean($event))"
            />
          </div>
        </div>
      </div>
    </SettingCard>

    <SettingCard :description="t('settings.regionOverridesDesc')" :title="t('settings.regionOverridesTitle')">
      <template #icon>
        <Map class="h-4 w-4" />
      </template>
      <template #actions>
        <Button class="h-7 shrink-0" size="sm" type="button" variant="primary" @click="addRegionOverride">
          {{ t('settings.regionOverrideAdd') }}
        </Button>
      </template>

      <p
        v-if="!regionOverrides.length"
        class="rounded-lg border border-dashed border-line bg-card-well/40 py-6 text-center text-xs text-fg-subtle"
      >
        {{ t('settings.regionOverridesEmpty') }}
      </p>

      <div v-else>
        <div
          class="hidden md:grid md:grid-cols-[1fr_160px_96px_68px] gap-3 pb-1.5 text-xs font-medium text-fg-muted"
        >
          <span>{{ t('settings.regionOverridePattern') }}</span>
          <span>{{ t('settings.regionOverrideRegion') }}</span>
          <span>{{ t('settings.regionOverrideFlags') }}</span>
          <span aria-hidden="true"></span>
        </div>

        <div class="divide-y divide-line-subtle">
          <div
            v-for="(rule, index) in regionOverrides"
            :key="index"
            class="grid grid-cols-1 gap-3 py-2.5 first:pt-0 last:pb-0 md:grid-cols-[1fr_160px_96px_68px] items-end"
          >
            <div>
              <Label class="mb-1.5 md:hidden">{{ t('settings.regionOverridePattern') }}</Label>
              <Input
                :model-value="rule.pattern"
                :placeholder="t('settings.regionOverridePatternPlaceholder')"
                @update:model-value="updateRegionOverride(index, { pattern: String($event ?? '') })"
              />
            </div>
            <div>
              <Label class="mb-1.5 md:hidden">{{ t('settings.regionOverrideRegion') }}</Label>
              <Input
                :model-value="rule.region"
                :placeholder="t('settings.regionOverrideRegionPlaceholder')"
                @update:model-value="updateRegionOverride(index, { region: String($event ?? '') })"
              />
            </div>
            <div>
              <Label class="mb-1.5 md:hidden">{{ t('settings.regionOverrideFlags') }}</Label>
              <Input
                :model-value="rule.flags"
                placeholder="i"
                @update:model-value="updateRegionOverride(index, { flags: String($event ?? '') })"
              />
            </div>
            <div>
              <Button class="h-9 w-full" size="sm" type="button" variant="danger" @click="removeRegionOverride(index)">
                {{ t('actions.delete') }}
              </Button>
            </div>
          </div>
        </div>
      </div>
    </SettingCard>

    <SettingCard
      :description="t('settings.globalDefaultOperatorsDesc')"
      :title="t('settings.globalDefaultOperatorsTitle')"
    >
      <template #icon>
        <SlidersHorizontal class="h-4 w-4" />
      </template>
      <template #actions>
        <span class="bezel-header-badge font-mono font-medium">{{ t('settings.globalDefaultBadge') }}</span>
      </template>

      <OperatorChain
        :model-value="defaultOperators"
        show-preview
        @preview="showGlobalOperatorDiff = true"
        @update:model-value="patchSettings({ defaultOperators: $event })"
      />
    </SettingCard>

    <OperatorDiffModal
      v-if="showGlobalOperatorDiff"
      v-model:show="showGlobalOperatorDiff"
      :operators="defaultOperators"
    />

    <SettingCard :description="t('settings.nodeProbeSettingsDesc')" :title="t('settings.nodeProbeSettingsTitle')">
      <template #icon>
        <Gauge class="h-4 w-4" />
      </template>
      <template #actions>
        <div v-if="agentStore && availableProbeCores !== null" class="flex items-center gap-2 shrink-0">
          <span class="bezel-header-badge">
            <Cpu v-if="isAgentUnavailable" class="h-3.5 w-3.5 shrink-0 text-amber-500" />
            <span v-else class="h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-500"></span>
            <span>{{
              isAgentUnavailable
                ? t('manualNodes.pingAgentCoreNotInstalled')
                : t('manualNodes.pingAgentCoresReady', { cores: formattedAvailableCores })
            }}</span>
          </span>
        </div>
      </template>

      <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
        <div>
          <label class="block text-xs font-medium text-fg-muted mb-1.5">{{ t('settings.nodeProbeDefaultPreset') }}</label>
          <Select
            :model-value="nodeProbeConfig.preset"
            @update:model-value="patchNodeProbeConfig({ preset: $event as NodeProbePreset })"
          >
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="inspect">{{ t('manualNodes.probePresetInspectShort') }}</SelectItem>
              <SelectItem value="tcping">{{ t('manualNodes.probePresetTcpingShort') }}</SelectItem>
              <SelectItem value="standard">{{ t('manualNodes.probePresetStandardShort') }}</SelectItem>
              <SelectItem value="speed">{{ t('manualNodes.probePresetSpeedShort') }}</SelectItem>
            </SelectContent>
          </Select>
        </div>

        <div>
          <label class="block text-xs font-medium text-fg-muted mb-1.5">{{ t('settings.nodeProbeEngineLabel') }}</label>
          <Select
            :model-value="nodeProbeConfig.engine || 'auto'"
            @update:model-value="patchNodeProbeConfig({ engine: $event as NodeProbeEngine })"
          >
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="auto">{{ t('settings.nodeProbeEngineAuto') }}</SelectItem>
              <SelectItem value="sing-box">sing-box</SelectItem>
              <SelectItem value="xray">Xray</SelectItem>
              <SelectItem value="mihomo">Mihomo</SelectItem>
            </SelectContent>
          </Select>
        </div>

        <div>
          <label class="block text-xs font-medium text-fg-muted mb-1.5">
            {{ t('manualNodes.pingAgentSpeedConcurrencyLabel') }}
          </label>
          <Select
            :model-value="String(nodeProbeConfig.speedConcurrency)"
            @update:model-value="patchNodeProbeConfig({ speedConcurrency: Number($event) })"
          >
            <SelectTrigger class="font-mono">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="c in PROBE_CONCURRENCY_OPTIONS" :key="c" :value="String(c)">
                {{ c === 2 ? t('manualNodes.pingAgentConcurrencyRecommended', { count: c }) : c }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>

        <div>
          <label class="block text-xs font-medium text-fg-muted mb-1.5">
            {{ t('manualNodes.pingAgentSpeedTimeoutLabel') }}
          </label>
          <Select
            :model-value="String(nodeProbeConfig.speedTimeoutSec)"
            @update:model-value="patchNodeProbeConfig({ speedTimeoutSec: Number($event) })"
          >
            <SelectTrigger class="font-mono">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="sec in PROBE_TIMEOUT_OPTIONS" :key="sec" :value="String(sec)">
                {{ t('manualNodes.pingAgentSeconds', { count: sec }) }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>

      <div class="mt-4 grid grid-cols-1 sm:grid-cols-2 gap-4">
        <div>
          <div class="flex h-5 items-center gap-1 mb-1.5">
            <Label for="global-probe-download-url">
              {{ t('manualNodes.pingAgentDownloadUrlLabel') }}
            </Label>
            <SettingHelpTip :content="t('manualNodes.pingAgentSpeedHint')" test-id="global-probe-speed-hint-tip" />
          </div>
          <EditableSelect
            id="global-probe-download-url"
            :model-value="nodeProbeConfig.downloadUrl"
            :options="PROBE_DOWNLOAD_URL_OPTIONS"
            :placeholder="t('manualNodes.pingAgentDownloadUrlPlaceholder')"
            input-test-id="global-probe-download-url-input"
            size="default"
            trigger-test-id="global-probe-download-url-trigger"
            @commit="patchNodeProbeConfig({ downloadUrl: $event })"
          />
        </div>

        <div>
          <div class="flex h-5 items-center gap-1 mb-1.5">
            <Label for="global-probe-test-url">
              {{ t('manualNodes.pingAgentTestUrlLabel') }}
            </Label>
          </div>
          <EditableSelect
            id="global-probe-test-url"
            :model-value="nodeProbeConfig.testUrl"
            :options="PROBE_TEST_URL_OPTIONS"
            :placeholder="DEFAULT_PROBE_URL"
            input-test-id="global-probe-test-url-input"
            size="default"
            trigger-test-id="global-probe-test-url-trigger"
            @commit="patchNodeProbeConfig({ testUrl: $event })"
          />
        </div>
      </div>
    </SettingCard>

    <CoreManagerCard
      v-if="agentStore"
      :highlighted-focus-id="highlightedFocusId"
      @changed="handleCoreManagerChanged"
      @flash="handleCoreManagerFlash"
    />
  </div>
</template>
