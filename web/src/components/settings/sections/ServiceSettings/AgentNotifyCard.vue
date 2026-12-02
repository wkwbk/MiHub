<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import { Bell, Loader2, Send } from '@lucide/vue';
import { request } from '@/lib/http.js';
import { useI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import SettingCard from '@/components/settings/SettingCard.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import type { NotifyConfig } from '@/components/agents/types.js';

const { t } = useI18n();
const { showToast } = useToastStore();

const loading = ref(true);
const saving = ref(false);
const testing = ref(false);

const hasTelegramToken = ref(false);
const hasWebhookSecret = ref(false);
const clearTelegramToken = ref(false);
const clearWebhookSecret = ref(false);

const telegramBotToken = ref('');
const webhookSecret = ref('');

const form = reactive<NotifyConfig>({
  enabled: false,
  telegramChatId: '',
  webhookUrl: '',
  events: {
    workerOffline: true,
    coreError: true,
    certExpiring: true,
    quotaWarning: true,
    maxIpAlert: true,
  },
});

type NotifyEventKey = keyof NotifyConfig['events'];

const eventItems = computed<Array<{ key: NotifyEventKey; titleKey: string; descKey: string }>>(() => [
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

async function loadNotifyConfig() {
  loading.value = true;
  try {
    const res = await request<{ success: boolean; config?: NotifyConfig; error?: string }>('/api/agent/notify/config');
    if (res.success && res.config) {
      form.enabled = Boolean(res.config.enabled);
      form.telegramChatId = res.config.telegramChatId || '';
      form.webhookUrl = res.config.webhookUrl || '';
      hasTelegramToken.value = Boolean(res.config.hasTelegramToken);
      hasWebhookSecret.value = Boolean(res.config.hasWebhookSecret);
      form.events = {
        workerOffline: res.config.events?.workerOffline ?? true,
        coreError: res.config.events?.coreError ?? true,
        certExpiring: res.config.events?.certExpiring ?? true,
        quotaWarning: res.config.events?.quotaWarning ?? true,
        maxIpAlert: res.config.events?.maxIpAlert ?? true,
      };
      telegramBotToken.value = '';
      webhookSecret.value = '';
      clearTelegramToken.value = false;
      clearWebhookSecret.value = false;
    }
  } catch {
    // Non-fatal on initial settings load
  } finally {
    loading.value = false;
  }
}

async function saveConfig() {
  if (saving.value) return;
  saving.value = true;
  try {
    const payload: Record<string, unknown> = {
      enabled: form.enabled,
      telegramChatId: form.telegramChatId.trim(),
      webhookUrl: form.webhookUrl.trim(),
      clearTelegramToken: clearTelegramToken.value,
      clearWebhookSecret: clearWebhookSecret.value,
      events: { ...form.events },
    };
    if (telegramBotToken.value.trim()) {
      payload.telegramBotToken = telegramBotToken.value.trim();
    }
    if (webhookSecret.value.trim()) {
      payload.webhookSecret = webhookSecret.value.trim();
    }

    const res = await request<{ success: boolean; config?: NotifyConfig; error?: string }>('/api/agent/notify/config', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
    if (!res.success) {
      showToast(res.error || t('settings.agentNotifySaveFailed'), 'error');
      return;
    }
    if (res.config) {
      hasTelegramToken.value = Boolean(res.config.hasTelegramToken);
      hasWebhookSecret.value = Boolean(res.config.hasWebhookSecret);
    } else {
      if (clearTelegramToken.value) hasTelegramToken.value = false;
      else if (telegramBotToken.value.trim()) hasTelegramToken.value = true;
      if (clearWebhookSecret.value) hasWebhookSecret.value = false;
      else if (webhookSecret.value.trim()) hasWebhookSecret.value = true;
    }
    telegramBotToken.value = '';
    webhookSecret.value = '';
    clearTelegramToken.value = false;
    clearWebhookSecret.value = false;
    showToast(t('settings.agentNotifySaveSuccess'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('settings.agentNotifySaveFailed'), 'error');
  } finally {
    saving.value = false;
  }
}

async function sendTestNotify() {
  if (testing.value) return;
  testing.value = true;
  try {
    const res = await request<{ success: boolean; message?: string; error?: string }>('/api/agent/notify/test', {
      method: 'POST',
    });
    if (!res.success) {
      showToast(res.error || t('settings.agentNotifyTestFailed'), 'error');
      return;
    }
    showToast(res.message || t('settings.agentNotifyTestSuccess'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('settings.agentNotifyTestFailed'), 'error');
  } finally {
    testing.value = false;
  }
}

onMounted(() => {
  void loadNotifyConfig();
});
</script>

<template>
  <SettingCard :description="t('settings.agentNotifyDesc')" :title="t('settings.agentNotifyTitle')">
    <template #icon>
      <Bell class="h-4 w-4" />
    </template>
    <template #actions>
      <Loader2 v-if="loading" class="h-4 w-4 animate-spin text-fg-muted" />
      <Switch
        v-else
        v-model="form.enabled"
        :aria-label="t('settings.agentNotifyEnableLabel')"
        data-testid="agent-notify-enable-switch"
      />
    </template>

    <div
      v-if="loading"
      data-testid="agent-notify-loading"
      class="flex items-center justify-center gap-2 py-10 text-xs text-fg-muted"
    >
      <Loader2 class="h-4 w-4 animate-spin" />
      <span>{{ t('common.loading') }}</span>
    </div>

    <div v-else class="space-y-5">
      <!-- Telegram & Webhook Delivery -->
      <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
        <div class="space-y-3 rounded-md border border-line bg-inset/40 p-3.5">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-fg">{{ t('settings.agentNotifyTelegramSection') }}</span>
            <span v-if="hasTelegramToken && !clearTelegramToken" class="text-[11px] font-mono text-status-success">
              {{ t('settings.agentNotifyTokenSaved') }}
            </span>
          </div>

          <div>
            <div class="mb-1.5 flex items-center justify-between gap-2">
              <Label for="agent-notify-tg-token">{{ t('settings.agentNotifyBotTokenLabel') }}</Label>
              <button
                v-if="hasTelegramToken"
                class="text-[11px] text-status-danger hover:underline"
                type="button"
                @click="clearTelegramToken = !clearTelegramToken"
              >
                {{ clearTelegramToken ? t('settings.agentNotifyUndoClear') : t('settings.agentNotifyClearToken') }}
              </button>
            </div>
            <Input
              id="agent-notify-tg-token"
              v-model="telegramBotToken"
              :placeholder="
                clearTelegramToken
                  ? t('settings.agentNotifyBotTokenClearPlaceholder')
                  : hasTelegramToken
                    ? t('settings.agentNotifyBotTokenSavedPlaceholder')
                    : t('settings.agentNotifyBotTokenPlaceholder')
              "
              autocomplete="off"
              class="font-mono"
              type="password"
            />
          </div>

          <div>
            <Label class="mb-1.5" for="agent-notify-tg-chat">{{ t('settings.agentNotifyChatIdLabel') }}</Label>
            <Input
              id="agent-notify-tg-chat"
              v-model="form.telegramChatId"
              :placeholder="t('settings.agentNotifyChatIdPlaceholder')"
              class="font-mono"
              type="text"
            />
          </div>
        </div>

        <div class="space-y-3 rounded-md border border-line bg-inset/40 p-3.5">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-fg">{{ t('settings.agentNotifyWebhookSection') }}</span>
            <span v-if="hasWebhookSecret && !clearWebhookSecret" class="text-[11px] font-mono text-status-success">
              {{ t('settings.agentNotifyWebhookSecretConfigured') }}
            </span>
          </div>

          <div>
            <Label class="mb-1.5" for="agent-notify-webhook-url">{{ t('settings.agentNotifyWebhookUrlLabel') }}</Label>
            <Input
              id="agent-notify-webhook-url"
              v-model="form.webhookUrl"
              :placeholder="t('settings.agentNotifyWebhookUrlPlaceholder')"
              class="font-mono"
              type="text"
            />
          </div>

          <div>
            <div class="mb-1.5 flex items-center justify-between gap-2">
              <div class="flex items-center gap-1 min-w-0">
                <Label for="agent-notify-webhook-secret">{{ t('settings.agentNotifyWebhookSecretLabel') }}</Label>
                <SettingHelpTip :content="t('settings.agentNotifyWebhookSecretHint')" />
              </div>
              <button
                v-if="hasWebhookSecret"
                class="shrink-0 text-[11px] text-status-danger hover:underline"
                type="button"
                @click="clearWebhookSecret = !clearWebhookSecret"
              >
                {{ clearWebhookSecret ? t('settings.agentNotifyUndoClear') : t('settings.agentNotifyClearSecret') }}
              </button>
            </div>
            <Input
              id="agent-notify-webhook-secret"
              v-model="webhookSecret"
              :placeholder="
                clearWebhookSecret
                  ? t('settings.agentNotifyWebhookSecretClearPlaceholder')
                  : hasWebhookSecret
                    ? t('settings.agentNotifyWebhookSecretSavedPlaceholder')
                    : t('settings.agentNotifyWebhookSecretPlaceholder')
              "
              autocomplete="off"
              class="font-mono"
              type="password"
            />
          </div>
        </div>
      </div>

      <!-- Trigger Events -->
      <div class="space-y-2.5 border-t border-line pt-4">
        <h4 class="text-xs font-semibold text-fg">
          {{ t('settings.agentNotifyEventsTitle') }}
        </h4>
        <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          <div v-for="item in eventItems" :key="item.key" class="setting-switch-card">
            <div class="flex items-center gap-1.5 min-w-0">
              <span class="truncate text-xs font-medium text-fg">{{ t(item.titleKey) }}</span>
              <SettingHelpTip :content="t(item.descKey)" />
            </div>
            <Switch v-model="form.events[item.key]" :aria-label="t(item.titleKey)" class="shrink-0" />
          </div>
        </div>
      </div>

      <!-- Actions -->
      <div class="flex flex-wrap items-center justify-between gap-3 border-t border-line pt-4">
        <div class="flex items-center gap-1.5">
          <button
            :disabled="testing || saving || loading"
            class="inline-flex h-8 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent px-3 text-xs font-medium text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg disabled:cursor-not-allowed disabled:opacity-50"
            data-testid="agent-notify-test-btn"
            type="button"
            @click="sendTestNotify"
          >
            <Send class="h-3.5 w-3.5" />
            <span>{{ testing ? t('settings.agentNotifySendingTest') : t('settings.agentNotifySendTest') }}</span>
          </button>
          <SettingHelpTip :content="t('settings.agentNotifyTestHint')" />
        </div>

        <button
          :disabled="saving || loading"
          class="inline-flex h-8 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-accent bg-accent px-4 text-xs font-semibold text-accent-fg transition-colors hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
          data-testid="agent-notify-save-btn"
          type="button"
          @click="saveConfig"
        >
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ saving ? t('settings.agentNotifySavingBtn') : t('settings.agentNotifySaveBtn') }}</span>
        </button>
      </div>
    </div>
  </SettingCard>
</template>
