<script lang="ts" setup>
import { computed, ref } from 'vue';
import { Bell, Loader2, Send } from '@lucide/vue';
import SecretInput from '@/components/settings/SecretInput.vue';
import SettingCard from '@/components/settings/SettingCard.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { normalizeNotificationsConfig } from '@/core/domain/default-settings.js';
import type {
  AgentAlertEventsConfig,
  AgentAlertsNotifyConfig,
  NotificationsConfig,
  NotificationTelegramConfig,
  NotificationWebhookConfig,
  PanelNotifyEventsConfig,
} from '@/core/types.js';
import { useI18n } from '@/i18n/index.js';
import { testNotificationChannel } from '@/lib/api/settings.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import { extractErrorMessage } from '@/utils/error-handler.js';

interface TestResultState {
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

const activeEventTab = ref<'panel' | 'agent'>('panel');

const tgTesting = ref(false);
const tgTestResult = ref<TestResultState | null>(null);
const whTesting = ref(false);
const whTestResult = ref<TestResultState | null>(null);
const agentChatTesting = ref(false);
const agentChatTestResult = ref<TestResultState | null>(null);

const notifications = computed<NotificationsConfig>(() => {
  return normalizeNotificationsConfig(props.settings?.notifications);
});

function patchNotifications(patch: Partial<NotificationsConfig>): void {
  const nextNotifications: NotificationsConfig = {
    ...notifications.value,
    ...patch,
  };
  emit('update:settings', {
    ...props.settings,
    notifications: nextNotifications,
  });
}

function updateTelegram(patch: Partial<NotificationTelegramConfig>): void {
  patchNotifications({
    telegram: {
      ...notifications.value.telegram,
      ...patch,
    },
  });
}

function updateWebhook(patch: Partial<NotificationWebhookConfig>): void {
  patchNotifications({
    webhook: {
      ...notifications.value.webhook,
      ...patch,
    },
  });
}

function updatePanelEvents(patch: Partial<PanelNotifyEventsConfig>): void {
  patchNotifications({
    panelEvents: {
      ...notifications.value.panelEvents,
      ...patch,
    },
  });
}

const notifyThresholdDays = computed<number>(() => {
  const n = Number(props.settings?.notifyThresholdDays);
  return Number.isFinite(n) && n >= 1 ? Math.min(365, Math.floor(n)) : 3;
});

const notifyThresholdPercent = computed<number>(() => {
  const n = Number(props.settings?.notifyThresholdPercent);
  return Number.isFinite(n) && n >= 1 ? Math.min(100, Math.floor(n)) : 90;
});

function updateNotifyThreshold(
  key: 'notifyThresholdDays' | 'notifyThresholdPercent',
  raw: string | number,
  min: number,
  max: number,
  fallback: number,
): void {
  const parsed = Number(raw);
  const clamped = Number.isFinite(parsed) && parsed >= min ? Math.min(max, Math.floor(parsed)) : fallback;
  emit('update:settings', {
    ...props.settings,
    [key]: clamped,
  });
}

function updateAgentAlerts(patch: Partial<AgentAlertsNotifyConfig>): void {
  patchNotifications({
    agentAlerts: {
      ...notifications.value.agentAlerts,
      ...patch,
    },
  });
}

function updateAgentEventFlag(key: keyof AgentAlertEventsConfig, value: boolean): void {
  updateAgentAlerts({
    events: {
      ...notifications.value.agentAlerts.events,
      [key]: value,
    },
  });
}

function toggleClearTelegramToken(): void {
  const nextClear = !notifications.value.telegram.clearBotToken;
  updateTelegram({
    clearBotToken: nextClear,
    ...(nextClear ? { botToken: '' } : {}),
  });
}

function toggleClearWebhookSecret(): void {
  const nextClear = !notifications.value.webhook.clearSecret;
  updateWebhook({
    clearSecret: nextClear,
    ...(nextClear ? { secret: '' } : {}),
  });
}

const hasEffectiveTelegramToken = computed(() => {
  const tg = notifications.value.telegram;
  return Boolean(tg.botToken.trim()) || (Boolean(tg.hasBotToken) && !tg.clearBotToken);
});

const canTestTelegram = computed(() => {
  return !tgTesting.value && hasEffectiveTelegramToken.value && Boolean(notifications.value.telegram.chatId.trim());
});

const canTestWebhook = computed(() => {
  return !whTesting.value && Boolean(notifications.value.webhook.url.trim());
});

const canTestAgentChat = computed(() => {
  return (
    !agentChatTesting.value &&
    hasEffectiveTelegramToken.value &&
    Boolean(notifications.value.agentAlerts.telegramChatIdOverride.trim())
  );
});

type PanelEventKey = Exclude<keyof PanelNotifyEventsConfig, 'enabled'>;

const panelEventItems = computed<Array<{ key: PanelEventKey; titleKey: string; descKey: string }>>(() => [
  {
    key: 'subscriptionAccess',
    titleKey: 'settings.notifyPanelEventSubAccess',
    descKey: 'settings.notifyPanelEventSubAccessDesc',
  },
  {
    key: 'subscriptionSync',
    titleKey: 'settings.notifyPanelEventSubSync',
    descKey: 'settings.notifyPanelEventSubSyncDesc',
  },
  {
    key: 'tokenRotate',
    titleKey: 'settings.notifyPanelEventTokenRotate',
    descKey: 'settings.notifyPanelEventTokenRotateDesc',
  },
  {
    key: 'guestbook',
    titleKey: 'settings.notifyPanelEventGuestbook',
    descKey: 'settings.notifyPanelEventGuestbookDesc',
  },
  {
    key: 'settingsUpdate',
    titleKey: 'settings.notifyPanelEventSettingsUpdate',
    descKey: 'settings.notifyPanelEventSettingsUpdateDesc',
  },
]);

type AgentEventKey = keyof AgentAlertEventsConfig;

const agentEventItems = computed<Array<{ key: AgentEventKey; titleKey: string; descKey: string }>>(() => [
  {
    key: 'workerOffline',
    titleKey: 'settings.agentNotifyEventWorkerOffline',
    descKey: 'settings.agentNotifyEventWorkerOfflineDesc',
  },
  {
    key: 'coreError',
    titleKey: 'settings.agentNotifyEventCoreError',
    descKey: 'settings.agentNotifyEventCoreErrorDesc',
  },
  {
    key: 'certExpiring',
    titleKey: 'settings.agentNotifyEventCertExpiring',
    descKey: 'settings.agentNotifyEventCertExpiringDesc',
  },
  {
    key: 'quotaWarning',
    titleKey: 'settings.agentNotifyEventQuotaWarning',
    descKey: 'settings.agentNotifyEventQuotaWarningDesc',
  },
  {
    key: 'maxIpAlert',
    titleKey: 'settings.agentNotifyEventMaxIpAlert',
    descKey: 'settings.agentNotifyEventMaxIpAlertDesc',
  },
]);

async function runChannelTest(
  busyRef: typeof tgTesting,
  resultRef: typeof tgTestResult,
  payload: Parameters<typeof testNotificationChannel>[0],
  successFallbackKey: string,
  failureFallbackKey: string,
): Promise<void> {
  if (busyRef.value) return;
  busyRef.value = true;
  resultRef.value = null;

  try {
    const res = await testNotificationChannel(payload);
    if (res.success) {
      resultRef.value = {
        success: true,
        message: res.message || t(successFallbackKey),
      };
    } else {
      resultRef.value = {
        success: false,
        message: res.error || t(failureFallbackKey),
        detail: res.detail,
      };
    }
  } catch (error: unknown) {
    resultRef.value = {
      success: false,
      message: extractErrorMessage(error, t('settings.telegramRequestFailed')),
    };
  } finally {
    busyRef.value = false;
  }
}

function testTelegram(): Promise<void> {
  const tg = notifications.value.telegram;
  return runChannelTest(
    tgTesting,
    tgTestResult,
    {
      channel: 'telegram',
      botToken: tg.botToken.trim() || undefined,
      chatId: tg.chatId.trim(),
    },
    'settings.telegramTestSuccess',
    'settings.telegramTestFailed',
  );
}

function testWebhook(): Promise<void> {
  const wh = notifications.value.webhook;
  return runChannelTest(
    whTesting,
    whTestResult,
    {
      channel: 'webhook',
      webhookUrl: wh.url.trim(),
      webhookSecret: wh.secret.trim() || undefined,
      skipSavedSecret: Boolean(wh.clearSecret),
    },
    'settings.notifyWebhookTestSuccess',
    'settings.notifyWebhookTestFailed',
  );
}

function testAgentOverrideChat(): Promise<void> {
  const tg = notifications.value.telegram;
  const overrideChatId = notifications.value.agentAlerts.telegramChatIdOverride.trim();
  return runChannelTest(
    agentChatTesting,
    agentChatTestResult,
    {
      channel: 'telegram',
      botToken: tg.botToken.trim() || undefined,
      chatId: overrideChatId,
    },
    'settings.telegramTestSuccess',
    'settings.telegramTestFailed',
  );
}
</script>

<template>
  <SettingCard :description="t('settings.notifyChannelsDesc')" :title="t('settings.notifyChannelsTitle')" flush>
    <template #icon>
      <Bell class="h-4 w-4" />
    </template>

