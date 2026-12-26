<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import { cn } from '@/lib/cn.js';

defineOptions({
  inheritAttrs: false,
});

defineProps<{
  title: string;
  subtitle?: string;
  actionsClass?: HTMLAttributes['class'];
  actionsTestId?: string;
}>();
</script>

<template>
  <div v-bind="$attrs" class="bezel-card min-w-0">
    <div class="bezel-card-inner p-3.5 sm:p-4">
      <div class="flex min-w-0 flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
        <div class="min-w-0 flex-1">
          <div class="flex min-w-0 flex-wrap items-center gap-2.5">
            <h2 class="text-lg font-semibold text-fg">
              {{ title }}
            </h2>
            <slot name="meta" />
          </div>
          <p v-if="subtitle" :title="subtitle" class="mt-1 truncate text-xs text-fg-muted">
            {{ subtitle }}
          </p>
        </div>
        <div
          v-if="$slots.actions"
          :class="cn('flex flex-wrap items-center justify-end gap-2 sm:w-auto lg:shrink-0', actionsClass)"
          :data-testid="actionsTestId"
        >
          <slot name="actions" />
        </div>
      </div>
    </div>
    <slot name="tray" />
  </div>
</template>
