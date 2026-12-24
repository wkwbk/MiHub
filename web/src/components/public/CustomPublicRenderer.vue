<script lang="ts" setup>
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import type { CustomPageConfig, HeroConfig, PublicProfileItem } from '@/core/types.js';
import { useRoute } from 'vue-router';
import { Moon, Sun } from '@lucide/vue';
import { useThemeStore } from '@/stores/useThemeStore.js';
import { parseCustomPageSource, renderCustomPageHtml, sanitizeCustomPageCss } from '@/utils/custom-page-source.js';
import { useI18n } from '@/i18n/index.js';
import { APP_VERSION } from '@/stores/useVersionStore.js';

const route = useRoute();
const themeStore = useThemeStore();
const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    content?: string;
    css?: string;
    config?: {
      customPage?: Partial<CustomPageConfig>;
      hero?: Partial<HeroConfig>;
      [key: string]: unknown;
    };
    profiles?: PublicProfileItem[];
  }>(),
  {
    content: '',
    css: '',
    config: () => ({}),
    profiles: () => [],
  },
);

const styleId = 'custom-public-page-styles';
const disableTeleport = ref(false);
const isReady = ref(false);

const removeStyles = () => {
  if (typeof document === 'undefined') return;
  const styleEl = document.getElementById(styleId);
  if (styleEl) {
    styleEl.remove();
  }
};

// 处理占位符
// 我们将 {{placeholder}} 替换为 <div data-slot="placeholder"></div>
// 然后在模板中使用 Teleport 将真正的组件传送到这些位置
const parsedSource = computed(() => parseCustomPageSource(props.content, props.css));

const renderedHtml = computed(() => {
  const nodeCount = props.profiles.reduce((sum, p) => sum + (p.subscriptionCount || 0) + (p.manualNodeCount || 0), 0);
  const textVars = {
    version: APP_VERSION,
    title: props.config?.hero?.title1 || '',
    description: props.config?.hero?.description || '',
    profile_count: props.profiles.length,
    node_count: nodeCount,
  };

  return renderCustomPageHtml(parsedSource.value.html || '', textVars);
});

// 用于检测占位符是否在 HTML 中的辅助函数
const hasSlot = (name: string) => {
  return renderedHtml.value.includes(`data-slot="${name}"`);
};

// 监听内容变化，确保 DOM 更新后才开启 Teleport
watch(
  renderedHtml,
  async () => {
    isReady.value = false;
    await nextTick();
    isReady.value = true;
  },
  { immediate: true },
);

const injectStyles = () => {
  if (typeof document === 'undefined') return;
  let styleEl = document.getElementById(styleId);
  if (!styleEl) {
    styleEl = document.createElement('style');
    styleEl.id = styleId;
    document.head.appendChild(styleEl);
  }
  styleEl.textContent = sanitizeCustomPageCss(parsedSource.value.css);
};

onMounted(() => {
  injectStyles();
});
watch(() => parsedSource.value.css, injectStyles);
onUnmounted(() => {
  disableTeleport.value = true;
  isReady.value = false;
  removeStyles();
});

// 监听路由变化，在切走前提前关闭 Teleport，防止 Vue 在销毁 DOM 时因找不到目标节点而报错
watch(
  () => route.path,
  (newPath, oldPath) => {
    if (oldPath && newPath !== oldPath) {
      isReady.value = false;
      disableTeleport.value = true;
    }
  },
);
</script>

<template>
  <div class="custom-public-renderer">
    <!-- 渲染用户 HTML -->
    <div class="custom-html-container" v-html="renderedHtml"></div>

    <!-- 使用 Teleport 将原始组件插槽传送到对应的占位符 div 中 -->
    <!-- 仅在 isReady 为 true 时挂载，确保 data-slot 节点已存在于 DOM -->
    <template v-if="isReady">
      <Teleport v-if="hasSlot('profiles')" :disabled="disableTeleport" to='[data-slot="profiles"]'>
        <slot name="profiles"></slot>
      </Teleport>

      <Teleport v-if="hasSlot('announcements')" :disabled="disableTeleport" to='[data-slot="announcements"]'>
        <slot name="announcements"></slot>
      </Teleport>

      <Teleport v-if="hasSlot('hero')" :disabled="disableTeleport" to='[data-slot="hero"]'>
        <slot name="hero"></slot>
      </Teleport>

      <Teleport v-if="hasSlot('guestbook')" :disabled="disableTeleport" to='[data-slot="guestbook"]'>
        <slot name="guestbook"></slot>
      </Teleport>

      <Teleport v-if="hasSlot('theme_toggle')" :disabled="disableTeleport" to='[data-slot="theme_toggle"]'>
        <button
          :aria-label="themeStore.theme === 'dark' ? t('common.switchToLight') : t('common.switchToDark')"
          :title="themeStore.theme === 'dark' ? t('common.switchToLight') : t('common.switchToDark')"
          class="theme-toggle-btn p-2 rounded-md border border-line bg-surface shadow-none transition-colors hover:bg-hover text-fg"
          @click="() => themeStore.toggleTheme({ instant: true })"
        >
          <Sun v-if="themeStore.theme === 'dark'" class="w-4 h-4" />
          <Moon v-else class="w-4 h-4" />
        </button>
      </Teleport>
    </template>
  </div>
</template>

<style>
/* 允许用户的 HTML 撑开容器 */
.custom-public-renderer {
  width: 100%;
  min-height: 100dvh;
}

.custom-html-container {
  width: 100%;
  min-height: inherit;
}

/* 空插槽不占高度，避免禁用公告或留言板时留出空白间距 */
[data-slot]:empty {
  min-height: 0;
}
</style>
