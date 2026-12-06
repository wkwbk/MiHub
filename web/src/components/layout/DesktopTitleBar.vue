<script setup lang="ts">
import { computed } from 'vue';
import { useRoute } from 'vue-router';
import { storeToRefs } from 'pinia';
import BrandLogo from '@/components/layout/BrandLogo.vue';
import NavActionGroup from '@/components/layout/NavActionGroup.vue';
import { useSessionStore } from '@/stores/useSessionStore.js';
import { useI18n } from '@/i18n/index.js';
import { translateRouteTitle } from '@/router/index.js';
import { getPanelDashboardPath, panelBasePathRef } from '@/utils/panel-path.js';

const props = withDefaults(
  defineProps<{
    isLoggedIn?: boolean;
  }>(),
  {
    isLoggedIn: false,
  },
);

const emit = defineEmits<{
  logout: [];
}>();

const route = useRoute();
const sessionStore = useSessionStore();
const { publicConfig } = storeToRefs(sessionStore);
const { t } = useI18n();

const isPublicEnabled = computed(() => publicConfig.value?.enablePublicPage === true);
const showExploreEntry = computed(() => props.isLoggedIn || isPublicEnabled.value);
const hideBranding = computed(
  () => publicConfig.value?.customPage?.enabled === true && publicConfig.value?.customPage?.hideBranding === true,
);
const currentPageTitle = computed(() => translateRouteTitle(route, t));
const dashboardPath = computed(() => getPanelDashboardPath(panelBasePathRef.value));
</script>

<template>
  <header
    :aria-label="t('nav.top')"
    class="app-nav-bar desktop-app-titlebar shrink-0 z-50 w-full bg-surface/90 backdrop-blur-md border-b border-line transition-colors duration-200 select-none"
  >
    <div class="desktop-titlebar-inner h-12 flex items-center justify-between gap-3">
      <div class="flex items-center gap-3 min-w-0">
        <BrandLogo :icon-size="24" :to="dashboardPath" text-size-class="text-base" />
        <template v-if="currentPageTitle">
          <span aria-hidden="true" class="h-3.5 w-px bg-line shrink-0"></span>
          <span class="text-xs font-medium text-fg-muted truncate">
            {{ currentPageTitle }}
          </span>
        </template>
      </div>

      <div class="flex items-center gap-1.5 shrink-0">
        <NavActionGroup
          :hide-external-repo="hideBranding"
          :is-logged-in="isLoggedIn"
          :show-divider="false"
          :show-explore="showExploreEntry"
          :with-focus-ring="true"
          rounded-class="rounded-md"
          @logout="emit('logout')"
        />
      </div>
    </div>
  </header>
</template>
