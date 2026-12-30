<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { cn } from '@/lib/cn.js';

const props = withDefaults(
  defineProps<{
    label: string;
    forId?: string;
    required?: boolean;
    help?: string;
    hint?: string;
    error?: string;
    class?: HTMLAttributes['class'];
  }>(),
  {
    forId: undefined,
    required: false,
    help: undefined,
    hint: undefined,
    error: undefined,
    class: undefined,
  },
);
</script>

<template>
  <div :class="cn('flex flex-col min-w-0 sm:col-span-6', props.class)">
    <div class="mb-1.5 flex min-h-4.5 items-center justify-between gap-2">
      <div class="flex min-w-0 items-center gap-1">
        <label :for="forId" class="truncate text-xs font-medium text-fg-muted">
          {{ label }}<span v-if="required" class="ml-0.5 text-status-danger">*</span>
        </label>
        <SettingHelpTip v-if="help" :content="help" />
      </div>
      <div v-if="$slots['label-extra'] || hint" class="flex shrink-0 items-center gap-1.5 text-[11px] text-fg-subtle">
        <slot name="label-extra">
          <span>{{ hint }}</span>
        </slot>
      </div>
    </div>

    <slot />

    <p v-if="error" class="mt-1 text-[11px] leading-relaxed text-status-danger">
      {{ error }}
    </p>
  </div>
</template>
