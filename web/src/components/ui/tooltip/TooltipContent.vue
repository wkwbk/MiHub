<script lang="ts" setup>
import type { TooltipContentEmits, TooltipContentProps } from 'reka-ui';
import { TooltipArrow, TooltipContent, TooltipPortal, useForwardPropsEmits } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cn } from '@/lib/cn.js';

defineOptions({
  inheritAttrs: false,
});

const props = withDefaults(defineProps<TooltipContentProps & { class?: HTMLAttributes['class'] }>(), {
  sideOffset: 6,
  collisionPadding: () => ({ top: 64, right: 12, bottom: 12, left: 12 }),
});

const emits = defineEmits<TooltipContentEmits>();

const delegatedProps = reactiveOmit(props, 'class');
const forwarded = useForwardPropsEmits(delegatedProps, emits);
</script>

<template>
  <TooltipPortal>
    <TooltipContent
      :class="
        cn(
          'popover-surface text-fg animate-in fade-in-0 zoom-in-95 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2 z-(--z-modal-popover) max-w-xs rounded-md px-2.5 py-1.5 text-xs wrap-break-word wrap-anywhere',
          props.class,
        )
      "
      data-corner="surface"
      data-slot="tooltip-content"
      v-bind="{ ...forwarded, ...$attrs }"
    >
      <slot />

      <TooltipArrow
        class="bg-popover fill-popover z-(--z-modal-popover) size-2.5 translate-y-[calc(-50%-2px)] rotate-45 rounded-xs"
      />
    </TooltipContent>
  </TooltipPortal>
</template>
