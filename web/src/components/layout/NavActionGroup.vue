<script lang="ts" setup>
import { computed } from 'vue';
import { useRoute } from 'vue-router';
import { BarChart3, Compass, LogOut, MessageSquare, ScrollText } from '@lucide/vue';
import ThemeToggle from '@/components/layout/ThemeToggle.vue';
import LoginEntryButton from '@/components/layout/LoginEntryButton.vue';
import ExternalRepoButton from '@/components/layout/ExternalRepoButton.vue';
import LanguageSwitcher from '@/components/layout/LanguageSwitcher.vue';
import VersionUpdateNotice from '@/components/layout/VersionUpdateNotice.vue';
import { useSessionStore } from '@/stores/useSessionStore.js';
import { useI18n } from '@/i18n/index.js';
import { isDesktopApp } from '@/utils/desktop.js';
import { buildPanelPath } from '@/utils/panel-path.js';

const props = withDefaults(
  defineProps<{
    isLoggedIn?: boolean;
    showExplore?: boolean;
    showLoginButton?: boolean;
    roundedClass?: string;
    withFocusRing?: boolean;
    showDivider?: boolean;
    hideExternalRepo?: boolean;
  }>(),
  {
    isLoggedIn: false,
    showExplore: false,
    showLoginButton: true,
    roundedClass: 'mihub-radius-md',
    withFocusRing: false,
    showDivider: false,
    hideExternalRepo: false,
  },
);

const emit = defineEmits<{
  logout: [];
}>();
const route = useRoute();
const sessionStore = useSessionStore();
const { t } = useI18n();
const isDesktop = isDesktopApp();
const showLogoutAction = computed(() => props.isLoggedIn && !isDesktop);
const showActionDivider = computed(() => props.showDivider && (showLogoutAction.value || !props.isLoggedIn));
const showPublicFeedback = computed(
  () => !props.isLoggedIn && sessionStore.publicConfig?.enablePublicPage !== false && route.name === 'Home',
);
const canShowExplore = computed(() => props.showExplore);
const isExploreActive = computed(() => route.path === '/');
const logsPath = computed(() => buildPanelPath('/logs'));
const analyticsPath = computed(() => buildPanelPath('/analytics'));
const isLogsActive = computed(() => route.path === logsPath.value || route.path.startsWith(`${logsPath.value}/`));
const isAnalyticsActive = computed(
  () => route.path === analyticsPath.value || route.path.startsWith(`${analyticsPath.value}/`),
);
const analyticsBtnClass = computed(() => {
  if (isAnalyticsActive.value) {
    const base = ['nav-action-btn', props.roundedClass, 'nav-action-btn-active'];
    if (props.withFocusRing) base.push('nav-action-focus');
    return base;
  }
  return buildBtnClass('neutral');
});
const exploreBtnClass = computed(() => {
  if (isExploreActive.value) {
    const base = ['nav-action-btn', props.roundedClass, 'nav-action-btn-active'];
    if (props.withFocusRing) base.push('nav-action-focus');
    return base;
  }
  return buildBtnClass('neutral');
});
const logsBtnClass = computed(() => {
  if (isLogsActive.value) {
    const base = ['nav-action-btn', props.roundedClass, 'nav-action-btn-active'];
    if (props.withFocusRing) base.push('nav-action-focus');
    return base;
  }
  return buildBtnClass('neutral');
});

function handlePublicFeedback(): void {
  if (typeof window !== 'undefined') {
    window.dispatchEvent(new CustomEvent('open-guestbook'));
  }
}

function buildBtnClass(type: 'neutral' | 'danger'): string[] {
  const base = ['nav-action-btn', props.roundedClass];

  if (type === 'danger') {
    base.push('nav-action-btn-danger');
    if (props.withFocusRing) base.push('nav-action-focus-danger');
  } else {
    base.push('nav-action-btn-neutral');
    if (props.withFocusRing) base.push('nav-action-focus');
  }

  return base;
}
</script>

<template>
  <div class="flex items-center gap-0.5 sm:gap-1.5">
    <router-link
      v-if="canShowExplore"
      :aria-label="t('nav.explore')"
      :class="exploreBtnClass"
      :title="t('nav.explore')"
      to="/"
    >
      <Compass class="h-4 w-4" />
    </router-link>

    <button
      v-if="showPublicFeedback"
      :aria-label="t('nav.feedback')"
      :class="buildBtnClass('neutral')"
      :title="t('nav.feedback')"
      @click="handlePublicFeedback"
    >
      <MessageSquare class="h-4 w-4" />
    </button>

    <router-link
      v-if="isLoggedIn"
      :aria-label="t('nav.analytics')"
      :class="analyticsBtnClass"
      :title="t('nav.analytics')"
      :to="analyticsPath"
      data-testid="nav-analytics-btn"
    >
      <BarChart3 class="h-4 w-4" />
    </router-link>

    <router-link
      v-if="isLoggedIn"
      :aria-label="t('nav.logs')"
      :class="logsBtnClass"
      :title="t('nav.logs')"
      :to="logsPath"
      data-testid="nav-logs-btn"
    >
      <ScrollText class="h-4 w-4" />
    </router-link>

    <VersionUpdateNotice v-if="isLoggedIn" :rounded-class="roundedClass" :with-focus-ring="withFocusRing" />

    <LanguageSwitcher />

    <ThemeToggle />

    <div v-if="showActionDivider" class="h-4 w-px bg-line mx-0.5"></div>

    <template v-if="isLoggedIn">
      <button
        v-if="showLogoutAction"
        :aria-label="t('actions.logout')"
        :class="buildBtnClass('danger')"
        :title="t('actions.logout')"
        @click="emit('logout')"
      >
        <LogOut class="h-4 w-4" />
      </button>
    </template>

    <template v-else>
      <ExternalRepoButton v-if="!hideExternalRepo" :class-name="buildBtnClass('neutral')" />

      <LoginEntryButton v-if="showLoginButton" />
    </template>
  </div>
</template>
