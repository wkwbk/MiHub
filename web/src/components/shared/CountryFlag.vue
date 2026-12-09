<script lang="ts" setup>
import { computed } from 'vue';
import { countryCodeToFlagEmoji } from '@/utils/country-flag.js';

const props = withDefaults(
  defineProps<{
    code?: string | null;
    title?: string;
    size?: 'xs' | 'sm';
    decorative?: boolean;
  }>(),
  {
    code: '',
    title: '',
    size: 'sm',
    decorative: false,
  },
);

const SIZE_CLASSES: Record<'xs' | 'sm', string> = {
  xs: 'text-xs',
  sm: 'text-sm',
};

const flagEmoji = computed(() => countryCodeToFlagEmoji(props.code, '🌐'));
const sizeClass = computed(() => SIZE_CLASSES[props.size] || SIZE_CLASSES.sm);
const accessibleLabel = computed(() => {
  const explicit = (props.title || '').trim();
  if (explicit) return explicit;
  return (props.code || '').trim().toUpperCase() || 'AUTO';
});
</script>

<template>
  <span
    :aria-hidden="decorative ? 'true' : undefined"
    :aria-label="decorative ? undefined : accessibleLabel"
    :class="[sizeClass, 'inline-flex items-center justify-center leading-none shrink-0 select-none']"
    :role="decorative ? undefined : 'img'"
    :title="decorative ? undefined : accessibleLabel"
    data-testid="country-flag"
    >{{ flagEmoji }}</span
  >
</template>
