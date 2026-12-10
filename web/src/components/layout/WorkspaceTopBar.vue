<script lang="ts" setup>
import VersionUpdateNotice from '@/components/layout/VersionUpdateNotice.vue';
import { isDesktopApp } from '@/utils/desktop.js';

defineOptions({
  inheritAttrs: false,
});

defineProps<{
  actionsTestId?: string;
  stackActionsOnMobile?: boolean;
}>();

const isDesktop = isDesktopApp();
</script>

<template>
  <header
    v-bind="$attrs"
    :class="isDesktop ? 'top-0' : 'top-(--chrome-nav-height)'"
    class="app-chrome-bar sticky z-20 w-full will-change-transform"
  >
    <div
      :class="stackActionsOnMobile ? 'gap-y-0 md:gap-y-2' : 'gap-y-2'"
      class="app-page-container flex flex-wrap items-center justify-between gap-x-1.5 sm:gap-x-4 pt-1"
    >
      <slot></slot>
      <div
        v-if="$slots.actions"
        :class="
          stackActionsOnMobile
            ? 'w-full md:w-auto justify-between md:justify-end border-t border-line/60 md:border-t-0'
            : ''
        "
        :data-testid="actionsTestId"
        class="flex items-center gap-2 shrink-0 py-1.5"
      >
        <slot name="actions"></slot>
      </div>
    </div>
  </header>
  <VersionUpdateNotice />
</template>
