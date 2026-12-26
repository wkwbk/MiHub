<script lang="ts" setup>
import { computed } from 'vue';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogSection,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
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
        <div class="flex items-center justify-between gap-3">
          <DialogTitle class="truncate">
            {{ t('manualNodes.dedupConfirmTitle') }}
          </DialogTitle>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>
      <DialogBody flush>
        <div class="bezel-sections">
          <div class="text-xs text-fg-muted">
            {{ t('manualNodes.dedupWillRemovePrefix') }}
            <span class="font-mono font-semibold text-status-danger">{{ plan?.removeCount || 0 }}</span>
            {{ t('manualNodes.dedupWillRemoveMiddle') }}
            {{ t('manualNodes.dedupWillRemoveSuffix') }}
            <span class="font-mono font-semibold text-status-success">{{ plan?.keepCount || 0 }}</span>
            {{ t('manualNodes.dedupKeptSuffix') }}
          </div>
          <DialogSection v-if="previewList.length > 0" :title="t('manualNodes.dedupPreviewTitle')" flush>
            <div class="divide-y divide-line-subtle">
              <div v-for="node in previewList" :key="node.id" class="px-3.5 py-2.5 sm:px-4 text-xs">
                <div class="text-fg truncate">
                  {{ node.name || t('manualNodes.unnamedNode') }}
                </div>
                <div class="text-xs text-fg-subtle truncate font-mono mt-0.5">
                  {{ node.url }}
                </div>
              </div>
            </div>
          </DialogSection>
          <div v-else class="text-xs text-fg-subtle">
            {{ t('manualNodes.noDuplicatesFound') }}
          </div>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button
          type="button"
          variant="default"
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
