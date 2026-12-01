<script setup lang="ts">
import { computed } from 'vue';
import { Cpu, FileText } from '@lucide/vue';
import type { TransformMode } from '@/core/types.js';
import TransformSchemeEditor from '@/components/forms/TransformSchemeEditor.vue';
import { Switch } from '@/components/ui/switch/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import SettingCard from '@/components/settings/SettingCard.vue';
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

const modeTabs = computed<Array<{ value: TransformMode; label: string }>>(() => [
  { value: 'smart', label: t('settings.transformModeSmart') },
  { value: 'template', label: t('settings.transformModeTemplate') },
  { value: 'external', label: t('settings.transformModeExternal') },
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
    <SettingCard
      :description="t('settings.transformRulesDesc')"
      :title="t('settings.transformRulesTitle')"
      tone="purple"
    >
      <template #icon>
        <FileText class="h-4 w-4" />
      </template>

      <template #actions>
        <Tabs :model-value="activeTransformMode" @update:model-value="(val) => setTransformMode(val as TransformMode)">
          <TabsList
            class="grid w-full max-w-full grid-cols-3 gap-1 p-1 sm:inline-flex sm:w-auto"
            data-testid="transform-mode-tabs"
          >
            <TabsTrigger
              v-for="tab in modeTabs"
              :key="tab.value"
              :data-testid="`mode-btn-${tab.value}`"
              :value="tab.value"
              class="flex min-h-8 rounded-md border border-transparent px-2.5 py-1 sm:px-3.5 hover:bg-hover data-[state=active]:border-line-strong data-[state=active]:bg-active data-[state=active]:font-semibold data-[state=active]:text-fg"
            >
              {{ tab.label }}
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </template>

      <TransformSchemeEditor
        :hide-mode-tabs="true"
        :model="settings"
        scope="global"
        @update:model="emit('update:settings', $event as AppSettingsConfig)"
      />
    </SettingCard>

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
