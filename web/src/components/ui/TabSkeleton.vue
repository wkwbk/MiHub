<script lang="ts">
const SKELETON_REVEAL_DELAY_MS = 200;
const SKELETON_FADE_DURATION_MS = 180;
const SKELETON_HANDOFF_WINDOW_MS = 80;

let activeSkeletonCount = 0;
let sequenceStartedAt = 0;
let lastUnmountedAt = 0;

export function resetTabSkeletonRevealState(): void {
  activeSkeletonCount = 0;
  sequenceStartedAt = 0;
  lastUnmountedAt = 0;
}
</script>

<script lang="ts" setup>
import { onUnmounted } from 'vue';
import { Skeleton } from '@/components/ui/skeleton/index.js';
import type { TabSkeletonVariant } from '@/utils/async-panel.js';

const props = withDefaults(
  defineProps<{
    variant?: TabSkeletonVariant;
    columns?: 2 | 3;
    filterRows?: 1 | 2;
    showSubbar?: boolean;
    showToolbar?: boolean;
    label?: string;
    immediate?: boolean;
  }>(),
  {
    variant: 'cards',
    columns: 2,
    filterRows: 1,
    showSubbar: true,
    showToolbar: true,
    label: '',
    immediate: false,
  },
);

let useDelayedReveal = false;
let revealDelayMs = 0;

if (!props.immediate) {
  const now = Date.now();
  if (activeSkeletonCount === 0 && (lastUnmountedAt === 0 || now - lastUnmountedAt > SKELETON_HANDOFF_WINDOW_MS)) {
    sequenceStartedAt = now;
  }
  activeSkeletonCount += 1;

  const elapsed = Math.max(0, now - sequenceStartedAt);
  if (elapsed >= SKELETON_REVEAL_DELAY_MS + SKELETON_FADE_DURATION_MS) {
    useDelayedReveal = false;
  } else {
    useDelayedReveal = true;
    revealDelayMs = SKELETON_REVEAL_DELAY_MS - elapsed;
  }

  onUnmounted(() => {
    activeSkeletonCount = Math.max(0, activeSkeletonCount - 1);
    if (activeSkeletonCount === 0) {
      lastUnmountedAt = Date.now();
    }
  });
}
</script>