    <div class="bezel-sections">
      <!-- Outbound Channels Grid -->
      <div class="bezel-section-raw grid grid-cols-1 md:grid-cols-2 divide-y md:divide-y-0 md:divide-x divide-line-subtle">
        <!-- Telegram Channel -->
        <div class="space-y-3 p-3.5 sm:p-4">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-fg truncate">{{ t('settings.agentNotifyTelegramSection') }}</span>
            <Switch
              :aria-label="t('settings.notifyTelegramEnableLabel')"
              :model-value="notifications.telegram.enabled"
              class="shrink-0"
              data-testid="notify-channel-telegram-switch"
              @update:model-value="(val) => updateTelegram({ enabled: Boolean(val) })"
            />
          </div>

          <SecretInput
            :clearable="notifications.telegram.hasBotToken"
            :clearing="Boolean(notifications.telegram.clearBotToken)"
            :hint="t('settings.telegramBotTokenHint')"
            :label="t('settings.telegramBotTokenLabel')"
            :model-value="notifications.telegram.botToken"
            :placeholder="
              notifications.telegram.clearBotToken
                ? t('settings.agentNotifyBotTokenClearPlaceholder')
                : notifications.telegram.hasBotToken
                  ? t('settings.telegramBotTokenSavedPlaceholder')
                  : '123456:ABC-DEF...'
            "
            :saved="notifications.telegram.hasBotToken"
            clear-test-id="notify-tg-clear-token-btn"
            input-id="notify-tg-token"
            @toggle-clear="toggleClearTelegramToken"
            @update:model-value="(val) => updateTelegram({ botToken: val, clearBotToken: false })"
          />

