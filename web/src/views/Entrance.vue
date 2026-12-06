<template>
  <div class="entrance-container">
    <component :is="activeComponent" v-bind="componentProps" />
  </div>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, markRaw, watchEffect } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useSessionStore } from '@/stores/useSessionStore.js';
import { resolveSafeLoginRedirect } from '@/utils/login-path.js';
import { DEFAULT_PANEL_BASE_PATH, getPanelBasePath, getPanelLoginPath } from '@/utils/panel-path.js';

const Login = defineAsyncComponent(() => import('@/views/LoginView.vue'));
const NotFound = defineAsyncComponent(() => import('@/views/NotFound.vue'));

const route = useRoute();
const router = useRouter();
const sessionStore = useSessionStore();

const cleanRoutePath = computed(() => route.path.replace(/\/+$/, '') || '/');

const isCustomPanelRootRedirect = computed(() => {
  if (sessionStore.sessionState !== 'loggedOut') return false;
  const config = sessionStore.publicConfig || {};
  const verifiedBase = sessionStore.verifiedPanelBasePath;
  return Boolean(config.hasCustomPanelPath && config.isLoginPath && verifiedBase && cleanRoutePath.value === verifiedBase);
});

const isMatchedLoginPath = computed(() => {
  if (sessionStore.sessionState === 'loading') return false;

  const config = sessionStore.publicConfig || {};
  if (config.hasCustomPanelPath) {
    const verifiedBase = sessionStore.verifiedPanelBasePath;
    if (!config.isLoginPath || !verifiedBase) return false;
    return cleanRoutePath.value === getPanelLoginPath(verifiedBase);
  }
  return cleanRoutePath.value === getPanelLoginPath(DEFAULT_PANEL_BASE_PATH);
});

watchEffect(() => {
  if (sessionStore.sessionState === 'loggedIn' && isMatchedLoginPath.value) {
    const fallback = sessionStore.panelBasePath || getPanelBasePath();
    const target = resolveSafeLoginRedirect(route.query.redirect, fallback, [
      route.path,
      getPanelLoginPath(fallback),
    ]);
    router.replace(target).catch(() => {});
    return;
  }
  if (isCustomPanelRootRedirect.value) {
    router.replace({ path: getPanelLoginPath(sessionStore.verifiedPanelBasePath), query: route.query }).catch(() => {});
  }
});

const activeComponent = computed(() => {
  if (sessionStore.sessionState === 'loading' || isCustomPanelRootRedirect.value) return null;
  if (isMatchedLoginPath.value) {
    return sessionStore.sessionState === 'loggedIn' ? null : markRaw(Login);
  }
  return markRaw(NotFound);
});

const componentProps = computed(() =>
  isMatchedLoginPath.value
    ? {
        login: sessionStore.login,
        showBackHome: sessionStore.publicConfig?.enablePublicPage !== false,
        turnstileConfig: sessionStore.publicConfig?.turnstile || null,
      }
    : {},
);
</script>

<style scoped>
.entrance-container {
  width: 100%;
  display: flex;
  justify-content: center;
  align-items: center;
}
</style>
