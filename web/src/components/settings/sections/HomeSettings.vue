<script lang="ts" setup>
import { computed } from 'vue';
import { Home } from '@lucide/vue';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import SettingCard from '@/components/settings/SettingCard.vue';
import AnnouncementSettings from '@/components/settings/sections/AnnouncementSettings.vue';
import ClientSettings from '@/components/settings/sections/ClientSettings.vue';
import GuestbookManagement from '@/components/settings/sections/GuestbookManagement.vue';
import PublicCoresSettings from '@/components/settings/sections/PublicCoresSettings.vue';
import PublicLinksSettings from '@/components/settings/sections/PublicLinksSettings.vue';
import { useI18n } from '@/i18n/index.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

const { t } = useI18n();

const settingsModel = defineModel<AppSettingsConfig>('settings', { required: true });

const patchSettings = (patch: Partial<AppSettingsConfig>): void => {
  settingsModel.value = {
    ...settingsModel.value,
    ...patch,
  };
};

const heroTitle1 = computed({
  get: () => (typeof settingsModel.value.heroTitle1 === 'string' ? settingsModel.value.heroTitle1 : ''),
  set: (val: string) => patchSettings({ heroTitle1: val }),
});

const heroTitle2 = computed({
  get: () => (typeof settingsModel.value.heroTitle2 === 'string' ? settingsModel.value.heroTitle2 : ''),
  set: (val: string) => patchSettings({ heroTitle2: val }),
});

const heroDescription = computed({
  get: () => (typeof settingsModel.value.heroDescription === 'string' ? settingsModel.value.heroDescription : ''),
  set: (val: string) => patchSettings({ heroDescription: val }),
});
</script>

<template>
  <div v-if="settingsModel" class="space-y-4">
    <SettingCard :description="t('settings.homeHeroDesc')" :title="t('settings.homeHeroTitle')">
      <template #icon>
        <Home class="h-4 w-4" />
      </template>
      <div class="grid grid-cols-1 md:grid-cols-2 gap-6">
        <div>
          <Label class="mb-1.5">{{ t('settings.homeHeroTitle1') }}</Label>
          <Input v-model="heroTitle1" :placeholder="t('settings.homeHeroTitle1Placeholder')" />
        </div>
        <div>
          <Label class="mb-1.5">{{ t('settings.homeHeroTitle2') }}</Label>
          <Input v-model="heroTitle2" :placeholder="t('settings.homeHeroTitle2Placeholder')" />
        </div>
        <div class="md:col-span-2">
          <Label class="mb-1.5">{{ t('settings.homeHeroDescription') }}</Label>
          <Input v-model="heroDescription" :placeholder="t('settings.homeHeroDescriptionPlaceholder')" />
        </div>
      </div>
    </SettingCard>

    <ClientSettings />

    <PublicCoresSettings />

    <PublicLinksSettings />

    <AnnouncementSettings v-model:settings="settingsModel" />

    <GuestbookManagement v-model:settings="settingsModel" />
  </div>
</template>
