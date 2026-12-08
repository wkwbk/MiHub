<script lang="ts" setup>
import { computed } from 'vue';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { useI18n } from '@/i18n/index.js';
import type { DedupNodeItem, DedupPlan } from '@/composables/manual-nodes/dedup.js';

const props = withDefaults(
  defineProps<{
    show?: boolean;
    plan?: DedupPlan | null;
  }>(),
  {
    show: false,
    plan: null,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  confirm: [];
}>();
const { t } = useI18n();

const previewList = computed<DedupNodeItem[]>(() => {
  const list = props.plan?.removeNodes || [];
  return list.slice(0, 20);
});
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" size="2xl">
      <DialogHeader>
        <DialogTitle>
          {{ t('manualNodes.dedupConfirmTitle') }}
        </DialogTitle>
      </DialogHeader>
      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4">
          <div class="text-xs text-fg-muted">
            {{ t('manualNodes.dedupWillRemovePrefix') }}
            <span class="font-mono font-semibold text-status-danger">{{ plan?.removeCount || 0 }}</span>
            {{ t('manualNodes.dedupWillRemoveMiddle') }}
            {{ t('manualNodes.dedupWillRemoveSuffix') }}
            <span class="font-mono font-semibold text-status-success">{{ plan?.keepCount || 0 }}</span>
            {{ t('manualNodes.dedupKeptSuffix') }}
          </div>
          <div v-if="previewList.length > 0" class="border border-line rounded-md">
            <div class="px-3 py-2 text-xs text-fg-muted border-b border-line">
              {{ t('manualNodes.dedupPreviewTitle') }}
            </div>
            <div class="max-h-64 overflow-auto divide-y divide-line-subtle">
              <div v-for="node in previewList" :key="node.id" class="px-3 py-2 text-xs">
                <div class="text-fg truncate">
                  {{ node.name || t('manualNodes.unnamedNode') }}
                </div>
                <div class="text-xs text-fg-subtle truncate font-mono mt-0.5">
                  {{ node.url }}
                </div>
              </div>
            </div>
          </div>
          <div v-else class="text-xs text-fg-subtle">
            {{ t('manualNodes.noDuplicatesFound') }}
          </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button
          type="button"
          variant="primary"
          @click="
            () => {
              emit('confirm');
              emit('update:show', false);
            }
          "
        >
          {{ t('actions.confirm') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