          <div>
            <div class="flex min-h-5 items-center gap-1 mb-1.5">
              <Label for="notify-tg-chat">{{ t('settings.notifyDefaultChatIdLabel') }}</Label>
              <SettingHelpTip :content="t('settings.telegramChatIdHint')" />
            </div>
            <Input
              id="notify-tg-chat"
              :model-value="notifications.telegram.chatId"
              class="font-mono"
              placeholder="123456789"
              type="text"
              @update:model-value="(val) => updateTelegram({ chatId: String(val ?? '') })"
            />
          </div>

          <div class="flex flex-wrap items-center justify-between gap-2.5 pt-1">
            <div
              v-if="tgTestResult"
              :class="tgTestResult.success ? 'text-status-success' : 'text-status-danger'"
              class="text-xs flex items-center gap-2 flex-wrap"
            >
              <span
                :class="tgTestResult.success ? 'bg-emerald-500' : 'bg-red-500'"
                class="h-1.5 w-1.5 rounded-full shrink-0"
              ></span>
              <span>{{ tgTestResult.message }}</span>
              <details
                v-if="tgTestResult.detail && !tgTestResult.success"
                class="w-full mt-1 text-xs font-mono bg-inset border border-line p-2 rounded-md max-h-32 overflow-auto"
              >
                <summary class="cursor-pointer text-fg-subtle">{{ t('settings.telegramDetails') }}</summary>
                <pre>{{ JSON.stringify(tgTestResult.detail, null, 2) }}</pre>
              </details>
            </div>

