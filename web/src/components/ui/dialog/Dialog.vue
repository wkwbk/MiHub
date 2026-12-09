<script lang="ts" setup>
import type { DialogRootEmits, DialogRootProps } from 'reka-ui';
import { DialogRoot, useForwardProps } from 'reka-ui';
import { provide } from 'vue';
import { DIALOG_LAYER_ID_KEY, canDismissOverlay, isOverlayRegistered } from '../overlay-stack.js';

const props = defineProps<DialogRootProps>();
const emits = defineEmits<DialogRootEmits>();

const layerId = Symbol('dialog-layer');
provide(DIALOG_LAYER_ID_KEY, layerId);

const forwarded = useForwardProps(props);

function handleUpdateOpen(open: boolean) {
  if (!open && isOverlayRegistered(layerId) && !canDismissOverlay(layerId)) {
    return;
  }
  emits('update:open', open);
}
</script>

<template>
  <DialogRoot v-slot="slotProps" data-slot="dialog" v-bind="forwarded" @update:open="handleUpdateOpen">
    <slot v-bind="slotProps" />
  </DialogRoot>
</template>
