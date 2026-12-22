<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import type { AdvancedBaseConfig } from '@/core/types.js';
import { Trash2 } from '@lucide/vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import { useI18n } from '@/i18n/index.js';
import { normalizeAdvancedBaseConfig } from '@/core/domain/visual-rules-catalog.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

const { t } = useI18n();

const props = defineProps<{
  settings: AppSettingsConfig;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const advanced = computed<AdvancedBaseConfig>(() => normalizeAdvancedBaseConfig(props.settings?.advancedBaseConfig));

function patchAdvanced(patch: Partial<AdvancedBaseConfig>): void {
  emit('update:settings', {
    ...props.settings,
    advancedBaseConfig: {
      ...advanced.value,
      ...patch,
    },
  });
}

type BaseConfigTarget = 'singbox' | 'clash' | 'surge';
const activeBaseConfigTarget = ref<BaseConfigTarget>('singbox');

const baseConfigTargetOptions = [
  { value: 'singbox', label: 'Sing-Box' },
  { value: 'clash', label: 'Clash / Mihomo' },
  { value: 'surge', label: 'Surge' },
];

const activeBaseConfigText = computed({
  get: () => advanced.value.baseConfig?.[activeBaseConfigTarget.value] || '',
  set: (val: string) => {
    const baseConfig = advanced.value.baseConfig || { singbox: '', clash: '', surge: '' };
    patchAdvanced({
      baseConfig: {
        ...baseConfig,
        [activeBaseConfigTarget.value]: val,
      },
    });
  },
});

const baseConfigValidationError = ref('');
let baseConfigValidateSeq = 0;

watch(
  [activeBaseConfigText, activeBaseConfigTarget],
  async ([rawText, target]) => {
    const seq = ++baseConfigValidateSeq;
    const raw = String(rawText || '').trim();
    if (!raw) {
      baseConfigValidationError.value = '';
      return;
    }
    if (target === 'singbox') {
      try {
        const parsed = JSON.parse(raw);
        baseConfigValidationError.value =
          !parsed || typeof parsed !== 'object' || Array.isArray(parsed)
            ? t('settings.visualBaseConfigMustBeObject')
            : '';
      } catch {
        baseConfigValidationError.value = t('settings.dnsOverrideInvalidJson');
      }
      return;
    }
    if (target === 'clash') {
      try {
        const yaml = await import('js-yaml');
        if (seq !== baseConfigValidateSeq) return;
        const parsed = yaml.load(raw);
        if (seq !== baseConfigValidateSeq) return;
        baseConfigValidationError.value =
          !parsed || typeof parsed !== 'object' || Array.isArray(parsed)
            ? t('settings.visualBaseConfigMustBeObject')
            : '';
      } catch {
        if (seq !== baseConfigValidateSeq) return;
        baseConfigValidationError.value = t('settings.dnsOverrideInvalidYaml');
      }
      return;
    }
    baseConfigValidationError.value = '';
  },
  { immediate: true },
);

function clearActiveBaseConfig(): void {
  activeBaseConfigText.value = '';
}
</script>

<template>
  <div class="space-y-6">
    <div class="space-y-4">
      <div class="flex items-center justify-between gap-6">
        <div class="flex items-center gap-1.5 min-w-0">
          <p class="text-sm font-medium text-fg">{{ t('settings.visualEnableClashApi') }}</p>
          <SettingHelpTip :content="t('settings.visualEnableClashApiDesc')" />
        </div>
        <Switch
          :model-value="Boolean(advanced.enableClashApi)"
          class="shrink-0"
          data-testid="clash-api-switch"
          @update:model-value="patchAdvanced({ enableClashApi: Boolean($event) })"
        />
      </div>

      <Transition name="setting-reveal">
        <div
          v-if="advanced.enableClashApi"
          class="grid grid-cols-1 gap-4 border-t border-line-subtle pt-4 md:grid-cols-2"
        >
          <div>
            <label class="mb-1.5 block text-xs font-medium text-fg-muted">
              {{ t('settings.visualExternalController') }}
            </label>
            <Input
              :model-value="advanced.externalController"
              class="font-mono text-xs"
              placeholder="0.0.0.0:9090"
              type="text"
              @update:model-value="patchAdvanced({ externalController: String($event ?? '') })"
            />
          </div>
          <div>
            <label class="mb-1.5 block text-xs font-medium text-fg-muted">
              {{ t('settings.visualExternalUiUrl') }}
            </label>
            <Input
              :model-value="advanced.externalUiDownloadUrl"
              :placeholder="t('settings.visualExternalUiUrlPlaceholder')"
              class="font-mono text-xs"
              type="text"
              @update:model-value="patchAdvanced({ externalUiDownloadUrl: String($event ?? '') })"
            />
          </div>
        </div>
      </Transition>
    </div>

    <div class="space-y-2.5 border-t border-line pt-5" data-testid="visual-advanced-editor">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-1.5">
          <h4 class="text-sm font-medium text-fg">{{ t('settings.visualBaseConfigTitle') }}</h4>
          <SettingHelpTip :content="`${t('settings.visualBaseConfigDesc')} ${t('settings.visualBaseConfigHint')}`" />
        </div>
        <div class="w-full sm:w-44">
          <Select v-model="activeBaseConfigTarget">
            <SelectTrigger size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="opt in baseConfigTargetOptions" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>

      <Textarea
        v-model="activeBaseConfigText"
        :placeholder="t('settings.visualBaseConfigPlaceholder')"
        class="min-h-32.5 p-3 font-mono text-xs"
      />
      <div v-if="baseConfigValidationError || activeBaseConfigText" class="flex items-center justify-between gap-2">
        <p v-if="baseConfigValidationError" class="text-xs text-status-danger">
          {{ baseConfigValidationError }}
        </p>
        <Button
          v-if="activeBaseConfigText"
          class="ml-auto shrink-0"
          size="xs"
          type="button"
          variant="destructive"
          @click="clearActiveBaseConfig"
        >
          <Trash2 class="h-3 w-3" />
          {{ t('settings.visualBaseConfigClear') }}
        </Button>
      </div>
    </div>
  </div>
</template>
