<script lang="ts" setup>
import SettingHelpTip from './SettingHelpTip.vue';

withDefaults(
  defineProps<{
    title: string;
    description?: string;
    noMargin?: boolean;
    danger?: boolean;
    flush?: boolean;
  }>(),
  {
    description: '',
    noMargin: false,
    danger: false,
    flush: false,
  },
);
</script>

<template>
  <section :class="danger ? 'bezel-card-danger' : ''" class="bezel-card">
    <div
      :class="
        noMargin
          ? 'bezel-card-inner p-3.5 sm:p-4 flex flex-wrap items-center justify-between gap-x-3 gap-y-2'
          : 'bezel-card-tray-top flex-wrap gap-x-3 gap-y-2'
      "
    >
      <div class="flex items-center gap-1.5 min-w-0">
        <span v-if="$slots.icon" class="text-fg-muted shrink-0 flex items-center mr-0.5">
          <slot name="icon" />
        </span>
        <h3 class="text-sm font-semibold text-fg">{{ title }}</h3>
        <SettingHelpTip v-if="description" :content="description" />
      </div>
      <div v-if="$slots.actions" class="shrink-0 max-w-full flex flex-wrap items-center gap-2">
        <slot name="actions" />
      </div>
    </div>
    <div :class="noMargin ? '' : flush ? 'bezel-card-inner overflow-hidden' : 'bezel-card-inner p-3.5 sm:p-4'">
      <slot />
    </div>
  </section>
</template>
