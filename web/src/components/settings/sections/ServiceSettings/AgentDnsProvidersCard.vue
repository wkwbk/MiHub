<script lang="ts" setup>
import { onMounted, ref } from 'vue';
import { Cloud, KeyRound, Loader2, Plus } from '@lucide/vue';
import { fetchAgentDnsProviders } from '@/lib/agent-api.js';
import { useI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import SettingCard from '@/components/settings/SettingCard.vue';
import { Button } from '@/components/ui/button/index.js';
import DnsProvidersModal from '@/components/agents/modals/DnsProvidersModal.vue';
import { getDnsProviderCredentialHint, getDnsProviderTypeLabelKey } from '@/components/agents/domains-certs/types.js';
import type { DnsProviderInfo } from '@/components/agents/types.js';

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
const providers = ref<DnsProviderInfo[]>([]);
const modalOpen = ref(false);

async function loadProviders() {
  loadingStatus.value = providers.value.length === 0;
  try {
    const res = await fetchAgentDnsProviders<{ success: boolean; providers?: DnsProviderInfo[] }>();
    providers.value = Array.isArray(res.providers) ? res.providers : [];
  } catch {
    // Non-fatal on initial settings load
  } finally {
    loadingStatus.value = false;
  }
}

function handleFlash(message: string, isError?: boolean) {
  showToast(message, isError ? 'error' : 'success');
}

onMounted(() => {
  void loadProviders();
});
</script>

<template>
  <SettingCard
    id="setting-agent-dns"
    :class="highlightedFocusId === 'setting-agent-dns' ? 'ring-1 ring-line-strong' : ''"
    :description="t('settings.agentDnsDesc')"
    :title="t('settings.agentDnsTitle')"
  >
    <template #icon>
      <Cloud class="h-4 w-4" />
    </template>
    <template #actions>
      <Button
        v-if="!loadingStatus"
        class="h-8"
        data-testid="agent-dns-manage-btn"
        size="sm"
        type="button"
        variant="secondary"
        @click="modalOpen = true"
      >
        <KeyRound class="h-3.5 w-3.5" />
        <span>
          {{
            providers.length > 0
              ? t('agents.modals.cloudflare.providersCountBtn', { count: providers.length })
              : t('settings.agentDnsManageBtn')
          }}
        </span>
      </Button>
    </template>

    <div
      v-if="loadingStatus"
      class="flex items-center justify-center gap-2 py-8 text-xs text-fg-muted"
      data-testid="agent-dns-loading"
    >
      <Loader2 class="h-4 w-4 animate-spin" />
      <span>{{ t('common.loading') }}</span>
    </div>

    <div
      v-else-if="providers.length === 0"
      class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 rounded-md border border-dashed border-line bg-inset/30 px-3.5 py-3 text-xs"
      data-testid="agent-dns-empty"
    >
      <span class="text-fg-muted">{{ t('settings.agentDnsEmptyHint') }}</span>
      <Button
        class="h-8 shrink-0"
        data-testid="agent-dns-add-btn"
        size="sm"
        type="button"
        variant="primary"
        @click="modalOpen = true"
      >
        <Plus class="h-3.5 w-3.5" />
        <span>{{ t('settings.agentDnsAddBtn') }}</span>
      </Button>
    </div>

    <div v-else class="space-y-2" data-testid="agent-dns-provider-list">
      <div
        v-for="item in providers"
        :key="item.id"
        class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-line bg-inset/40 px-3.5 py-2.5 text-xs"
      >
        <div class="flex flex-wrap items-center gap-1.5 min-w-0">
          <span class="font-medium text-fg truncate">{{ item.name }}</span>
          <span
            class="px-1.5 py-0.5 rounded border border-line bg-inset text-[10px] font-mono text-fg-muted"
            data-testid="agent-dns-provider-type-badge"
          >
            {{ t(getDnsProviderTypeLabelKey(item.type)) }}
          </span>
          <span
            v-if="item.isDefault"
            class="px-1.5 py-0.5 rounded border border-status-success-border bg-status-success-bg text-[10px] font-medium text-status-success"
          >
            {{ t('agents.modals.cloudflare.providerDefaultBadge') }}
          </span>
        </div>
        <span class="font-mono text-[11px] text-fg-muted">
          {{ getDnsProviderCredentialHint(item) }}
        </span>
      </div>
    </div>

    <DnsProvidersModal
      v-model:show="modalOpen"
      :providers="providers"
      @changed="loadProviders"
      @flash="handleFlash"
    />
  </SettingCard>
</template>
