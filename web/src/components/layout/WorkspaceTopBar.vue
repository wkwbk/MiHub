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
    :class="[
      isDesktop
        ? 'top-0 -mx-6 -mt-5 px-6 pt-1'
        : 'top-14 -mx-4 sm:-mx-6 lg:-mx-8 px-4 sm:px-6 lg:px-8',
      stackActionsOnMobile ? 'gap-y-0 md:gap-y-2' : 'gap-y-2',
    ]"
    class="sticky z-20 flex flex-wrap items-center justify-between gap-x-1.5 sm:gap-x-4 border-b border-line bg-canvas/95 backdrop-blur-sm"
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
  </header>
</template>
