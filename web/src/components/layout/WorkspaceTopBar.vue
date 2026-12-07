<script setup lang="ts">
import { isDesktopApp } from '@/utils/desktop.js';

defineProps<{
  actionsTestId?: string;
  stackActionsOnMobile?: boolean;
}>();

const isDesktop = isDesktopApp();
</script>

<template>
  <header
    :class="isDesktop ? 'top-0' : 'top-[var(--chrome-nav-height)]'"
    class="app-chrome-bar sticky z-20 w-full will-change-transform"
  >
    <div
      :class="stackActionsOnMobile ? 'gap-y-0 md:gap-y-2' : 'gap-y-2'"
      class="app-page-container flex flex-wrap items-center justify-between gap-x-1.5 sm:gap-x-4 pt-1"
    >
      <slot></slot>
      <div
        v-if="$slots.actions"
        :data-testid="actionsTestId"
        :class="
          stackActionsOnMobile
            ? 'w-full md:w-auto justify-between md:justify-end border-t border-line/60 md:border-t-0'
            : ''
        "
        class="flex items-center gap-2 shrink-0 py-1.5"
      >
        <slot name="actions"></slot>
      </div>
    </div>
  </header>
</template>
