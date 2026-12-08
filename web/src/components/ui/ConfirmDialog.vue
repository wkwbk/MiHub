<script lang="ts" setup>
import type { Ref } from 'vue';
import { onMounted, onUnmounted } from 'vue';
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { useI18n } from '@/i18n/index.js';
import { setConfirmHost, settleConfirm, useConfirmState } from '@/composables/useConfirm.js';

interface ConfirmPendingState {
  title?: string;
  message?: string;
  confirmText?: string;
  cancelText?: string;
  variant?: 'primary' | 'danger';
}

const { t } = useI18n();
const pending = useConfirmState() as Ref<ConfirmPendingState | null>;

// 标记宿主已就绪：无宿主时 confirmAction 会回退到原生 window.confirm()
onMounted(() => setConfirmHost(true));
onUnmounted(() => setConfirmHost(false));

const handleConfirm = () => settleConfirm(true);
const handleDismiss = () => settleConfirm(false);
</script>

<template>
  <AlertDialog
    :open="Boolean(pending)"
    @update:open="
      (open) => {
        if (!open) handleDismiss();
      }
    "
  >
    <AlertDialogContent>
      <AlertDialogHeader>
        <AlertDialogTitle>
          {{ pending && pending.title ? pending.title : t('common.confirmAction') }}
        </AlertDialogTitle>
      </AlertDialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <AlertDialogDescription>
          {{ pending ? pending.message : '' }}
        </AlertDialogDescription>
      </div>

      <AlertDialogFooter>
        <AlertDialogCancel @click="handleDismiss">
          {{ pending && pending.cancelText ? pending.cancelText : t('actions.cancel') }}
        </AlertDialogCancel>
        <Button
          :variant="pending?.variant === 'danger' ? 'danger' : 'primary'"
          size="md"
          type="button"
          @click="handleConfirm"
        >
          {{ pending && pending.confirmText ? pending.confirmText : t('actions.confirm') }}
        </Button>
      </AlertDialogFooter>
    </AlertDialogContent>
  </AlertDialog>
</template>
