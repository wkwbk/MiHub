<script setup lang="ts">
import { onMounted, ref } from 'vue';
import QRCode from 'qrcode';
import { Check, Copy, KeyRound, Loader2, ShieldCheck, ShieldOff } from '@lucide/vue';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { request } from '@/lib/http.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import SettingCard from '@/components/settings/SettingCard.vue';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';

interface TwoFactorStatusResponse {
  success?: boolean;
  enabled?: boolean;
  enabledAt?: string | null;
  recoveryCodesRemaining?: number;
  disabledByEnv?: boolean;
}

const { showToast } = useToastStore();
const { t } = useI18n();

const loadingStatus = ref(true);
const enabled = ref(false);
const enabledAt = ref<string | null>(null);
const recoveryCodesRemaining = ref(0);
const disabledByEnv = ref(false);

const setupOpen = ref(false);
const setupLoading = ref(false);
const setupSecret = ref('');
const setupUri = ref('');
const qrDataUrl = ref('');
const verifyCode = ref('');
const enabling = ref(false);
const freshRecoveryCodes = ref<string[]>([]);

const disableOpen = ref(false);
const disablePassword = ref('');
const disableCode = ref('');
const disabling = ref(false);
const copiedSecret = ref(false);
const copiedRecovery = ref(false);

async function loadStatus() {
  loadingStatus.value = true;
  try {
    const res = await request<TwoFactorStatusResponse>(API_ENDPOINTS.AUTH_2FA_STATUS);
    if (res.success !== false) {
      enabled.value = Boolean(res.enabled);
      enabledAt.value = res.enabledAt ?? null;
      recoveryCodesRemaining.value = Number(res.recoveryCodesRemaining || 0);
      disabledByEnv.value = Boolean(res.disabledByEnv);
    }
  } catch {
    // Non-fatal on initial load
  } finally {
    loadingStatus.value = false;
  }
}

async function startSetup() {
  setupLoading.value = true;
  freshRecoveryCodes.value = [];
  verifyCode.value = '';
  try {
    const res = await request<{
      success?: boolean;
      secret?: string;
      otpauthUri?: string;
      error?: string;
    }>(API_ENDPOINTS.AUTH_2FA_SETUP, { method: 'POST', body: '{}' });
    if (!res.secret || !res.otpauthUri) {
      showToast(res.error || t('systemSettings.twoFactorSetupFailed'), 'error');
      return;
    }
    setupSecret.value = res.secret;
    setupUri.value = res.otpauthUri;
    qrDataUrl.value = await QRCode.toDataURL(res.otpauthUri, { width: 176, margin: 1 });
    setupOpen.value = true;
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('systemSettings.twoFactorSetupFailed'), 'error');
  } finally {
    setupLoading.value = false;
  }
}