            <Button
              :disabled="!canTestTelegram"
              class="ml-auto shrink-0"
              data-testid="notify-test-telegram-btn"
              size="sm"
              type="button"
              variant="secondary"
              @click="testTelegram"
            >
              <Loader2 v-if="tgTesting" class="h-3.5 w-3.5 animate-spin" />
              <Send v-else class="h-3.5 w-3.5" />
              <span>{{ tgTesting ? t('settings.telegramTesting') : t('settings.telegramSendTest') }}</span>
            </Button>
          </div>
        </div>

        <!-- Custom Webhook Channel -->
        <div class="space-y-3 p-3.5 sm:p-4">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-fg truncate">{{ t('settings.agentNotifyWebhookSection') }}</span>
            <Switch
              :aria-label="t('settings.notifyWebhookEnableLabel')"
              :model-value="notifications.webhook.enabled"
              class="shrink-0"
              data-testid="notify-channel-webhook-switch"
              @update:model-value="(val) => updateWebhook({ enabled: Boolean(val) })"
            />
          </div>

          <div>
            <div class="flex min-h-5 items-center mb-1.5">
              <Label for="notify-webhook-url">{{ t('settings.agentNotifyWebhookUrlLabel') }}</Label>
            </div>
            <Input
              id="notify-webhook-url"
              :model-value="notifications.webhook.url"
              :placeholder="t('settings.agentNotifyWebhookUrlPlaceholder')"
              class="font-mono"
              type="text"
              @update:model-value="(val) => updateWebhook({ url: String(val ?? '') })"
            />
          </div>

          <SecretInput
            :clearable="notifications.webhook.hasSecret"
            :clearing="Boolean(notifications.webhook.clearSecret)"
            :hint="t('settings.agentNotifyWebhookSecretHint')"
            :label="t('settings.agentNotifyWebhookSecretLabel')"
            :model-value="notifications.webhook.secret"
            :placeholder="
              notifications.webhook.clearSecret
                ? t('settings.agentNotifyWebhookSecretClearPlaceholder')
                : notifications.webhook.hasSecret
                  ? t('settings.agentNotifyWebhookSecretSavedPlaceholder')
                  : t('settings.agentNotifyWebhookSecretPlaceholder')
            "
            :saved="notifications.webhook.hasSecret"
            clear-test-id="notify-webhook-clear-secret-btn"
            input-id="notify-webhook-secret"
            @toggle-clear="toggleClearWebhookSecret"
            @update:model-value="(val) => updateWebhook({ secret: val, clearSecret: false })"
          />

          <div class="flex flex-wrap items-center justify-between gap-2.5 pt-1">
            <div
              v-if="whTestResult"
              :class="whTestResult.success ? 'text-status-success' : 'text-status-danger'"
              class="text-xs flex items-center gap-2 flex-wrap"
            >
              <span
                :class="whTestResult.success ? 'bg-emerald-500' : 'bg-red-500'"
                class="h-1.5 w-1.5 rounded-full shrink-0"
              ></span>
              <span>{{ whTestResult.message }}</span>
            </div>

            <Button
              :disabled="!canTestWebhook"
              class="ml-auto shrink-0"
              data-testid="notify-test-webhook-btn"
              size="sm"
              type="button"
              variant="secondary"
              @click="testWebhook"
            >
              <Loader2 v-if="whTesting" class="h-3.5 w-3.5 animate-spin" />
              <Send v-else class="h-3.5 w-3.5" />
              <span>{{ whTesting ? t('settings.telegramTesting') : t('settings.notifyTestWebhook') }}</span>
            </Button>
          </div>
        </div>
      </div>

      <!-- Event Subscriptions Section -->
      <div class="bezel-section-raw bezel-sections">
        <div class="flex flex-col gap-4">
          <div class="flex items-center justify-between gap-2">
            <h4 class="text-xs font-semibold text-fg">
              {{ t('settings.notifyEventsSectionTitle') }}
            </h4>
          </div>

