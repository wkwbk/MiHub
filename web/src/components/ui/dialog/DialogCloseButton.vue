<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import { X } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { cn } from '@/lib/cn.js';

const props = defineProps<{
  ariaLabel?: string;
  class?: HTMLAttributes['class'];
}>();

const { t } = useI18n();
</script>

<template>
  <button
    :aria-label="props.ariaLabel || t('common.close')"
    :class="
      cn(
        'flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line hover:bg-hover hover:text-fg',
        props.class,
      )
    "
    type="button"
  >
    <X class="h-4 w-4" />
  </button>
</template>
