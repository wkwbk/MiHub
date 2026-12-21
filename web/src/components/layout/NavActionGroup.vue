<script lang="ts" setup>
import { computed } from 'vue';
import { useRoute } from 'vue-router';
import { Compass, LogOut, MessageSquare } from '@lucide/vue';
import ThemeToggle from '@/components/layout/ThemeToggle.vue';
import ThemeCustomizer from '@/components/layout/ThemeCustomizer.vue';
import LoginEntryButton from '@/components/layout/LoginEntryButton.vue';
import ExternalRepoButton from '@/components/layout/ExternalRepoButton.vue';
import LanguageSwitcher from '@/components/layout/LanguageSwitcher.vue';
import VersionUpdateNotice from '@/components/layout/VersionUpdateNotice.vue';
import { useSessionStore } from '@/stores/useSessionStore.js';
import { useI18n } from '@/i18n/index.js';
import { isDesktopApp } from '@/utils/desktop.js';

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
const exploreBtnClass = computed(() => {
  if (isExploreActive.value) {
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
  <div class="flex items-center gap-2">
    <div
      :class="isDesktop ? 'bezel-nav-track' : 'bezel-nav-track bezel-nav-track-mobile-plain'"
      class="inline-flex items-center gap-0.5"
    >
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

      <VersionUpdateNotice v-if="isLoggedIn" :rounded-class="roundedClass" :with-focus-ring="withFocusRing" />

      <LanguageSwitcher />

      <ThemeCustomizer :rounded-class="roundedClass" :with-focus-ring="withFocusRing" />

      <ThemeToggle />

      <div v-if="showActionDivider" class="h-3.5 w-px bg-line mx-0.5"></div>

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

      <ExternalRepoButton v-else-if="!hideExternalRepo" :class-name="buildBtnClass('neutral')" />
    </div>

    <LoginEntryButton v-if="!isLoggedIn && showLoginButton" />
  </div>
</template>