          <Tabs
            :model-value="activeEventTab"
            @update:model-value="(val) => (activeEventTab = val === 'agent' ? 'agent' : 'panel')"
          >
            <TabsList class="grid w-full grid-cols-2" data-testid="notify-events-tabs">
              <TabsTrigger data-testid="notify-events-tab-panel" value="panel">
                <span
                  :class="notifications.panelEvents.enabled ? 'bg-emerald-500' : 'bg-line-strong'"
                  class="h-1.5 w-1.5 rounded-full shrink-0"
                />
                <span>{{ t('settings.notifyPanelTabLabel') }}</span>
              </TabsTrigger>
              <TabsTrigger data-testid="notify-events-tab-agent" value="agent">
                <span
                  :class="notifications.agentAlerts.enabled ? 'bg-emerald-500' : 'bg-line-strong'"
                  class="h-1.5 w-1.5 rounded-full shrink-0"
                />
                <span>{{ t('settings.notifyAgentTabLabel') }}</span>
              </TabsTrigger>
            </TabsList>
          </Tabs>

          <!-- Panel Events Tab -->
          <div v-show="activeEventTab === 'panel'" class="space-y-3">
            <div class="setting-switch-card">
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="text-xs font-medium text-fg">{{ t('settings.notifyPanelEnableLabel') }}</span>
                <SettingHelpTip :content="t('settings.notifyPanelEnableHint')" />
              </div>
              <Switch
                :aria-label="t('settings.notifyPanelEnableLabel')"
                :model-value="notifications.panelEvents.enabled"
                class="shrink-0"
                data-testid="notify-panel-enable-switch"
                @update:model-value="(val) => updatePanelEvents({ enabled: Boolean(val) })"
              />
            </div>

            <div
              :class="!notifications.panelEvents.enabled ? 'opacity-60' : ''"
              class="grid grid-cols-1 gap-2.5 sm:grid-cols-2 transition-opacity"
            >
              <div v-for="item in panelEventItems" :key="item.key" class="setting-switch-card">
                <div class="flex items-center gap-1.5 min-w-0">
                  <span class="truncate text-xs font-medium text-fg">{{ t(item.titleKey) }}</span>
                  <SettingHelpTip :content="t(item.descKey)" />
                </div>
                <Switch
                  :aria-label="t(item.titleKey)"
                  :disabled="!notifications.panelEvents.enabled"
                  :model-value="notifications.panelEvents[item.key]"
                  class="shrink-0"
                  @update:model-value="(val) => updatePanelEvents({ [item.key]: Boolean(val) })"
                />
              </div>
            </div>
          </div>

          <!-- Agent Alert Events Tab -->
          <div v-show="activeEventTab === 'agent'" class="space-y-3">
            <div class="setting-switch-card">
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="text-xs font-medium text-fg">{{ t('settings.agentNotifyEnableLabel') }}</span>
                <SettingHelpTip :content="t('settings.agentNotifyDesc')" />
              </div>
              <Switch
                :aria-label="t('settings.agentNotifyEnableLabel')"
                :model-value="notifications.agentAlerts.enabled"
                class="shrink-0"
                data-testid="notify-agent-enable-switch"
                @update:model-value="(val) => updateAgentAlerts({ enabled: Boolean(val) })"
              />
            </div>

            <div
              :class="!notifications.agentAlerts.enabled ? 'opacity-60' : ''"
              class="grid grid-cols-1 gap-2.5 sm:grid-cols-2 transition-opacity"
            >
              <div v-for="item in agentEventItems" :key="item.key" class="setting-switch-card">
                <div class="flex items-center gap-1.5 min-w-0">
                  <span class="truncate text-xs font-medium text-fg">{{ t(item.titleKey) }}</span>
                  <SettingHelpTip :content="t(item.descKey)" />
                </div>
                <Switch
                  :aria-label="t(item.titleKey)"
                  :disabled="!notifications.agentAlerts.enabled"
                  :model-value="notifications.agentAlerts.events[item.key]"
                  class="shrink-0"
                  @update:model-value="(val) => updateAgentEventFlag(item.key, Boolean(val))"
                />
              </div>
            </div>
          </div>
        </div>

