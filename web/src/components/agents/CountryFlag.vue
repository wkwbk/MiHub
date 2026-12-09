<script lang="ts" setup>
import { computed } from 'vue';
import { countryCodeToFlag } from './constants.js';

const props = defineProps<{
  code?: string;
}>();

const displayCode = computed(() => (props.code || '').trim().toUpperCase() || 'AUTO');
const flagEmoji = computed(() => countryCodeToFlag(props.code));
</script>

<template>
  <span
    :aria-label="displayCode"
    :title="displayCode"
    class="inline-flex items-center justify-center text-sm leading-none shrink-0 select-none"
    data-testid="country-flag"
    role="img"
    >{{ flagEmoji }}</span
  >
</template>
