<script lang="ts" setup>
import { computed, h, watchEffect } from 'vue';
import { useSessionStore } from '@/stores/useSessionStore.js';
import { storeToRefs } from 'pinia';
import { useRoute } from 'vue-router';
import { defineAsyncPanel } from '@/utils/async-panel.js';

const PublicProfilesView = defineAsyncPanel(() => import('@/views/PublicProfilesView.vue'));

// 等待会话与公开配置加载完成时的占位组件（必须使用 render 函数而非运行时模板字符串，避免严格 CSP 报错）。
// 见 tests/unit/runtime-compiler-csp.test.js
const LoadingPlaceholder = { render: () => h('div') };

const sessionStore = useSessionStore();
const { sessionState, publicConfig, isLoggingOut } = storeToRefs(sessionStore);
const route = useRoute();

const isPublicClosedForGuest = computed(
  () =>
    !isLoggingOut.value &&
    sessionState.value === 'loggedOut' &&
    publicConfig.value &&
    !publicConfig.value.enablePublicPage,
);

// 公开页关闭且未登录时，交给服务端统一访问控制返回真实 404 或 302 跳转（避免前端再维护第二套 404）
watchEffect(() => {
  if (isPublicClosedForGuest.value && typeof window !== 'undefined') {
    window.location.replace(route.fullPath || '/');
  }
});

const currentView = computed(() => {
  // 等待会话与公开配置加载完成，避免公开页关闭时短暂闪现
  if (sessionState.value === 'loading' || isPublicClosedForGuest.value) {
    return LoadingPlaceholder;
  }

  // 根路径 / 始终作为公开页（已登录管理员可随时预览，未登录仅在公开页开启时到达此处）
  return PublicProfilesView;
});
</script>

<template>
  <component :is="currentView" />
</template>
