<script lang="ts" setup>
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
    class="app-chrome-bar sticky z-20 w-full"
  >
    <div
      class="app-page-container flex flex-wrap items-center justify-between gap-x-1.5 sm:gap-x-4 gap-y-2 py-2"
    >
      <slot></slot>
      <div
        v-if="$slots.actions"
        :class="stackActionsOnMobile ? 'w-full md:w-auto justify-between md:justify-end' : ''"
        :data-testid="actionsTestId"
        class="flex items-center gap-2 shrink-0 py-0.5"
      >
        <slot name="actions"></slot>
      </div>
    </div>
  </header>
</template>
