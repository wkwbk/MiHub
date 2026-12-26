<script lang="ts" setup>
import { computed, ref } from 'vue';
import { Loader2, Send } from '@lucide/vue';
import CopyableInput from '@/components/settings/CopyableInput.vue';
import SecretInput from '@/components/settings/SecretInput.vue';
import SettingCard from '@/components/settings/SettingCard.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { Button } from '@/components/ui/button/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { normalizeNotificationsConfig, normalizeTelegramPushConfig } from '@/core/domain/default-settings.js';
import type { TelegramPushConfig } from '@/core/types.js';
import { useI18n } from '@/i18n/index.js';
import { setupTelegramPushBot } from '@/lib/api/settings.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { extractErrorMessage } from '@/utils/error-handler.js';

interface TelegramActionResult {
  success: boolean;
  message: string;
  detail?: unknown;
}

const { t } = useI18n();

const props = defineProps<{
  settings: AppSettingsConfig;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const telegramPushConfig = computed<TelegramPushConfig>(() => {
  return normalizeTelegramPushConfig(props.settings?.telegramPushConfig);
});

function updatePushConfig(patch: Partial<TelegramPushConfig>): void {
  emit('update:settings', {
    ...props.settings,
    telegramPushConfig: {
      ...telegramPushConfig.value,
      ...patch,
    },
  });
}

const botModeTab = computed<'shared' | 'dedicated'>({
  get: () => (telegramPushConfig.value.useSharedBot ? 'shared' : 'dedicated'),
  set: (val) => {
    updatePushConfig({ useSharedBot: val !== 'dedicated' });
  },
});

const sharedTelegram = computed(() => {
  return normalizeNotificationsConfig(props.settings?.notifications).telegram;
});

const hasEffectiveSharedBotToken = computed(() => {
  return (
    Boolean(sharedTelegram.value.botToken.trim()) ||
    (Boolean(sharedTelegram.value.hasBotToken) && !sharedTelegram.value.clearBotToken)
  );
});

const hasEffectiveDedicatedBotToken = computed(() => {
  return (
    Boolean(telegramPushConfig.value.botToken.trim()) ||
    (Boolean(telegramPushConfig.value.hasBotToken) && !telegramPushConfig.value.clearBotToken)
  );
});

const canSyncBot = computed(() => {
  return telegramPushConfig.value.useSharedBot ? hasEffectiveSharedBotToken.value : hasEffectiveDedicatedBotToken.value;
});

const effectivePlaintextToken = computed(() => {
  return telegramPushConfig.value.useSharedBot
    ? sharedTelegram.value.botToken.trim()
    : telegramPushConfig.value.botToken.trim();
});

const allowedUsersStr = computed({
  get: () => (telegramPushConfig.value.allowedUserIds || []).join(', '),
  set: (value: string) => {
    const ids = value
      .split(',')
      .map((id) => id.trim())
      .filter(Boolean);
    updatePushConfig({ allowedUserIds: ids });
  },
});

const defaultTelegramChatId = computed(() => String(sharedTelegram.value.chatId || '').trim());

const canFillDefaultChat = computed(() => {
  const id = defaultTelegramChatId.value;
  if (!/^\d+$/.test(id)) return false;
  return !(telegramPushConfig.value.allowedUserIds || []).includes(id);
});

function fillDefaultChatId(): void {
  if (!canFillDefaultChat.value) return;
  const current = telegramPushConfig.value.allowedUserIds || [];
  updatePushConfig({ allowedUserIds: [...current, defaultTelegramChatId.value] });
}

const webhookUrl = computed(() => `${window.location.origin}${API_ENDPOINTS.TELEGRAM_WEBHOOK}`);

const webhookSecret = computed(() => telegramPushConfig.value.webhookSecret?.trim() || '');

const isWebhookSecretValid = computed(() => {
  return /^[A-Za-z0-9_-]{1,256}$/.test(webhookSecret.value);
});

const hasEffectiveWebhookSecret = computed(() => {
  return (
    isWebhookSecretValid.value ||
    (Boolean(telegramPushConfig.value.hasWebhookSecret) && !telegramPushConfig.value.clearWebhookSecret)
  );
});

const setWebhookUrl = computed(() => {
  const botToken = effectivePlaintextToken.value;
  if (!botToken || !isWebhookSecretValid.value) {
    return '';
  }
  return `https://api.telegram.org/bot${botToken}/setWebhook?url=${encodeURIComponent(webhookUrl.value)}&secret_token=${encodeURIComponent(webhookSecret.value)}`;
});

const copyStatus = ref<{ key: string; message: string } | null>(null);
const showSetupGuide = ref(false);
const showUsageGuide = ref(false);
const isSyncingBot = ref(false);
const syncBotResult = ref<TelegramActionResult | null>(null);

function toggleClearDedicatedToken(): void {
  const nextClear = !telegramPushConfig.value.clearBotToken;
  updatePushConfig({
    clearBotToken: nextClear,
    ...(nextClear ? { botToken: '' } : {}),
  });
}

function toggleClearWebhookSecret(): void {
  const nextClear = !telegramPushConfig.value.clearWebhookSecret;
  updatePushConfig({
    clearWebhookSecret: nextClear,
    ...(nextClear ? { webhookSecret: '' } : {}),
  });
}

async function copyText(value: string, key: string): Promise<void> {
  if (!value) return;
  const copied = await copyTextToClipboard(value);
  copyStatus.value = {
    key,
    message: copied ? t('settings.copiedShort') : t('settings.copyFailedManualSelect'),
  };
  window.setTimeout(() => {
    if (copyStatus.value?.key === key) {
      copyStatus.value = null;
    }
  }, 2500);
}

async function syncPushBot(): Promise<void> {
  if (!canSyncBot.value || isSyncingBot.value) return;

  isSyncingBot.value = true;
  syncBotResult.value = null;

  try {
    const data = await setupTelegramPushBot({
      useSharedBot: telegramPushConfig.value.useSharedBot,
      botToken: effectivePlaintextToken.value,
      webhookSecret: webhookSecret.value,
      pollingMode: Boolean(telegramPushConfig.value.pollingMode),
    });
    if (data.success) {
      const isPolling = data.mode === 'polling';
      const webhookSkipped = !isPolling && Boolean(data.webhook?.skipped);
      syncBotResult.value = {
        success: true,
        message: isPolling
          ? t('settings.telegramSyncPollingSuccess')
          : webhookSkipped
            ? t('settings.telegramSyncCommandsOnlySuccess')
            : t('settings.telegramSyncSuccess'),
        detail: data,
      };
    } else {
      syncBotResult.value = {
        success: false,
        message: data.error || t('settings.telegramSyncFailed'),
        detail: data,
      };
    }
  } catch (error: unknown) {
    syncBotResult.value = {
      success: false,
      message: extractErrorMessage(error, t('settings.telegramRequestFailed')),
    };
  } finally {
    isSyncingBot.value = false;
  }
}
</script>

<template>
  <SettingCard
    :description="t('settings.telegramBotDesc')"
    :no-margin="!telegramPushConfig.enabled"
    :title="t('settings.telegramBotTitle')"
    flush
  >
    <template #icon>
      <Send class="h-4 w-4" />
    </template>
    <template #actions>
      <Switch
        :aria-label="t('settings.telegramBotEnableLabel')"
        :model-value="telegramPushConfig.enabled"
        data-testid="telegram-bot-enable-switch"
        @update:model-value="(val) => updatePushConfig({ enabled: Boolean(val) })"
      />
    </template>

    <Transition name="setting-reveal">
      <div v-if="telegramPushConfig.enabled" class="bezel-sections">
        <div class="space-y-4">
          <!-- Bot Credential Mode -->
          <div class="space-y-3">
            <Tabs v-model="botModeTab">
              <TabsList class="grid w-full grid-cols-2" data-testid="telegram-bot-mode-tabs">
                <TabsTrigger data-testid="telegram-bot-mode-shared" value="shared">
                  {{ t('settings.telegramBotModeShared') }}
                </TabsTrigger>
                <TabsTrigger data-testid="telegram-bot-mode-dedicated" value="dedicated">
                  {{ t('settings.telegramBotModeDedicated') }}
                </TabsTrigger>
              </TabsList>
            </Tabs>

            <template v-if="telegramPushConfig.useSharedBot">
              <p
                v-if="hasEffectiveSharedBotToken"
                class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 text-xs text-fg-muted"
                data-testid="telegram-bot-shared-ready"
              >
                {{ t('settings.telegramBotSharedReadyHint') }}
              </p>
              <p v-else class="callout-warning" data-testid="telegram-bot-shared-missing">
                {{ t('settings.telegramBotSharedMissingHint') }}
              </p>
            </template>

            <SecretInput
              v-else
              :clearable="telegramPushConfig.hasBotToken"
              :clearing="Boolean(telegramPushConfig.clearBotToken)"
              :hint="t('settings.telegramPushTokenHint')"
              :label="t('settings.telegramBotDedicatedTokenLabel')"
              :model-value="telegramPushConfig.botToken"
              :placeholder="
                telegramPushConfig.clearBotToken
                  ? t('settings.agentNotifyBotTokenClearPlaceholder')
                  : telegramPushConfig.hasBotToken
                    ? t('settings.telegramBotTokenSavedPlaceholder')
                    : '123456:ABC-DEF...'
              "
              :saved="telegramPushConfig.hasBotToken"
              clear-test-id="telegram-bot-clear-token-btn"
              input-id="telegram-bot-dedicated-token"
              @toggle-clear="toggleClearDedicatedToken"
              @update:model-value="(val) => updatePushConfig({ botToken: val, clearBotToken: false })"
            />
          </div>

          <!-- Webhook Secret -->
          <SecretInput
            :aria-label="t('settings.telegramWebhookSecret')"
            :clearable="telegramPushConfig.hasWebhookSecret"
            :clearing="Boolean(telegramPushConfig.clearWebhookSecret)"
            :hint="t('settings.telegramWebhookSecretHint')"
            :label="t('settings.telegramWebhookSecret')"
            :model-value="telegramPushConfig.webhookSecret"
            :placeholder="
              telegramPushConfig.clearWebhookSecret
                ? t('settings.agentNotifyWebhookSecretClearPlaceholder')
                : telegramPushConfig.hasWebhookSecret
                  ? t('settings.telegramWebhookSecretSavedPlaceholder')
                  : 'random_secret-token'
            "
            :saved="telegramPushConfig.hasWebhookSecret"
            clear-test-id="telegram-bot-clear-secret-btn"
            input-id="telegram-bot-webhook-secret"
            @toggle-clear="toggleClearWebhookSecret"
            @update:model-value="(val) => updatePushConfig({ webhookSecret: val, clearWebhookSecret: false })"
          >
            <template #extra>
              <p v-if="webhookSecret && !isWebhookSecretValid" class="mt-1.5 text-xs text-status-danger">
                {{ t('settings.telegramWebhookSecretInvalid') }}
              </p>
            </template>
          </SecretInput>

          <!-- Allowed Users (Allowlist) -->
          <div>
            <div class="flex items-center justify-between gap-2 mb-1.5">
              <div class="flex items-center gap-1 min-w-0">
                <label class="block text-xs font-medium text-fg-muted">{{ t('settings.telegramAllowedUsers') }}</label>
                <SettingHelpTip>
                  <span>{{ t('settings.telegramAllowedUsersHint') }} </span>
                  <a
                    class="font-mono text-fg underline hover:opacity-80"
                    href="https://t.me/userinfobot"
                    rel="noopener noreferrer"
                    target="_blank"
                    >{{ t('settings.telegramGetUserId') }}</a
                  >
                </SettingHelpTip>
              </div>
              <button
                v-if="canFillDefaultChat"
                class="shrink-0 text-[11px] font-medium text-fg-muted hover:text-fg underline"
                data-testid="telegram-bot-fill-default-chat"
                type="button"
                @click="fillDefaultChatId"
              >
                {{ t('settings.telegramFillDefaultChatId') }}
              </button>
            </div>
            <Textarea
              v-model="allowedUsersStr"
              class="px-3 py-2 text-sm font-mono"
              placeholder="123456789, 987654321"
              rows="2"
            />
          </div>
        </div>

        <!-- Public Access Warning Switch -->
        <div class="flex items-center justify-between gap-6 bg-status-warning-bg/60">
          <div class="flex items-center gap-1.5 min-w-0">
            <label class="block text-sm font-medium text-status-warning">{{
              t('settings.telegramPublicAccess')
            }}</label>
            <SettingHelpTip :content="t('settings.telegramPublicAccessHint')" tone="warning" />
          </div>
          <Switch
            :model-value="telegramPushConfig.allowAllUsers"
            class="shrink-0"
            @update:model-value="(val) => updatePushConfig({ allowAllUsers: Boolean(val) })"
          />
        </div>

        <!-- Optional Long Polling Mode -->
        <div class="flex items-center justify-between gap-6">
          <div class="flex items-center gap-1.5 min-w-0">
            <label class="block text-sm font-medium text-fg">{{ t('settings.telegramPollingMode') }}</label>
            <SettingHelpTip :content="t('settings.telegramPollingModeHint')" />
          </div>
          <Switch
            :model-value="Boolean(telegramPushConfig.pollingMode)"
            class="shrink-0"
            data-testid="telegram-polling-mode-switch"
            @update:model-value="(val) => updatePushConfig({ pollingMode: Boolean(val) })"
          />
        </div>

        <div class="space-y-4">
          <!-- Webhook URL -->
          <CopyableInput
            :button-text="copyStatus?.key === 'webhook' ? copyStatus.message : t('actions.copy')"
            :hint="t('settings.telegramWebhookUrlHint')"
            :label="t('settings.telegramWebhookUrlLabel')"
            :value="webhookUrl"
            @copy="copyText(webhookUrl, 'webhook')"
          />

          <!-- Manual setWebhook link or helpful guidance -->
          <CopyableInput
            v-if="setWebhookUrl"
            :aria-label="t('settings.telegramSetWebhookLink')"
            :button-text="copyStatus?.key === 'setWebhook' ? copyStatus.message : t('actions.copy')"
            :hint="t('settings.telegramSetWebhookHint')"
            :label="t('settings.telegramSetWebhookLink')"
            :value="setWebhookUrl"
            @copy="copyText(setWebhookUrl, 'setWebhook')"
          />
          <p
            v-else-if="canSyncBot && hasEffectiveWebhookSecret"
            class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 text-xs text-fg-muted"
          >
            {{ t('settings.telegramSetWebhookSavedHint') }}
          </p>
          <p v-else class="callout-warning">
            {{ t('settings.telegramSetWebhookEmpty') }}
          </p>
        </div>

        <!-- Actions & Guides -->
        <div class="space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2.5">
            <div class="flex flex-wrap items-center gap-2">
              <button
                :class="
                  showSetupGuide
                    ? 'bg-accent border-accent text-accent-fg'
                    : 'bg-transparent border-line text-fg-muted hover:bg-hover hover:text-fg'
                "
                class="h-8 flex items-center justify-center gap-2 px-3 text-xs font-medium rounded-md border transition-colors"
                type="button"
                @click="showSetupGuide = !showSetupGuide"
              >
                <span>{{ t('settings.telegramSetupSteps') }}</span>
              </button>

              <button
                :class="
                  showUsageGuide
                    ? 'bg-accent border-accent text-accent-fg'
                    : 'bg-transparent border-line text-fg-muted hover:bg-hover hover:text-fg'
                "
                class="h-8 flex items-center justify-center gap-2 px-3 text-xs font-medium rounded-md border transition-colors"
                type="button"
                @click="showUsageGuide = !showUsageGuide"
              >
                <span>{{ t('settings.telegramUsageGuide') }}</span>
              </button>
            </div>

            <Button
              :disabled="isSyncingBot || !canSyncBot"
              class="ml-auto shrink-0"
              data-testid="telegram-bot-sync-btn"
              size="sm"
              type="button"
              variant="default"
              @click="syncPushBot"
            >
              <Loader2 v-if="isSyncingBot" class="animate-spin h-4 w-4 text-fg-subtle" />
              <span>{{ isSyncingBot ? t('settings.telegramSyncing') : t('settings.telegramSyncBot') }}</span>
            </Button>
          </div>

          <div
            v-if="syncBotResult"
            :class="syncBotResult.success ? 'text-status-success' : 'text-status-danger'"
            class="text-xs flex items-center gap-2 flex-wrap"
          >
            <span
              :class="syncBotResult.success ? 'bg-emerald-500' : 'bg-red-500'"
              class="h-1.5 w-1.5 rounded-full shrink-0"
            ></span>
            <span>{{ syncBotResult.message }}</span>
            <details
              v-if="syncBotResult.detail && !syncBotResult.success"
              class="w-full mt-1 text-xs font-mono bg-inset border border-line p-2 rounded-md max-h-32 overflow-auto"
            >
              <summary class="cursor-pointer text-fg-subtle">
                {{ t('settings.telegramDetails') }}
              </summary>
              <pre>{{ JSON.stringify(syncBotResult.detail, null, 2) }}</pre>
            </details>
          </div>

          <div v-if="showSetupGuide" class="pl-4 border-l-2 border-line py-1">
            <ol class="list-decimal list-inside space-y-1.5 text-xs text-fg-muted leading-relaxed">
              <li>{{ t('settings.telegramSetupStep1') }}</li>
              <li>{{ t('settings.telegramSetupStep2') }}</li>
              <li>{{ t('settings.telegramSetupStep3') }}</li>
              <li>{{ t('settings.telegramSetupStep4') }}</li>
            </ol>
          </div>

          <div v-if="showUsageGuide" class="pl-4 border-l-2 border-line py-1">
            <div class="space-y-1.5 text-xs text-fg-muted leading-relaxed">
              <p>{{ t('settings.telegramUsageCommands') }}</p>
              <p>{{ t('settings.telegramUsageImport') }}</p>
              <p>{{ t('settings.telegramUsageExtra') }}</p>
            </div>
          </div>
        </div>
      </div>
    </Transition>
  </SettingCard>
</template>