async function confirmEnable() {
  if (!verifyCode.value.trim()) {
    showToast(t('systemSettings.twoFactorCodeRequired'), 'error');
    return;
  }
  enabling.value = true;
  try {
    const res = await request<{
      success?: boolean;
      enabled?: boolean;
      enabledAt?: string | null;
      recoveryCodes?: string[];
      recoveryCodesRemaining?: number;
      error?: string;
    }>(API_ENDPOINTS.AUTH_2FA_ENABLE, {
      method: 'POST',
      body: JSON.stringify({ code: verifyCode.value.trim() }),
    });
    if (!res.success) {
      showToast(res.error || t('systemSettings.twoFactorEnableFailed'), 'error');
      return;
    }
    enabled.value = true;
    enabledAt.value = res.enabledAt ?? new Date().toISOString();
    recoveryCodesRemaining.value = Number(res.recoveryCodesRemaining ?? res.recoveryCodes?.length ?? 0);
    freshRecoveryCodes.value = Array.isArray(res.recoveryCodes) ? res.recoveryCodes : [];
    setupOpen.value = false;
    setupSecret.value = '';
    setupUri.value = '';
    qrDataUrl.value = '';
    verifyCode.value = '';
    showToast(t('systemSettings.twoFactorEnabledToast'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('systemSettings.twoFactorEnableFailed'), 'error');
  } finally {
    enabling.value = false;
  }
}

async function confirmDisable() {
  if (!disablePassword.value || !disableCode.value.trim()) {
    showToast(t('systemSettings.twoFactorDisableFieldsRequired'), 'error');
    return;
  }
  disabling.value = true;
  try {
    const res = await request<{ success?: boolean; error?: string }>(API_ENDPOINTS.AUTH_2FA_DISABLE, {
      method: 'POST',
      body: JSON.stringify({
        password: disablePassword.value,
        code: disableCode.value.trim(),
      }),
    });
    if (!res.success) {
      showToast(res.error || t('systemSettings.twoFactorDisableFailed'), 'error');
      return;
    }
    enabled.value = false;
    enabledAt.value = null;
    recoveryCodesRemaining.value = 0;
    freshRecoveryCodes.value = [];
    disableOpen.value = false;
    disablePassword.value = '';
    disableCode.value = '';
    showToast(t('systemSettings.twoFactorDisabledToast'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('systemSettings.twoFactorDisableFailed'), 'error');
  } finally {
    disabling.value = false;
  }
}

async function copySecret() {
  if (!setupSecret.value) return;
  const ok = await copyTextToClipboard(setupSecret.value);
  if (ok) {
    copiedSecret.value = true;
    setTimeout(() => {
      copiedSecret.value = false;
    }, 1500);
  }
}

async function copyRecoveryCodes() {
  if (freshRecoveryCodes.value.length === 0) return;
  const ok = await copyTextToClipboard(freshRecoveryCodes.value.join('\n'));
  if (ok) {
    copiedRecovery.value = true;
    showToast(t('systemSettings.twoFactorRecoveryCopied'), 'success');
    setTimeout(() => {
      copiedRecovery.value = false;
    }, 1500);
  }
}

onMounted(loadStatus);
</script>

<template>
  <SettingCard
    :description="t('systemSettings.twoFactorDesc')"
    :title="t('systemSettings.twoFactorTitle')"
  >
    <template #icon>
      <ShieldCheck v-if="!loadingStatus && enabled" class="h-4 w-4 text-emerald-500" />
      <KeyRound v-else class="h-4 w-4" />
    </template>
    <template #actions>
      <span
        v-if="loadingStatus"
        data-testid="two-factor-loading"
        class="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-md border border-line bg-hover text-fg-muted text-[11px] font-medium"
      >
        <Loader2 class="h-3 w-3 animate-spin" />
        {{ t('common.loading') }}
      </span>
      <template v-else>
        <span
          class="inline-flex items-center px-2.5 py-0.5 rounded-md border text-[11px] font-medium"
          :class="
            enabled
              ? 'bg-status-success-bg text-status-success border-status-success-border'
              : 'bg-hover text-fg-muted border-line'
          "
        >
          {{ enabled ? t('systemSettings.twoFactorStatusEnabled') : t('systemSettings.twoFactorStatusDisabled') }}
        </span>
        <button
          v-if="!enabled && !setupOpen"
          type="button"
          :disabled="setupLoading"
          class="px-3.5 py-1.5 text-xs font-semibold text-accent-fg rounded-md bg-accent border border-accent hover:opacity-90 disabled:opacity-50 transition-colors"
          @click="startSetup"
        >
          {{ setupLoading ? t('systemSettings.twoFactorGenerating') : t('systemSettings.twoFactorEnableBtn') }}
        </button>
        <button
          v-if="enabled"
          type="button"
          class="px-3.5 py-1.5 text-xs font-medium rounded-md border border-line bg-transparent text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors inline-flex items-center gap-1"
          @click="disableOpen = !disableOpen"
        >
          <ShieldOff class="h-3.5 w-3.5" />
          {{ t('systemSettings.twoFactorDisableBtn') }}
        </button>
      </template>
    </template>

    <div v-if="!loadingStatus" class="space-y-4 text-xs">
      <div v-if="disabledByEnv" class="callout-warning">
        {{ t('systemSettings.twoFactorDisabledByEnvHint') }}
      </div>

      <!-- Setup Wizard -->
      <div v-if="setupOpen" class="rounded-md border border-line bg-inset/40 p-4 space-y-4">
        <div class="grid grid-cols-1 sm:grid-cols-[176px_1fr] gap-4 items-center">
          <div class="flex items-center justify-center rounded-md border border-line bg-white p-2 w-44 h-44 mx-auto sm:mx-0">
            <img v-if="qrDataUrl" :src="qrDataUrl" alt="2FA QR Code" class="w-40 h-40 object-contain" />
          </div>
          <div class="space-y-3 min-w-0">
            <p class="text-xs text-fg-muted leading-relaxed">
              {{ t('systemSettings.twoFactorScanHint') }}
            </p>
            <div class="space-y-1">
              <span class="text-[11px] text-fg-muted">{{ t('systemSettings.twoFactorSecretLabel') }}</span>
              <div class="flex items-center gap-2">
                <code class="flex-1 min-w-0 truncate rounded-md border border-line bg-surface px-2.5 py-1.5 font-mono text-xs text-fg select-all">
                  {{ setupSecret }}
                </code>
                <button
                  type="button"
                  class="inline-flex h-8 px-2.5 items-center gap-1 rounded-md border border-line bg-transparent text-fg-muted hover:bg-hover hover:text-fg transition-colors shrink-0"
                  @click="copySecret"
                >
                  <Check v-if="copiedSecret" class="h-3.5 w-3.5 text-emerald-500" />
                  <Copy v-else class="h-3.5 w-3.5" />
                  {{ t('systemSettings.twoFactorCopySecret') }}
                </button>
              </div>
            </div>
            <div class="flex flex-wrap items-end gap-2 pt-1">
              <div class="flex-1 min-w-[160px]">
                <Label class="mb-1.5">{{ t('systemSettings.twoFactorVerifyCodeLabel') }}</Label>
                <Input
                  v-model="verifyCode"
                  placeholder="123456"
                  maxlength="6"
                />
              </div>
              <button
                type="button"
                :disabled="enabling"
                class="h-9 px-4 text-xs font-semibold text-accent-fg rounded-md bg-accent border border-accent hover:opacity-90 disabled:opacity-50 transition-colors"
                @click="confirmEnable"
              >
                {{ enabling ? t('systemSettings.twoFactorVerifying') : t('systemSettings.twoFactorConfirmEnable') }}
              </button>
              <button
                type="button"
                class="h-9 px-3 text-xs font-medium rounded-md border border-line bg-transparent text-fg-muted hover:bg-hover hover:text-fg transition-colors"
                @click="setupOpen = false"
              >
                {{ t('common.cancel') }}
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- One-time Recovery Codes Banner after Enabling -->
      <div v-if="freshRecoveryCodes.length > 0" class="rounded-md border border-status-warning-border bg-status-warning-bg p-4 space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="font-semibold text-status-warning">{{ t('systemSettings.twoFactorRecoveryTitle') }}</div>
          <button
            type="button"
            class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-status-warning-border bg-surface text-xs font-medium text-fg hover:bg-hover transition-colors"
            @click="copyRecoveryCodes"
          >
            <Check v-if="copiedRecovery" class="h-3.5 w-3.5 text-emerald-500" />
            <Copy v-else class="h-3.5 w-3.5" />
            {{ t('systemSettings.twoFactorCopyRecovery') }}
          </button>
        </div>
        <p class="text-[11px] text-fg-muted leading-relaxed">{{ t('systemSettings.twoFactorRecoveryDesc') }}</p>
        <div class="grid grid-cols-2 sm:grid-cols-4 gap-2">
          <code
            v-for="rc in freshRecoveryCodes"
            :key="rc"
            class="rounded border border-line bg-surface px-2.5 py-1.5 text-center font-mono text-xs text-fg select-all"
          >
            {{ rc }}
          </code>
        </div>
      </div>

      <!-- Enabled Summary -->
      <div v-if="enabled && !disableOpen" class="flex flex-wrap items-center gap-4 text-fg-muted">
        <span>{{ t('systemSettings.twoFactorRecoveryRemaining', { count: recoveryCodesRemaining }) }}</span>
        <span v-if="enabledAt" class="font-mono text-[11px]">
          {{ t('systemSettings.twoFactorEnabledAt', { time: enabledAt.slice(0, 19).replace('T', ' ') }) }}
        </span>
      </div>

      <!-- Disable Confirmation Form -->
      <div v-if="enabled && disableOpen" class="rounded-md border border-status-danger-border bg-status-danger-bg/40 p-4 space-y-3">
        <div class="font-medium text-fg">{{ t('systemSettings.twoFactorDisableConfirmHint') }}</div>
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div>
            <Label class="mb-1.5">{{ t('systemSettings.twoFactorAdminPassword') }}</Label>
            <Input
              v-model="disablePassword"
              type="password"
              :placeholder="t('login.passwordPlaceholder')"
            />
          </div>
          <div>
            <Label class="mb-1.5">{{ t('systemSettings.twoFactorCurrentOrRecovery') }}</Label>
            <Input
              v-model="disableCode"
              placeholder="123456 / ABCD-EFGH"
            />
          </div>
        </div>
        <div class="flex items-center justify-end gap-2">
          <button
            type="button"
            class="h-8 px-3 text-xs font-medium rounded-md border border-line bg-transparent text-fg-muted hover:bg-hover hover:text-fg transition-colors"
            @click="disableOpen = false"
          >
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            :disabled="disabling"
            class="h-8 px-3.5 text-xs font-semibold rounded-md border border-status-danger-border bg-status-danger-bg text-status-danger hover:opacity-90 disabled:opacity-50 transition-colors"
            @click="confirmDisable"
          >
            {{ disabling ? t('systemSettings.twoFactorDisabling') : t('systemSettings.twoFactorConfirmDisable') }}
          </button>
        </div>
      </div>
    </div>
  </SettingCard>
</template>
