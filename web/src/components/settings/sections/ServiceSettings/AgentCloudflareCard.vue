<script lang="ts" setup>
import { onMounted, ref } from 'vue';
import { Cloud, Loader2 } from '@lucide/vue';
import { request } from '@/lib/http.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { useI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import SecretInput from '@/components/settings/SecretInput.vue';
import SettingCard from '@/components/settings/SettingCard.vue';
import { Button } from '@/components/ui/button/index.js';

withDefaults(
  defineProps<{
    highlightedFocusId?: string;
  }>(),
  {
    highlightedFocusId: '',
  },
);

const { t } = useI18n();
const { showToast } = useToastStore();

const loadingStatus = ref(true);
const hasCfToken = ref(false);
const cfTokenInput = ref('');
const savingToken = ref(false);

async function loadCloudflareStatus() {
  loadingStatus.value = true;
  try {
    const res = await request<{ success: boolean; hasToken: boolean }>(API_ENDPOINTS.AGENT_CLOUDFLARE_CONFIG);
    hasCfToken.value = Boolean(res.hasToken);
  } catch {
    // Non-fatal on initial settings load
  } finally {
    loadingStatus.value = false;
  }
}

async function saveCloudflareToken() {
  if (savingToken.value) return;
  const token = cfTokenInput.value.trim();
  if (!token) {
    showToast(t('settings.agentCloudflareTokenRequired'), 'error');
    return;
  }

  savingToken.value = true;
  try {
    const res = await request<{ success: boolean; hasToken: boolean; error?: string }>(
      API_ENDPOINTS.AGENT_CLOUDFLARE_CONFIG,
      {
        method: 'POST',
        body: JSON.stringify({ token }),
      },
    );
    if (!res.success) {
      showToast(res.error || t('settings.agentCloudflareVerifyFailed'), 'error');
      return;
    }
    hasCfToken.value = Boolean(res.hasToken);
    cfTokenInput.value = '';
    showToast(t('settings.agentCloudflareSaveSuccess'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('settings.agentCloudflareVerifyFailed'), 'error');
  } finally {
    savingToken.value = false;
  }
}

async function clearCloudflareToken() {
  if (savingToken.value) return;
  savingToken.value = true;
  try {
    await request(API_ENDPOINTS.AGENT_CLOUDFLARE_CONFIG, {
      method: 'POST',
      body: JSON.stringify({ clear: true }),
    });
    hasCfToken.value = false;
    cfTokenInput.value = '';
    showToast(t('settings.agentCloudflareClearSuccess'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('settings.agentCloudflareVerifyFailed'), 'error');
  } finally {
    savingToken.value = false;
  }
}

onMounted(() => {
  void loadCloudflareStatus();
});
</script>

<template>
  <SettingCard
    id="setting-agent-cloudflare"
    :class="highlightedFocusId === 'setting-agent-cloudflare' ? 'ring-1 ring-line-strong' : ''"
    :description="t('settings.agentCloudflareDesc')"
    :title="t('settings.agentCloudflareTitle')"
  >
    <template #icon>
      <Cloud class="h-4 w-4" />
    </template>

    <div
      v-if="loadingStatus"
      class="flex items-center justify-center gap-2 py-8 text-xs text-fg-muted"
      data-testid="agent-cloudflare-loading"
    >
      <Loader2 class="h-4 w-4 animate-spin" />
      <span>{{ t('common.loading') }}</span>
    </div>

    <div v-else class="space-y-4">
      <SecretInput
        :clear-disabled="savingToken"
        :clearable="hasCfToken"
        :hint="t('settings.agentCloudflareTokenHint')"
        :label="t('settings.agentCloudflareTokenLabel')"
        :model-value="cfTokenInput"
        :placeholder="
          hasCfToken
            ? t('settings.agentCloudflareTokenSavedPlaceholder')
            : t('settings.agentCloudflareTokenPlaceholder')
        "
        :saved="hasCfToken"
        clear-test-id="agent-cloudflare-clear-btn"
        status-test-id="agent-cloudflare-token-status"
        @toggle-clear="clearCloudflareToken"
        @update:model-value="cfTokenInput = String($event ?? '')"
      />

      <div class="flex items-center justify-end">
        <Button
          :disabled="savingToken"
          class="h-8 px-4"
          data-testid="agent-cloudflare-save-btn"
          size="sm"
          type="button"
          variant="primary"
          @click="saveCloudflareToken"
        >
          <Loader2 v-if="savingToken" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ savingToken ? t('settings.agentCloudflareSavingBtn') : t('settings.agentCloudflareSaveBtn') }}</span>
        </Button>
      </div>
    </div>
  </SettingCard>
</template>
