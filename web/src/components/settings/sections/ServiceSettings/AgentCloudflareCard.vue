<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { Cloud, Loader2, Trash2 } from '@lucide/vue';
import { request } from '@/lib/http.js';
import { useI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import SecretInput from '@/components/settings/SecretInput.vue';
import SettingCard from '@/components/settings/SettingCard.vue';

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
    const res = await request<{ success: boolean; hasToken: boolean }>('/api/agent/cloudflare/config');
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
      '/api/agent/cloudflare/config',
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
    await request('/api/agent/cloudflare/config', {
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
    <template #actions>
      <span
        v-if="loadingStatus"
        class="inline-flex items-center gap-1.5 rounded-md border border-line bg-hover px-2.5 py-0.5 text-[11px] font-medium text-fg-muted"
      >
        <Loader2 class="h-3 w-3 animate-spin" />
        {{ t('common.loading') }}
      </span>
      <span
        v-else
        :class="
          hasCfToken
            ? 'border-status-success-border bg-status-success-bg text-status-success'
            : 'border-line bg-hover text-fg-muted'
        "
        class="inline-flex items-center rounded-md border px-2.5 py-0.5 text-[11px] font-medium"
      >
        {{ hasCfToken ? t('settings.agentCloudflareStatusReady') : t('settings.agentCloudflareStatusEmpty') }}
      </span>
    </template>

    <div
      v-if="loadingStatus"
      data-testid="agent-cloudflare-loading"
      class="flex items-center justify-center gap-2 py-8 text-xs text-fg-muted"
    >
      <Loader2 class="h-4 w-4 animate-spin" />
      <span>{{ t('common.loading') }}</span>
    </div>

    <div v-else class="space-y-4">
      <SecretInput
        :hint="t('settings.agentCloudflareTokenHint')"
        :label="t('settings.agentCloudflareTokenLabel')"
        :model-value="cfTokenInput"
        :placeholder="
          hasCfToken ? t('settings.agentCloudflareTokenSavedPlaceholder') : t('settings.agentCloudflareTokenPlaceholder')
        "
        @update:model-value="cfTokenInput = String($event ?? '')"
      />

      <div class="flex flex-wrap items-center justify-between gap-2">
        <button
          v-if="hasCfToken"
          :disabled="savingToken"
          class="inline-flex h-8 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-status-danger-border bg-transparent px-3 text-xs font-medium text-status-danger transition-colors hover:bg-status-danger-bg disabled:opacity-50"
          data-testid="agent-cloudflare-clear-btn"
          type="button"
          @click="clearCloudflareToken"
        >
          <Trash2 class="h-3.5 w-3.5" />
          <span>{{ t('settings.agentCloudflareClearBtn') }}</span>
        </button>
        <span v-else />

        <button
          :disabled="savingToken"
          class="inline-flex h-8 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-accent bg-accent px-4 text-xs font-semibold text-accent-fg transition-colors hover:opacity-90 disabled:opacity-50"
          data-testid="agent-cloudflare-save-btn"
          type="button"
          @click="saveCloudflareToken"
        >
          <Loader2 v-if="savingToken" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ savingToken ? t('settings.agentCloudflareSavingBtn') : t('settings.agentCloudflareSaveBtn') }}</span>
        </button>
      </div>
    </div>
  </SettingCard>
</template>
