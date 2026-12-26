<script lang="ts" setup>
import { computed } from 'vue';
import { useRoute } from 'vue-router';
import { storeToRefs } from 'pinia';
import { mainNavItems } from '@/constants/navigation.js';
import { prefetchRoute } from '@/router/index.js';
import { useI18n } from '@/i18n/index.js';
import { scrollPrimaryContainerToTop } from '@/utils/desktop.js';
import { useVersionStore, APP_VERSION } from '@/stores/useVersionStore.js';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';

const props = withDefaults(
  defineProps<{
    pendingPath?: string | null;
  }>(),
  {
    pendingPath: null,
  },
);

const route = useRoute();
const { t } = useI18n();
const versionStore = useVersionStore();
const { hasUpdate, latestRelease } = storeToRefs(versionStore);

const navItems = mainNavItems;
const currentVersion = APP_VERSION;
const isMac = computed(
  () => typeof navigator !== 'undefined' && /mac|iphone|ipad/i.test(navigator.platform || navigator.userAgent),
);

function isActive(path: string): boolean {
  const effectivePath = props.pendingPath || route.path;
  if (path === '/') return effectivePath === '/';
  return effectivePath === path || effectivePath.startsWith(`${path}/`);
}

function handleNavClick(event: MouseEvent, path: string): void {
  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0) {
    return;
  }
  if (props.pendingPath === path) {
    event.preventDefault();
    return;
  }
  if (!props.pendingPath && isActive(path)) {
    event.preventDefault();
    scrollPrimaryContainerToTop('smooth');
  }
}

function shortcutLabel(index: number): string {
  return `${isMac.value ? '⌘' : 'Ctrl+'}${index + 1}`;
}
</script>

<template>
  <aside
    :aria-label="t('nav.main')"
    class="desktop-sidebar w-52 shrink-0 h-full flex flex-col justify-between border-r border-line bg-canvas select-none"
  >
    <ScrollArea as="nav" class="flex-1 min-h-0" content-class="p-2.5 space-y-1">
      <router-link
        v-for="(item, index) in navItems"
        :key="item.path"
        :class="
          isActive(item.path)
            ? 'bg-active text-fg font-semibold border-transparent'
            : 'text-fg-muted border-transparent hover:text-fg hover:bg-hover'
        "
        :to="item.path"
        class="group flex items-center justify-between gap-2 px-2.5 h-8 rounded-md border text-sm font-medium transition-colors duration-150"
        @click="handleNavClick($event, item.path)"
        @focus="prefetchRoute(item.path)"
        @mouseenter="prefetchRoute(item.path)"
      >
        <span class="flex items-center gap-2.5 min-w-0">
          <component :is="item.icon" class="h-4 w-4 shrink-0" />
          <span class="truncate">{{ t(item.key) }}</span>
        </span>
        <span
          class="bezel-well px-1.5 py-0.5 text-[10px] font-mono leading-none text-fg-subtle opacity-0 group-hover:opacity-90 transition-opacity shrink-0"
        >
          {{ shortcutLabel(index) }}
        </span>
      </router-link>
    </ScrollArea>

    <div class="p-2.5 border-t border-line">
      <button
        :title="
          hasUpdate && latestRelease?.tag_name
            ? t('notices.updateAvailable', { version: latestRelease.tag_name })
            : `MiHub v${currentVersion}`
        "
        class="w-full flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-md text-xs font-mono text-fg-muted hover:text-fg hover:bg-hover transition-colors cursor-pointer"
        type="button"
        @click="versionStore.openModal"
      >
        <span class="flex items-center gap-2 min-w-0">
          <span v-if="hasUpdate" aria-hidden="true" class="h-2 w-2 rounded-full bg-amber-500 shrink-0"></span>
          <span class="truncate">v{{ currentVersion }}</span>
        </span>
        <span
          v-if="hasUpdate && latestRelease?.tag_name"
          class="text-[11px] text-amber-600 dark:text-amber-400 shrink-0"
        >
          {{ latestRelease.tag_name }}
        </span>
      </button>
    </div>
  </aside>
</template>
