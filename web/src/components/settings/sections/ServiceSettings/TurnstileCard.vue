<script lang="ts" setup>
import { computed } from 'vue';
import type { TurnstileConfig } from '@/core/types.js';
import { ShieldCheck } from '@lucide/vue';
import SecretInput from '@/components/settings/SecretInput.vue';
import SettingCard from '@/components/settings/SettingCard.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { Input } from '@/components/ui/input/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { useI18n } from '@/i18n/index.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

const { t } = useI18n();

const props = defineProps<{
  settings: AppSettingsConfig;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const turnstileConfig = computed<TurnstileConfig>({
  get() {
    return {
      ...DEFAULT_SETTINGS.turnstile,
      ...props.settings?.turnstile,
    };
  },
  set(value: TurnstileConfig) {
    emit('update:settings', {
      ...props.settings,
      turnstile: value,
    });
  },
});

function updateField<K extends keyof TurnstileConfig>(key: K, value: TurnstileConfig[K]): void {
  turnstileConfig.value = {
    ...turnstileConfig.value,
    [key]: value,
  };
}
</script>

<template>
  <SettingCard
    :description="t('settings.turnstileDesc')"
    :no-margin="!turnstileConfig.enabled"
    :title="t('settings.turnstileTitle')"
  >
    <template #icon>
      <ShieldCheck class="h-4 w-4" />
    </template>
    <template #actions>
      <Switch
        :aria-label="t('settings.turnstileEnable')"
        :model-value="Boolean(turnstileConfig.enabled)"
        @update:model-value="updateField('enabled', Boolean($event))"
      />
    </template>

    <Transition name="setting-reveal">
      <div v-if="turnstileConfig.enabled" class="space-y-4">
        <p v-if="turnstileConfig.hasEnvKeys" class="text-xs text-fg-muted leading-relaxed">
          {{ t('settings.turnstileEnvKeysDetected') }}
        </p>

        <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div>
            <div class="flex min-h-5 items-center gap-1 mb-1.5">
              <label class="block text-xs font-medium text-fg-muted">
                {{ t('settings.turnstileSiteKey') }}
              </label>
              <SettingHelpTip :content="t('settings.turnstileSiteKeyHint')" />
            </div>
            <Input
              :model-value="turnstileConfig.siteKey"
              :placeholder="
                turnstileConfig.hasEnvKeys
                  ? t('settings.turnstileEnvFallbackPlaceholder')
                  : t('settings.turnstileSiteKeyPlaceholder')
              "
              autocomplete="off"
              class="font-mono"
              type="text"
              @update:model-value="updateField('siteKey', String($event ?? ''))"
            />
          </div>

          <SecretInput
            :hint="t('settings.turnstileSecretKeyHint')"
            :label="t('settings.turnstileSecretKey')"
            :model-value="turnstileConfig.secretKey"
            :placeholder="
              turnstileConfig.hasSecretKey
                ? t('settings.turnstileSecretSavedPlaceholder')
                : turnstileConfig.hasEnvKeys
                  ? t('settings.turnstileEnvFallbackPlaceholder')
                  : t('settings.turnstileSecretPlaceholder')
            "
            :saved="Boolean(turnstileConfig.hasSecretKey)"
            :status-text="
              !turnstileConfig.hasSecretKey && turnstileConfig.hasEnvKeys ? t('settings.secretEnvConfigured') : ''
            "
            @update:model-value="updateField('secretKey', String($event ?? ''))"
          />
        </div>

        <div class="divide-y divide-line-subtle border-t border-line-subtle pt-2">
          <div class="py-3 flex items-center justify-between gap-4">
            <div class="flex items-center gap-1.5 min-w-0">
              <p class="text-sm font-medium text-fg">{{ t('settings.turnstileGuestbookTitle') }}</p>
              <SettingHelpTip :content="t('settings.turnstileGuestbookDesc')" />
            </div>
            <Switch
              :aria-label="t('settings.turnstileGuestbookTitle')"
              :model-value="turnstileConfig.enableForGuestbook !== false"
              class="shrink-0"
              @update:model-value="updateField('enableForGuestbook', Boolean($event))"
            />
          </div>

          <div class="py-3 space-y-2.5">
            <div class="flex items-center justify-between gap-4">
              <div class="flex items-center gap-1.5 min-w-0">
                <p class="text-sm font-medium text-fg">{{ t('settings.turnstileLoginTitle') }}</p>
                <SettingHelpTip tone="warning">
                  <div class="space-y-1.5">
                    <p>{{ t('settings.turnstileLoginDesc') }}</p>
                    <p>{{ t('settings.turnstileLoginWarning') }}</p>
                  </div>
                </SettingHelpTip>
              </div>
              <Switch
                :aria-label="t('settings.turnstileLoginTitle')"
                :model-value="Boolean(turnstileConfig.enableForLogin)"
                class="shrink-0"
                @update:model-value="updateField('enableForLogin', Boolean($event))"
              />
            </div>
            <p v-if="turnstileConfig.loginDisabledByEnv" class="callout-warning">
              {{ t('settings.turnstileLoginDisabledByEnvHint') }}
            </p>
          </div>
        </div>
      </div>
    </Transition>
  </SettingCard>
</template>
