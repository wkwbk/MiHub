<script lang="ts" setup>
import type { ScrollAreaRootProps } from 'reka-ui';
import { ScrollAreaCorner, ScrollAreaRoot, ScrollAreaViewport, useForwardProps } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { computed, ref } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cn } from '@/lib/cn.js';
import ScrollBar from './ScrollBar.vue';

defineOptions({
  inheritAttrs: false,
});

const props = withDefaults(
  defineProps<
    ScrollAreaRootProps & {
      class?: HTMLAttributes['class'];
      viewportClass?: HTMLAttributes['class'];
      contentClass?: HTMLAttributes['class'];
      viewportTestId?: string;
      desktopScrollContainer?: boolean;
      horizontal?: boolean;
      inset?: boolean;
    }
  >(),
  {
    type: 'hover',
    scrollHideDelay: 500,
    class: undefined,
    viewportClass: undefined,
    contentClass: undefined,
    viewportTestId: undefined,
    desktopScrollContainer: false,
    horizontal: false,
    inset: true,
  },
);

const rootRef = ref<InstanceType<typeof ScrollAreaRoot> | null>(null);

const viewport = computed<HTMLElement | null>(
  () => (rootRef.value?.viewport as HTMLElement | undefined) ?? null,
);

function scrollTo(options?: ScrollToOptions | number, y?: number): void {
  const el = viewport.value;
  if (!el || typeof el.scrollTo !== 'function') return;
  if (typeof options === 'number') {
    el.scrollTo(options, y ?? 0);
  } else {
    el.scrollTo(options);
  }
}

function scrollTop(): void {
  viewport.value?.scrollTo({ top: 0 });
}

defineExpose({
  viewport,
  scrollTo,
  scrollTop,
});

const delegatedProps = reactiveOmit(
  props,
  'class',
  'viewportClass',
  'contentClass',
  'viewportTestId',
  'desktopScrollContainer',
  'horizontal',
  'inset',
);
const forwarded = useForwardProps(delegatedProps);
</script>

<template>
  <ScrollAreaRoot
    ref="rootRef"
    :class="cn('relative flex flex-col min-h-0 overflow-hidden', props.class)"
    data-slot="scroll-area"
    v-bind="{ ...$attrs, ...forwarded }"
  >
    <ScrollAreaViewport
      :class="cn('grow min-h-0 w-full overscroll-contain focus-visible:outline-none', viewportClass)"
      :data-desktop-scroll-container="desktopScrollContainer ? 'true' : undefined"
      :data-testid="viewportTestId"
      :tabindex="-1"
      data-slot="scroll-area-viewport"
    >
      <div v-if="contentClass" :class="contentClass">
        <slot />
      </div>
      <slot v-else />
    </ScrollAreaViewport>
    <ScrollBar :inset="inset" orientation="vertical" />
    <ScrollBar v-if="horizontal" :inset="inset" orientation="horizontal" />
    <ScrollAreaCorner v-if="horizontal" />
  </ScrollAreaRoot>
</template>
