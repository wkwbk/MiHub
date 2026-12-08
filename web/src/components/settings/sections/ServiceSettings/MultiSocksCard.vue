<script lang="ts" setup>
import { computed } from 'vue';
import { useI18n } from '@/i18n/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

const { t } = useI18n();

const props = defineProps<{
  settings: AppSettingsConfig;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

function patchSettings(patch: Partial<AppSettingsConfig>): void {
  emit('update:settings', {
    ...props.settings,
    ...patch,
  });
}

const defaultMultiSocksStartPortError = computed(() => {
  const raw = props.settings.defaultMultiSocksStartPort;
  if (raw === undefined || raw === null) return '';
  const num = Number(raw);
  return Number.isInteger(num) && num >= 1024 && num <= 60000 ? '' : t('settings.invalidStartPortError');
});
</script>

<template>
  <div class="space-y-4">
    <div class="flex items-center justify-between gap-6">
      <div class="flex items-center gap-1.5 min-w-0">
        <p class="text-sm font-medium text-fg">{{ t('settings.defaultMultiSocksEnabledTitle') }}</p>
        <SettingHelpTip :content="t('settings.defaultMultiSocksEnabledDesc')" />
      </div>
      <Switch
        :model-value="Boolean(settings.defaultMultiSocksEnabled)"
        class="shrink-0"
        @update:model-value="patchSettings({ defaultMultiSocksEnabled: Boolean($event) })"
      />
    </div>

    <div v-if="settings.defaultMultiSocksEnabled" class="space-y-4 pt-4 border-t border-line-subtle">
      <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div>
          <Label class="mb-1.5" for="setting-defaultMultiSocksStartPort">{{
            t('settings.defaultMultiSocksStartPortLabel')
          }}</Label>
          <Input
            id="setting-defaultMultiSocksStartPort"
            :aria-invalid="Boolean(defaultMultiSocksStartPortError) || undefined"
            :class="defaultMultiSocksStartPortError && 'border-red-500 focus:border-red-500'"
            :model-value="settings.defaultMultiSocksStartPort ?? 42001"
            placeholder="42001"
            type="number"
            @update:model-value="
              patchSettings({
                defaultMultiSocksStartPort: Number.parseInt(String($event ?? ''), 10) || 0,
              })
            "
          />
          <p v-if="defaultMultiSocksStartPortError" class="mt-1 text-xs text-status-danger">
            {{ defaultMultiSocksStartPortError }}
          </p>
        </div>

        <div>
          <label class="block text-xs font-medium text-fg-muted mb-1.5">{{
            t('settings.defaultMultiSocksListenLabel')
          }}</label>
          <Select
            :model-value="settings.defaultMultiSocksListen || '127.0.0.1'"
            @update:model-value="
              patchSettings({ defaultMultiSocksListen: String($event || '127.0.0.1') as '127.0.0.1' | '0.0.0.0' })
            "
          >
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="127.0.0.1">127.0.0.1</SelectItem>
              <SelectItem value="0.0.0.0">0.0.0.0</SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>

      <div class="flex items-center justify-between gap-6">
        <div class="flex items-center gap-1.5 min-w-0">
          <p class="text-xs font-medium text-fg">{{ t('settings.defaultMultiSocksLiteLabel') }}</p>
          <SettingHelpTip :content="t('settings.defaultMultiSocksLiteDesc')" />
        </div>
        <Switch
          :model-value="Boolean(settings.defaultMultiSocksLite)"
          class="shrink-0"
          data-testid="default-multisocks-lite-switch"
          @update:model-value="patchSettings({ defaultMultiSocksLite: Boolean($event) })"
        />
      </div>
    </div>
  </div>
</template>
