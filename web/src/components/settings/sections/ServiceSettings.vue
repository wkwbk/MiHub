<script lang="ts" setup>
import ShortLinkCard from '@/components/settings/sections/ServiceSettings/ShortLinkCard.vue';
import TurnstileCard from '@/components/settings/sections/ServiceSettings/TurnstileCard.vue';
import NotificationChannelsCard from '@/components/settings/sections/ServiceSettings/NotificationChannelsCard.vue';
import TelegramBotCard from '@/components/settings/sections/ServiceSettings/TelegramBotCard.vue';
import AgentDnsProvidersCard from '@/components/settings/sections/ServiceSettings/AgentDnsProvidersCard.vue';
import GitHubCard from '@/components/settings/sections/ServiceSettings/GitHubCard.vue';
import CronCard from '@/components/settings/sections/ServiceSettings/CronCard.vue';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

withDefaults(
  defineProps<{
    highlightedFocusId?: string;
  }>(),
  {
    highlightedFocusId: '',
  },
);

const settingsModel = defineModel<AppSettingsConfig>('settings', { required: true });
</script>

<template>
  <div class="space-y-4">
    <ShortLinkCard v-model:settings="settingsModel" />
    <TurnstileCard v-model:settings="settingsModel" />
    <NotificationChannelsCard v-model:settings="settingsModel" />
    <TelegramBotCard v-model:settings="settingsModel" />
    <AgentDnsProvidersCard :highlighted-focus-id="highlightedFocusId" />
    <GitHubCard v-model:settings="settingsModel" :highlighted-focus-id="highlightedFocusId" />
    <CronCard v-model:settings="settingsModel" />
  </div>
</template>
