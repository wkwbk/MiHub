<script setup lang="ts">
import { ref } from 'vue';
import { KeyRound } from '@lucide/vue';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { request } from '@/lib/http.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import SettingCard from '@/components/settings/SettingCard.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';

const { showToast } = useToastStore();
const { t } = useI18n();

const currentPassword = ref('');
const newPassword = ref('');
const confirmPassword = ref('');
const submitting = ref(false);

async function submitPasswordChange() {
  if (submitting.value) return;

  const current = currentPassword.value.trim();
  const next = newPassword.value.trim();
  const confirm = confirmPassword.value.trim();

  if (!current || !next || !confirm) {
    showToast(t('systemSettings.adminPasswordFieldsRequired'), 'error');
    return;
  }
  if (next.length < 8) {
    showToast(t('systemSettings.adminPasswordTooShort'), 'error');
    return;
  }
  if (next !== confirm) {
    showToast(t('systemSettings.adminPasswordMismatch'), 'error');
    return;
  }

  submitting.value = true;
  try {
    const res = await request<{ success?: boolean; message?: string; error?: string }>(API_ENDPOINTS.AUTH_PASSWORD, {
      method: 'POST',
      body: JSON.stringify({
        currentPassword: current,
        newPassword: next,
      }),
    });
    if (res?.success === false) {
      showToast(res.error || t('systemSettings.adminPasswordUpdateFailed'), 'error');
      return;
    }
    currentPassword.value = '';
    newPassword.value = '';
    confirmPassword.value = '';
    showToast(t('systemSettings.adminPasswordUpdatedToast'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('systemSettings.adminPasswordUpdateFailed'), 'error');
  } finally {
    submitting.value = false;
  }
}
</script>

<template>
  <SettingCard
    :description="t('systemSettings.adminPasswordDesc')"
    :title="t('systemSettings.adminPasswordTitle')"
  >
    <template #icon>
      <KeyRound class="h-4 w-4" />
    </template>

    <form class="space-y-4 text-xs" @submit.prevent="submitPasswordChange">
      <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
        <div>
          <Label class="mb-1.5" for="admin-password-current">{{ t('systemSettings.adminPasswordCurrentLabel') }}</Label>
          <Input
            id="admin-password-current"
            v-model="currentPassword"
            autocomplete="current-password"
            data-testid="admin-password-current"
            :placeholder="t('systemSettings.adminPasswordCurrentPlaceholder')"
            type="password"
          />
        </div>
        <div>
          <Label class="mb-1.5" for="admin-password-new">{{ t('systemSettings.adminPasswordNewLabel') }}</Label>
          <Input
            id="admin-password-new"
            v-model="newPassword"
            autocomplete="new-password"
            data-testid="admin-password-new"
            :placeholder="t('systemSettings.adminPasswordNewPlaceholder')"
            type="password"
          />
        </div>
        <div>
          <Label class="mb-1.5" for="admin-password-confirm">{{ t('systemSettings.adminPasswordConfirmLabel') }}</Label>
          <Input
            id="admin-password-confirm"
            v-model="confirmPassword"
            autocomplete="new-password"
            data-testid="admin-password-confirm"
            :placeholder="t('systemSettings.adminPasswordConfirmPlaceholder')"
            type="password"
          />
        </div>
      </div>

      <div class="flex items-center justify-end gap-2 pt-1">
        <SettingHelpTip :content="t('systemSettings.adminPasswordRevokeHint')" align="end" />
        <Button :disabled="submitting" data-testid="admin-password-submit" size="sm" type="submit" variant="primary">
          {{ submitting ? t('systemSettings.adminPasswordSubmitting') : t('systemSettings.adminPasswordSubmit') }}
        </Button>
      </div>
    </form>
  </SettingCard>
</template>