<template>
  <div
    :class="['w-full', { 'tab-skeleton-delayed': useDelayedReveal }]"
    :data-skeleton-variant="variant"
    :style="useDelayedReveal ? { '--tab-skeleton-delay': `${revealDelayMs}ms` } : undefined"
    aria-live="polite"
    role="status"
  >
    <p v-if="label" class="sr-only">{{ label }}</p>

    <!-- 1. Overview (Dashboard overview & host detail) -->
    <div v-if="variant === 'overview'" class="space-y-4">
      <div class="bezel-card">
        <div class="bezel-card-inner p-4 sm:p-5 flex flex-col lg:flex-row lg:items-center justify-between gap-4">
          <div class="min-w-0">
            <div class="flex items-center gap-2.5">
              <Skeleton class="h-7 sm:h-8 w-40" />
              <Skeleton class="h-6 w-20 rounded-md" />
            </div>
            <Skeleton class="mt-2 h-4 sm:h-5 w-72 max-w-full" />
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <Skeleton class="h-9 w-24 rounded-md" />
            <Skeleton class="h-9 w-24 rounded-md" />
          </div>
        </div>
      </div>

      <div class="grid grid-cols-2 md:grid-cols-4 gap-3 sm:gap-4">
        <div v-for="i in 4" :key="i" class="bezel-card">
          <div class="bezel-card-inner p-3.5 sm:p-4 space-y-3">
            <Skeleton class="h-3 w-1/2" />
            <Skeleton class="h-7 w-3/4" />
          </div>
          <div class="bezel-card-tray">
            <Skeleton class="h-2.5 w-2/3" />
          </div>
        </div>
      </div>

      <div class="space-y-3">
        <div v-for="i in 4" :key="i" class="bezel-card">
          <div class="bezel-card-inner p-4">
            <Skeleton class="h-8 w-full rounded-md" />
          </div>
        </div>
      </div>
    </div>

    <!-- 2. Analytics (Dashboard analytics full page) -->
    <div v-else-if="variant === 'analytics'" class="space-y-4">
      <div class="bezel-card">
        <div class="bezel-card-inner p-4 sm:p-5 flex flex-col lg:flex-row lg:items-center justify-between gap-4">
          <div class="min-w-0">
            <div class="flex items-center gap-2.5">
              <Skeleton class="h-7 sm:h-8 w-36" />
              <Skeleton class="h-6 w-20 rounded-md" />
            </div>
            <Skeleton class="mt-2 h-4 sm:h-5 w-72 max-w-full" />
          </div>
          <div class="flex items-center gap-2">
            <Skeleton class="h-8 w-24 rounded-md" />
            <Skeleton class="h-8 w-20 rounded-md" />
            <Skeleton class="h-8 w-20 rounded-md" />
          </div>
        </div>
        <div class="bezel-card-filter-tray sm:flex-row sm:flex-wrap sm:items-center">
          <Skeleton class="h-8 w-full sm:w-52 rounded-md" />
          <Skeleton class="h-8 w-full sm:w-56 rounded-md" />
          <Skeleton class="h-8 w-full sm:w-36 rounded-md" />
          <Skeleton class="h-8 w-full sm:w-40 rounded-md" />
        </div>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-3 sm:gap-4">
        <div v-for="i in 5" :key="i" class="bezel-card">
          <div class="bezel-card-inner p-3.5 sm:p-4 space-y-3">
            <div class="flex items-center justify-between gap-2">
              <Skeleton class="h-3.5 w-20" />
              <Skeleton class="h-4 w-4 rounded-sm" />
            </div>
            <Skeleton class="h-7 w-24" />
          </div>
          <div class="bezel-card-tray">
            <Skeleton class="h-3 w-28" />
          </div>
        </div>
      </div>

      <div class="grid grid-cols-1 lg:grid-cols-12 gap-4">
        <div class="lg:col-span-7 xl:col-span-8 bezel-card">
          <div class="bezel-card-tray-top">
            <Skeleton class="h-4 w-32" />
          </div>
          <div class="bezel-card-inner overflow-hidden">
            <Skeleton class="h-80 sm:h-96 w-full rounded-none" />
          </div>
        </div>
        <div class="lg:col-span-5 xl:col-span-4 space-y-4">
          <div class="bezel-card">
            <div class="bezel-card-tray-top">
              <Skeleton class="h-4 w-28" />
            </div>
            <div class="bezel-card-inner p-4">
              <Skeleton class="h-44 w-full rounded-md" />
            </div>
          </div>
          <div class="bezel-card">
            <div class="bezel-card-tray-top">
              <Skeleton class="h-4 w-28" />
            </div>
            <div class="bezel-card-inner p-3.5 space-y-2">
              <Skeleton v-for="r in 3" :key="r" class="h-8 w-full rounded-md" />
            </div>
          </div>
        </div>
      </div>

      <div class="grid grid-cols-1 lg:grid-cols-3 gap-4">
        <div v-for="c in 3" :key="c" class="bezel-card">
          <div class="bezel-card-tray-top">
            <Skeleton class="h-4 w-28" />
          </div>
          <div class="bezel-card-inner p-4 space-y-2.5">
            <Skeleton v-for="r in 4" :key="r" class="h-6 w-full rounded-md" />
          </div>
        </div>
      </div>
    </div>

    <!-- 3. Logs (full logs page skeleton) -->
    <div v-else-if="variant === 'logs'" class="space-y-4">
      <div v-if="showSubbar" class="bezel-card">
        <div class="bezel-card-inner flex items-center justify-between gap-2 p-2">
          <div class="flex items-center gap-1.5">
            <Skeleton v-for="t in 4" :key="t" class="h-7 w-24 rounded-md" />
          </div>
          <Skeleton class="h-7 w-28 rounded-md" />
        </div>
      </div>
      <div v-if="showToolbar" class="bezel-card">
        <div class="bezel-card-inner p-3.5 flex flex-wrap items-center justify-between gap-2">
          <Skeleton class="h-8 w-64 max-w-full rounded-md" />
          <div class="flex items-center gap-2">
            <Skeleton class="h-8 w-24 rounded-md" />
            <Skeleton class="h-8 w-20 rounded-md" />
          </div>
        </div>
      </div>
      <div class="bezel-card overflow-hidden">
        <div class="bezel-card-inner divide-y divide-line-subtle">
          <div v-for="r in 6" :key="r" class="px-4 py-3 flex items-center justify-between gap-3">
            <div class="flex items-center gap-2.5 flex-1 min-w-0">
              <Skeleton class="h-4 w-12 rounded-sm shrink-0" />
              <Skeleton class="h-3.5 w-32 shrink-0" />
              <Skeleton class="h-3.5 w-full max-w-md" />
            </div>
            <Skeleton class="h-3.5 w-16 shrink-0" />
          </div>
        </div>
      </div>
    </div>

    <!-- 4. Cards (2-col or 3-col resource cards page) -->
    <div v-else-if="variant === 'cards'" class="space-y-4">
      <div class="bezel-card">
        <div class="bezel-card-inner p-3.5 sm:p-4 flex flex-col lg:flex-row lg:items-center lg:justify-between gap-4">
          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-2.5">
              <Skeleton class="h-7 w-32" />
              <Skeleton class="h-5 w-10 rounded-sm" />
            </div>
            <Skeleton class="mt-1 h-4 w-72 max-w-full" />
          </div>
          <div class="flex items-center gap-2 shrink-0">
            <Skeleton class="h-8 w-24 rounded-md" />
            <Skeleton class="h-8 w-20 rounded-md" />
            <Skeleton class="h-8 w-8 rounded-md" />
          </div>
        </div>
        <div class="bezel-card-filter-tray">
          <Skeleton class="h-8 w-full rounded-md" />
          <div v-for="row in filterRows" :key="row" class="flex flex-wrap items-center gap-1.5">
            <Skeleton v-for="chip in row === 1 ? 6 : 8" :key="chip" class="h-6 w-16 rounded-md" />
          </div>
        </div>
      </div>

      <div
        :class="
          columns === 3
            ? 'grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4'
            : 'grid grid-cols-1 md:grid-cols-2 gap-4'
        "
      >
        <div v-for="i in columns === 3 ? 6 : 4" :key="i" class="bezel-card">
          <div class="bezel-card-inner p-3.5 sm:p-4 space-y-3">
            <div class="flex items-center justify-between gap-2">
              <Skeleton class="h-4 w-36" />
              <Skeleton class="h-5 w-14 rounded-sm" />
            </div>
            <div class="flex items-center gap-1.5">
              <Skeleton class="h-5 w-14 rounded-sm" />
              <Skeleton class="h-5 w-16 rounded-sm" />
              <Skeleton class="h-5 w-12 rounded-sm" />
            </div>
            <Skeleton class="h-3 w-full" />
            <Skeleton class="h-3 w-2/3" />
          </div>
          <div class="bezel-card-tray">
            <Skeleton class="h-3 w-24" />
            <Skeleton class="h-3 w-16" />
          </div>
        </div>
      </div>
    </div>

    <!-- 5. Table (toolbar + table card) -->
    <div v-else-if="variant === 'table'" class="space-y-4">
      <div v-if="showToolbar" class="bezel-card">
        <div class="bezel-card-inner p-3.5 sm:p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <Skeleton class="h-8 w-full sm:w-64 rounded-md" />
          <div class="flex items-center gap-2 shrink-0">
            <Skeleton class="h-8 w-24 rounded-md" />
            <Skeleton class="h-8 w-24 rounded-md" />
          </div>
        </div>
      </div>
      <div class="bezel-card overflow-hidden">
        <div class="bezel-card-inner overflow-hidden">
          <div class="border-b border-line bg-inset/60 px-3 py-2.5 flex items-center justify-between gap-4">
            <Skeleton v-for="h in 4" :key="h" class="h-3.5 w-20" />
          </div>
          <div class="divide-y divide-line-subtle">
            <div v-for="r in 5" :key="r" class="px-3 py-3 flex items-center justify-between gap-4">
              <div class="flex items-center gap-3 flex-1">
                <Skeleton class="h-4 w-32" />
                <Skeleton class="h-5 w-16 rounded-sm" />
                <Skeleton class="h-3.5 w-40 hidden sm:block" />
              </div>
              <div class="flex items-center gap-2 shrink-0">
                <Skeleton class="h-5 w-9 rounded-full" />
                <Skeleton class="h-7 w-7 rounded-md" />
                <Skeleton class="h-7 w-7 rounded-md" />
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- 6. Settings (stacked form cards) -->
    <div v-else-if="variant === 'settings'" class="space-y-4">
      <div v-for="s in 3" :key="s" class="bezel-card">
        <div class="bezel-card-inner p-4 sm:p-5 space-y-4">
          <div class="space-y-1.5">
            <Skeleton class="h-5 w-36" />
            <Skeleton class="h-3.5 w-72 max-w-full" />
          </div>
          <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
            <div v-for="f in 4" :key="f" class="space-y-2">
              <Skeleton class="h-3.5 w-24" />
              <Skeleton class="h-9 w-full rounded-md" />
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
