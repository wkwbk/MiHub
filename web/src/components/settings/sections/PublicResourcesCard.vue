<script lang="ts" setup>
import { computed, reactive, ref } from 'vue';
import { Layers } from '@lucide/vue';
import TabbedSettingCard, { type TabbedSettingCardTab } from '@/components/settings/TabbedSettingCard.vue';
import ClientSettings from '@/components/settings/sections/ClientSettings.vue';
import PublicCoresSettings from '@/components/settings/sections/PublicCoresSettings.vue';
import PublicLinksSettings from '@/components/settings/sections/PublicLinksSettings.vue';
import { useI18n } from '@/i18n/index.js';

type ResourceTab = 'clients' | 'cores' | 'links';

const { t } = useI18n();

const activeTab = ref<ResourceTab>('clients');
const enabledState = reactive<Record<ResourceTab, boolean>>({
  clients: false,
  cores: false,
  links: false,
});

const resourceTabs = computed<TabbedSettingCardTab[]>(() => [
  {
    value: 'clients',
    label: t('settings.publicResourcesTabClients'),
    enabled: enabledState.clients,
    testId: 'public-resources-tab-clients',
  },
  {
    value: 'cores',
    label: t('settings.publicResourcesTabCores'),
    enabled: enabledState.cores,
    testId: 'public-resources-tab-cores',
  },
  {
    value: 'links',
    label: t('settings.publicResourcesTabLinks'),
    enabled: enabledState.links,
    testId: 'public-resources-tab-links',
  },
]);

function handleTabChange(next: string): void {
  if (next === 'cores' || next === 'links') {
    activeTab.value = next;
  } else {
    activeTab.value = 'clients';
  }
}
</script>

<template>
  <TabbedSettingCard
    :description="t('settings.publicResourcesDesc')"
    :model-value="activeTab"
    :tabs="resourceTabs"
    :title="t('settings.publicResourcesTitle')"
    tabs-test-id="public-resources-tabs"
    @update:model-value="handleTabChange"
  >
    <template #icon>
      <Layers class="h-4 w-4" />
    </template>

    <ClientSettings v-show="activeTab === 'clients'" embedded @update:enabled="enabledState.clients = $event" />
    <PublicCoresSettings v-show="activeTab === 'cores'" embedded @update:enabled="enabledState.cores = $event" />
    <PublicLinksSettings v-show="activeTab === 'links'" embedded @update:enabled="enabledState.links = $event" />
  </TabbedSettingCard>
</template>
