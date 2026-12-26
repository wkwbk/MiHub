<script lang="ts" setup>
withDefaults(
  defineProps<{
    isNavigating?: boolean;
    progress?: number;
    isFadingOut?: boolean;
  }>(),
  {
    isNavigating: false,
    progress: 0,
    isFadingOut: false,
  },
);
</script>

<template>
  <div v-if="isNavigating" aria-hidden="true" class="fixed top-0 left-0 right-0 z-100 h-0.5 pointer-events-none">
    <div
      :class="isFadingOut ? 'opacity-0' : 'opacity-100'"
      :style="{ width: `${progress}%` }"
      class="h-full bg-accent transition-[width,opacity] duration-150 ease-out"
    ></div>
  </div>
</template>
