<script lang="ts" setup>
import { computed, ref } from 'vue';
import type { ShortLinkConfig } from '@/core/types.js';
import { Link2, Loader2 } from '@lucide/vue';
import SecretInput from '@/components/settings/SecretInput.vue';
import SettingCard from '@/components/settings/SettingCard.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { testShortLinkConnection } from '@/lib/api/resources.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import { useI18n } from '@/i18n/index.js';
import { extractErrorMessage } from '@/utils/error-handler.js';

const { t } = useI18n();

const props = defineProps<{
  settings: AppSettingsConfig;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const isTesting = ref(false);
const testResult = ref<{ success: boolean; message: string } | null>(null);

const shortLinkConfig = computed<ShortLinkConfig>({
  get() {
    return {
      ...DEFAULT_SETTINGS.shortLink,
      ...props.settings?.shortLink,
    };
  },
  set(value: ShortLinkConfig) {
    emit('update:settings', {
      ...props.settings,
      shortLink: value,
    });
  },
});

function updateField<K extends keyof ShortLinkConfig>(key: K, value: ShortLinkConfig[K]): void {
  shortLinkConfig.value = {
    ...shortLinkConfig.value,
    [key]: value,
  };
}

async function handleTestConnection() {
  if (isTesting.value) return;
  isTesting.value = true;
  testResult.value = null;

  try {
    const result = await testShortLinkConnection({
      apiUrl: shortLinkConfig.value.apiUrl,
      apiToken: shortLinkConfig.value.apiToken,
    });
    if (result?.success) {
      testResult.value = {
        success: true,
        message: result.message || t('settings.shortLinkTestSuccess'),
      };
    } else {
      testResult.value = {
        success: false,
        message: result?.error || t('settings.shortLinkTestFailed'),
      };
    }
  } catch (error: unknown) {
    testResult.value = {
      success: false,
      message: extractErrorMessage(error, t('settings.shortLinkTestFailed')),
    };
  } finally {
    isTesting.value = false;
  }
}
</script>

<template>
  <SettingCard
    :description="t('settings.shortLinkDesc')"
    :no-margin="!shortLinkConfig.enabled"
    :title="t('settings.shortLinkTitle')"
    flush
  >
    <template #icon>
      <Link2 class="h-4 w-4" />
    </template>
    <template #actions>
      <Switch
        :aria-label="t('settings.shortLinkEnable')"
        :model-value="Boolean(shortLinkConfig.enabled)"
        @update:model-value="updateField('enabled', Boolean($event))"
      />
    </template>

    <Transition name="setting-reveal">
      <div v-if="shortLinkConfig.enabled" class="bezel-sections">
        <div class="grid grid-cols-1 md:grid-cols-2 gap-6">
          <div>
            <div class="flex min-h-5 items-center gap-1 mb-1.5">
              <label class="block text-xs font-medium text-fg-muted">
                {{ t('settings.shortLinkApiUrl') }}
              </label>
              <SettingHelpTip :content="t('settings.shortLinkApiUrlHint')" />
            </div>
            <Input
              :model-value="shortLinkConfig.apiUrl"
              :placeholder="t('settings.shortLinkApiUrlPlaceholder')"
              class="font-mono"
              type="text"
              @update:model-value="updateField('apiUrl', String($event ?? ''))"
            />
          </div>

          <SecretInput
            :hint="t('settings.shortLinkApiTokenHint')"
            :label="t('settings.shortLinkApiToken')"
            :model-value="shortLinkConfig.apiToken"
            :placeholder="
              shortLinkConfig.hasToken
                ? t('settings.shortLinkTokenSavedPlaceholder')
                : t('settings.shortLinkTokenPlaceholder')
            "
            :saved="Boolean(shortLinkConfig.hasToken)"
            @update:model-value="updateField('apiToken', String($event ?? ''))"
          />
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2.5">
          <span
            v-if="testResult"
            :class="testResult.success ? 'text-status-success' : 'text-status-danger'"
            class="text-xs font-medium"
          >
            {{ testResult.message }}
          </span>
          <Button
            :disabled="isTesting || !String(shortLinkConfig.apiUrl || '').trim()"
            class="ml-auto shrink-0"
            size="sm"
            type="button"
            variant="outline"
            @click="handleTestConnection"
          >
            <Loader2 v-if="isTesting" class="h-3.5 w-3.5 animate-spin" />
            <span>{{ isTesting ? t('settings.shortLinkTesting') : t('settings.shortLinkTestBtn') }}</span>
          </Button>
        </div>
      </div>
    </Transition>
  </SettingCard>
</template>
