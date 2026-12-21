import { ref, watch, type Ref } from 'vue';
import type { MutationConflict, RecordConflictBannerModel } from '@/stores/data-store/types.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { t } from '@/i18n/index.js';

export interface RecordConflictState<T> extends RecordConflictBannerModel {
  current?: T;
}

export interface UseRecordConflictOptions<T> {
  showModal: Ref<boolean>;
  syncFromServer?: (record: T) => void;
  onReset?: () => void;
}

export function useRecordConflict<T extends { configVersion?: number }>(options: UseRecordConflictOptions<T>) {
  const { showModal, syncFromServer, onReset } = options;
  const { showToast } = useToastStore();
  const conflictState = ref<RecordConflictState<T> | null>(null) as Ref<RecordConflictState<T> | null>;

  watch(showModal, (visible) => {
    if (!visible) {
      conflictState.value = null;
      onReset?.();
    }
  });

  function clearConflict(): void {
    conflictState.value = null;
  }

  function handleConflict(conflict: MutationConflict<T>, expectedConfigVersion: number): void {
    if (conflict.current) {
      syncFromServer?.(conflict.current);
    }
    const serverVersion = Math.max(
      expectedConfigVersion + 1,
      Number(conflict.current?.configVersion) || expectedConfigVersion + 1,
    );
    conflictState.value = {
      current: conflict.current,
      localVersion: expectedConfigVersion,
      serverVersion,
      message: conflict.message,
    };
    showToast(t('store.recordConflictTitle'), 'warning');
  }

  function consumeConflictRecord(): T | null {
    const current = conflictState.value?.current ?? null;
    conflictState.value = null;
    if (current) {
      showToast(t('store.reloadedLatestRecord'), 'info');
    }
    return current;
  }

  return {
    conflictState,
    clearConflict,
    handleConflict,
    consumeConflictRecord,
  };
}
