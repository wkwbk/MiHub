<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { Clock } from '@lucide/vue';
import CopyableInput from '@/components/settings/CopyableInput.vue';
import SecretInput from '@/components/settings/SecretInput.vue';
import SettingCard from '@/components/settings/SettingCard.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { Button } from '@/components/ui/button/index.js';
import { useI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

interface CronTaskItem {
  key: string;
  title: string;
  desc: string;
  url: string;
  command: string;
}

const PLACEHOLDER_SECRET = '<YOUR_CRON_SECRET>';

const { t } = useI18n();
const { showToast } = useToastStore();

const props = defineProps<{
  settings: AppSettingsConfig;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const hasSavedCronSecret = computed(() => Boolean(props.settings.hasCronSecret));
const hasEnvCronSecret = computed(() => Boolean(props.settings.hasEnvCronSecret));
const isClearingCronSecret = computed(() => Boolean(props.settings.clearCronSecret));
const isConfiguredViaServer = computed(
  () => (hasSavedCronSecret.value && !isClearingCronSecret.value) || hasEnvCronSecret.value,
);

const lastEditedSecret = ref('');
const savedSessionSecret = ref('');

watch(
  () => props.settings.cronSecret,
  (next, prev) => {
    const nextTrimmed = (next || '').trim();
    const prevTrimmed = (prev || '').trim();
    if (
      !nextTrimmed &&
      prevTrimmed &&
      hasSavedCronSecret.value &&
      !isClearingCronSecret.value &&
      lastEditedSecret.value === prevTrimmed
    ) {
      savedSessionSecret.value = prevTrimmed;
      lastEditedSecret.value = '';
    }
  },
);

watch([hasSavedCronSecret, isClearingCronSecret], ([hasSaved, isClearing]) => {
  if (!hasSaved || isClearing) {
    savedSessionSecret.value = '';
  }
});

function updateCronSecret(value: string): void {
  lastEditedSecret.value = value.trim();
  emit('update:settings', {
    ...props.settings,
    cronSecret: value,
    clearCronSecret: false,
  });
}

function toggleClearCronSecret(): void {
  const nextClear = !isClearingCronSecret.value;
  if (nextClear) {
    lastEditedSecret.value = '';
    savedSessionSecret.value = '';
  }
  emit('update:settings', {
    ...props.settings,
    cronSecret: nextClear ? '' : props.settings.cronSecret || '',
    clearCronSecret: nextClear,
  });
}

const cronSecretPlaceholder = computed(() => {
  if (isClearingCronSecret.value) {
    return t('settings.cronSecretClearPlaceholder');
  }
  if (hasSavedCronSecret.value) {
    return t('settings.cronSecretSavedPlaceholder');
  }
  if (hasEnvCronSecret.value) {
    return t('settings.cronSecretEnvFallbackPlaceholder');
  }
  return t('settings.cronSecretPlaceholder');
});

const statusBadgeText = computed(() => {
  if (hasSavedCronSecret.value && !isClearingCronSecret.value) {
    return t('settings.cronSecretSaved');
  }
  if (hasEnvCronSecret.value) {
    return t('settings.cronSecretEnvConfigured');
  }
  return '';
});

const showCronGuide = ref(false);

const livePlainSecret = computed(() => {
  const inputVal = (props.settings.cronSecret || '').trim();
  if (inputVal) return inputVal;
  if (isConfiguredViaServer.value && savedSessionSecret.value) {
    return savedSessionSecret.value;
  }
  return '';
});

const isUsingPlaceholder = computed(() => !livePlainSecret.value && isConfiguredViaServer.value);

const cronTasks = computed<CronTaskItem[]>(() => {
  const secret = livePlainSecret.value;
  if (!secret && !isConfiguredViaServer.value) return [];

  const urlSecret = secret ? encodeURIComponent(secret) : PLACEHOLDER_SECRET;
  const headerSecret = secret ? secret.replace(/"/g, '\\"') : PLACEHOLDER_SECRET;
  const origin = window.location.origin;

  return [
    {
      key: 'subscriptions',
      title: t('settings.cronTaskSubscriptionsTitle'),
      desc: t('settings.cronTaskSubscriptionsDesc'),
      url: `${origin}/cron/subscriptions?secret=${urlSecret}`,
      command: `curl -H "Authorization: Bearer ${headerSecret}" ${origin}/cron/subscriptions`,
    },
    {
      key: 'backup',
      title: t('settings.cronTaskBackupTitle'),
      desc: t('settings.cronTaskBackupDesc'),
      url: `${origin}/cron/backup?secret=${urlSecret}`,
      command: `curl -H "Authorization: Bearer ${headerSecret}" ${origin}/cron/backup`,
    },
    {
      key: 'maintenance',
      title: t('settings.cronTaskMaintenanceTitle'),
      desc: t('settings.cronTaskMaintenanceDesc'),
      url: `${origin}/cron/maintenance?secret=${urlSecret}`,
      command: `curl -H "Authorization: Bearer ${headerSecret}" ${origin}/cron/maintenance`,
    },
    {
      key: 'rotateToken',
      title: t('settings.cronTaskRotateTokenTitle'),
      desc: t('settings.cronTaskRotateTokenDesc'),
      url: `${origin}/cron/rotate-token?secret=${urlSecret}&force=1`,
      command: `curl -H "Authorization: Bearer ${headerSecret}" "${origin}/cron/rotate-token?force=1"`,
    },
  ];
});

async function copyText(value: string): Promise<void> {
  if (!value) return;
  const ok = await copyTextToClipboard(value);
  showToast(ok ? t('notices.copied') : t('notices.copyFailed'), ok ? 'success' : 'error');
}
</script>

<template>
  <SettingCard :description="t('settings.cronDesc')" :title="t('settings.cronTitle')">
    <template #icon>
      <Clock class="h-4 w-4" />
    </template>
    <template #actions>
      <Button class="shrink-0" size="sm" type="button" variant="secondary" @click="showCronGuide = !showCronGuide">
        {{ showCronGuide ? t('settings.cronHideGuide') : t('settings.cronShowGuide') }}
      </Button>
    </template>

    <div class="space-y-4">
      <!-- Cron Secret 输入框 -->
      <SecretInput
        :hint="t('settings.cronSecretHint')"
        :model-value="settings.cronSecret || ''"
        :placeholder="cronSecretPlaceholder"
        input-id="cron-secret-input"
        label="Cron Secret"
        @update:model-value="updateCronSecret"
      >
        <template v-if="statusBadgeText || hasSavedCronSecret" #labelAction>
          <div class="flex items-center gap-2 shrink-0">
            <span
              v-if="statusBadgeText"
              class="text-[11px] font-mono text-status-success"
              data-testid="cron-secret-status"
            >
              {{ statusBadgeText }}
            </span>
            <button
              v-if="hasSavedCronSecret"
              class="shrink-0 text-[11px] text-status-danger hover:underline"
              data-testid="cron-secret-clear-btn"
              type="button"
              @click="toggleClearCronSecret"
            >
              {{ isClearingCronSecret ? t('settings.cronSecretUndoClear') : t('settings.cronSecretClearAction') }}
            </button>
          </div>
        </template>
      </SecretInput>

      <!-- 按业务拆分的 Cron 任务链接（自动生成） -->
      <div v-if="cronTasks.length > 0" class="space-y-3">
        <p v-if="isUsingPlaceholder" class="text-xs text-fg-muted leading-relaxed" data-testid="cron-redacted-hint">
          {{ t('settings.cronSecretRedactedHint') }}
        </p>
        <div v-for="task in cronTasks" :key="task.key" class="rounded-md border border-line bg-inset/40 p-3.5 space-y-2.5">
          <div class="flex items-center gap-1.5">
            <h4 class="text-xs font-semibold text-fg">{{ task.title }}</h4>
            <SettingHelpTip :content="task.desc" />
          </div>

          <CopyableInput :aria-label="`${task.title} URL`" :value="task.url" @copy="copyText(task.url)" />

          <CopyableInput
            :aria-label="`${task.title} ${t('settings.cronCommandLabel')}`"
            :value="task.command"
            muted
            @copy="copyText(task.command)"
          />
        </div>
      </div>
      <p v-else class="callout-warning">
        {{ t('settings.cronEmptyHint') }}
      </p>

      <div
        v-if="showCronGuide"
        class="text-xs text-fg-muted space-y-1.5 pl-4 border-l-2 border-line py-1 leading-relaxed"
      >
        <p>{{ t('settings.cronGuideExternal') }}</p>
        <p>{{ t('settings.cronGuideBearer') }}</p>
        <p class="text-fg-subtle">{{ t('settings.cronGuideFrequency') }}</p>
      </div>
    </div>
  </SettingCard>
</template>
