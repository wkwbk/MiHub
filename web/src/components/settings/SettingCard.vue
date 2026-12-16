<script lang="ts" setup>
import SettingHelpTip from './SettingHelpTip.vue';

withDefaults(
  defineProps<{
    title: string;
    description?: string;
    noMargin?: boolean;
    danger?: boolean;
  }>(),
  {
    description: '',
    noMargin: false,
    danger: false,
  },
);
</script>

<template>
  <section
    :class="danger ? 'border-status-danger-border' : 'border-line'"
    class="rounded-lg border bg-surface card-shadow p-4 sm:p-6"
  >
    <div :class="noMargin ? 'mb-0' : 'mb-4'" class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
      <div class="flex items-center gap-1.5 min-w-0">
        <span v-if="$slots.icon" class="text-fg-muted shrink-0 flex items-center mr-0.5">
          <slot name="icon" />
        </span>
        <h3 class="text-sm font-semibold text-fg">{{ title }}</h3>
        <SettingHelpTip v-if="description" :content="description" />
      </div>
      <div v-if="$slots.actions" class="shrink-0 flex flex-wrap items-center gap-2 sm:self-start">
        <slot name="actions" />
      </div>
    </div>
    <slot />
  </section>
</template>