        <!-- Subscription Alert Thresholds -->
        <div
          v-show="activeEventTab === 'panel'"
          :class="
            !notifications.panelEvents.enabled || !notifications.panelEvents.subscriptionSync ? 'opacity-60' : ''
          "
          class="grid grid-cols-1 gap-3 sm:grid-cols-2 transition-opacity"
        >
          <div class="space-y-1.5">
            <div class="flex items-center gap-1">
              <Label for="notify-threshold-days">{{ t('settings.notifyThresholdDaysLabel') }}</Label>
              <SettingHelpTip :content="t('settings.notifyThresholdDaysHint')" />
            </div>
            <div class="flex items-center gap-2">
              <Input
                id="notify-threshold-days"
                :disabled="!notifications.panelEvents.enabled || !notifications.panelEvents.subscriptionSync"
                :model-value="notifyThresholdDays"
                class="font-mono"
                data-testid="notify-threshold-days-input"
                max="365"
                min="1"
                type="number"
                @update:model-value="(val) => updateNotifyThreshold('notifyThresholdDays', val, 1, 365, 3)"
              />
              <span class="shrink-0 text-xs text-fg-subtle">{{ t('settings.notifyThresholdDaysUnit') }}</span>
            </div>
          </div>

          <div class="space-y-1.5">
            <div class="flex items-center gap-1">
              <Label for="notify-threshold-percent">{{ t('settings.notifyThresholdPercentLabel') }}</Label>
              <SettingHelpTip :content="t('settings.notifyThresholdPercentHint')" />
            </div>
            <div class="flex items-center gap-2">
              <Input
                id="notify-threshold-percent"
                :disabled="!notifications.panelEvents.enabled || !notifications.panelEvents.subscriptionSync"
                :model-value="notifyThresholdPercent"
                class="font-mono"
                data-testid="notify-threshold-percent-input"
                max="100"
                min="1"
                type="number"
                @update:model-value="(val) => updateNotifyThreshold('notifyThresholdPercent', val, 1, 100, 90)"
              />
              <span class="shrink-0 text-xs text-fg-subtle">%</span>
            </div>
          </div>
        </div>

        <!-- Optional Agent Alert Telegram Chat ID Override -->
        <div v-show="activeEventTab === 'agent'" class="space-y-2.5">
          <div class="flex items-center gap-1">
            <Label for="agent-alert-chat-override">{{ t('settings.notifyAgentChatOverrideLabel') }}</Label>
            <SettingHelpTip :content="t('settings.notifyAgentChatOverrideHint')" />
          </div>
          <div class="flex flex-col sm:flex-row gap-2">
            <Input
              id="agent-alert-chat-override"
              :model-value="notifications.agentAlerts.telegramChatIdOverride"
              :placeholder="t('settings.agentNotifyChatIdPlaceholder')"
              class="font-mono sm:flex-1"
              type="text"
              @update:model-value="(val) => updateAgentAlerts({ telegramChatIdOverride: String(val ?? '') })"
            />
            <Button
              :disabled="!canTestAgentChat"
              class="shrink-0"
              data-testid="notify-test-agent-chat-btn"
              type="button"
              variant="secondary"
              @click="testAgentOverrideChat"
            >
              <Loader2 v-if="agentChatTesting" class="h-3.5 w-3.5 animate-spin" />
              <Send v-else class="h-3.5 w-3.5" />
              <span>{{
                agentChatTesting ? t('settings.telegramTesting') : t('settings.notifyTestAgentTarget')
              }}</span>
            </Button>
          </div>
          <div
            v-if="agentChatTestResult"
            :class="agentChatTestResult.success ? 'text-status-success' : 'text-status-danger'"
            class="text-xs flex items-center gap-2 flex-wrap"
          >
            <span
              :class="agentChatTestResult.success ? 'bg-emerald-500' : 'bg-red-500'"
              class="h-1.5 w-1.5 rounded-full shrink-0"
            ></span>
            <span>{{ agentChatTestResult.message }}</span>
          </div>
        </div>
      </div>
    </div>
  </SettingCard>
</template>
