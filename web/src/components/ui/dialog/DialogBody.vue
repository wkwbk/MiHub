<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import { computed, ref } from 'vue';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';
import { cn } from '@/lib/cn.js';

defineOptions({
  inheritAttrs: false,
});

const props = withDefaults(
  defineProps<{
    class?: HTMLAttributes['class'];
    viewportClass?: HTMLAttributes['class'];
    horizontal?: boolean;
    flush?: boolean;
  }>(),
  {
    class: undefined,
    viewportClass: undefined,
    horizontal: false,
    flush: false,
  },
);

const scrollAreaRef = ref<InstanceType<typeof ScrollArea> | null>(null);

const viewport = computed<HTMLElement | null>(() => scrollAreaRef.value?.viewport ?? null);

function scrollTo(options?: ScrollToOptions | number, y?: number): void {
  scrollAreaRef.value?.scrollTo(options as ScrollToOptions, y);
}

function scrollTop(): void {
  scrollAreaRef.value?.scrollTop();
}

defineExpose({
  viewport,
  scrollTo,
  scrollTop,
});
</script>

<template>
  <ScrollArea
    ref="scrollAreaRef"
    :content-class="cn(props.flush ? 'p-0' : 'px-4 py-4 sm:px-6 sm:py-5', props.class)"
    :horizontal="horizontal"
    :viewport-class="viewportClass"
    class="modal-scrollbar grow min-h-0"
    v-bind="$attrs"
  >
    <slot />
  </ScrollArea>
</template>
