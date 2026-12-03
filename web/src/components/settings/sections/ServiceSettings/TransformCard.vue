<script setup lang="ts">
import { computed } from 'vue';
import { Cpu, FileText } from '@lucide/vue';
import type { TransformMode } from '@/core/types.js';
import TransformSchemeEditor from '@/components/forms/TransformSchemeEditor.vue';
import { Switch } from '@/components/ui/switch/index.js';
import SettingCard from '@/components/settings/SettingCard.vue';
import TabbedSettingCard from '@/components/settings/TabbedSettingCard.vue';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import { useI18n } from '@/i18n/index.js';

const { t } = useI18n();

const props = defineProps<{
  settings: AppSettingsConfig;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const activeTransformMode = computed<TransformMode>(() => {
  const rawMode = props.settings?.transformMode;
  return rawMode === 'template' || rawMode === 'external' ? rawMode : 'smart';
});

const modeTabs = computed<Array<{ value: TransformMode; label: string; testId: string }>>(() => [
  { value: 'smart', label: t('settings.transformModeSmart'), testId: 'mode-btn-smart' },
  { value: 'template', label: t('settings.transformModeTemplate'), testId: 'mode-btn-template' },
  { value: 'external', label: t('settings.transformModeExternal'), testId: 'mode-btn-external' },
]);

function setTransformMode(mode: TransformMode): void {
  emit('update:settings', {
    ...props.settings,
    transformMode: mode,
  });
}

function patchCommonToggle(settingKey: 'enableUdp' | 'skipCertVerify', value: boolean): void {
  emit('update:settings', {
    ...props.settings,
    [settingKey]: value,
  });
}

const commonSwitches = computed(() => [
  {
    key: 'udp',
    testId: 'common-switch-udp',
    label: t('settings.transformUdp'),
    value: props.settings?.enableUdp !== false,
    update: (val: boolean) => patchCommonToggle('enableUdp', val),
  },
  {
    key: 'scv',
    testId: 'common-switch-scv',
    label: t('settings.transformSkipCert'),
    value: Boolean(props.settings?.skipCertVerify),
    update: (val: boolean) => patchCommonToggle('skipCertVerify', val),
  },
]);
</script>

<template>
  <div class="space-y-4">
    <TabbedSettingCard
      :description="t('settings.transformRulesDesc')"
      :model-value="activeTransformMode"
      :tabs="modeTabs"
      :title="t('settings.transformRulesTitle')"
      tabs-test-id="transform-mode-tabs"
      tone="purple"
      @update:model-value="(val) => setTransformMode(val as TransformMode)"
    >
      <template #icon>
        <FileText class="h-4 w-4" />
      </template>

      <TransformSchemeEditor
        :hide-mode-tabs="true"
        :model="settings"
        scope="global"
        @update:model="emit('update:settings', $event as AppSettingsConfig)"
      />
    </TabbedSettingCard>

    <SettingCard
      :description="t('settings.transformCommonParamsDesc')"
      :title="t('settings.transformCommonParamsTitle')"
      data-testid="common-transform-params"
    >
      <template #icon>
        <Cpu class="h-4 w-4" />
      </template>

      <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
        <div v-for="item in commonSwitches" :key="item.key" class="setting-switch-card">
          <span class="truncate text-xs font-medium text-fg-muted">{{ item.label }}</span>
          <Switch
            :data-testid="item.testId"
            :model-value="item.value"
            @update:model-value="item.update(Boolean($event))"
          />
        </div>
      </div>
    </SettingCard>
  </div>
</template>
