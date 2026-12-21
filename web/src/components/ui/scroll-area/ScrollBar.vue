<script lang="ts" setup>
import type { ScrollAreaScrollbarProps } from 'reka-ui';
import { ScrollAreaScrollbar, ScrollAreaThumb } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { computed } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cn } from '@/lib/cn.js';

defineOptions({
  inheritAttrs: false,
});

const props = withDefaults(
  defineProps<
    ScrollAreaScrollbarProps & {
      class?: HTMLAttributes['class'];
      inset?: boolean;
    }
  >(),
  {
    orientation: 'vertical',
    inset: true,
    class: undefined,
  },
);

const delegatedProps = reactiveOmit(props, 'class', 'inset');

const isVertical = computed(() => props.orientation !== 'horizontal');
</script>

<template>
  <ScrollAreaScrollbar
    :class="
      cn(
        'flex touch-none select-none transition-opacity duration-200 z-20 data-[state=visible]:opacity-100 data-[state=hidden]:opacity-0',
        isVertical ? 'h-full w-2.5 p-0.5' : 'w-full h-2.5 flex-col p-0.5',
        inset && (isVertical ? 'py-2' : 'px-2'),
        props.class,
      )
    "
    data-slot="scroll-area-scrollbar"
    v-bind="{ ...$attrs, ...delegatedProps }"
  >
    <ScrollAreaThumb
      class="relative flex-1 rounded-full bg-(--scrollbar-thumb) transition-colors duration-150 hover:bg-(--scrollbar-thumb-hover) active:bg-(--scrollbar-thumb-active)"
      data-slot="scroll-area-thumb"
    />
  </ScrollAreaScrollbar>
</template>
