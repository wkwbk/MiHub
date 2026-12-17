import { defineStore } from 'pinia';
import { onScopeDispose, ref } from 'vue';
import { toast } from 'vue-sonner';
import { TIMING } from '@/constants/timing.js';

export type ToastType = 'info' | 'success' | 'warning' | 'error';

export interface ToastItem {
  id: string;
  message: string;
  type: ToastType;
  duration: number;
}

const DURATION_BY_TYPE: Partial<Record<ToastType, number>> = {
  success: TIMING.TOAST_DURATION_SUCCESS,
  error: TIMING.TOAST_DURATION_ERROR,
  warning: TIMING.TOAST_DURATION_WARNING,
};

export const useToastStore = defineStore('toast', () => {
  const toasts = ref<ToastItem[]>([]);

  function _resolveDuration(type: ToastType, duration?: number): number {
    if (duration !== undefined) return duration;
    return DURATION_BY_TYPE[type] ?? TIMING.TOAST_DURATION_MS;
  }

  function _removeLocal(id: string): void {
    const index = toasts.value.findIndex((t) => t.id === id);
    if (index > -1) {
      toasts.value.splice(index, 1);
    }
  }

  function showToast(message: string, type: ToastType = 'info', duration?: number): string {
    const id = Date.now() + Math.random().toString(36).substring(2, 7);
    const resolvedDuration = _resolveDuration(type, duration);
    const toastItem: ToastItem = { id, message, type, duration: resolvedDuration };

    toasts.value.push(toastItem);

    const options = {
      id,
      duration: resolvedDuration,
      onDismiss: () => _removeLocal(id),
      onAutoClose: () => _removeLocal(id),
    };

    switch (type) {
      case 'success':
        toast.success(message, options);
        break;
      case 'error':
        toast.error(message, options);
        break;
      case 'warning':
        toast.warning(message, options);
        break;
      default:
        toast.info(message, options);
        break;
    }

    return id;
  }

  function removeToast(id: string): void {
    _removeLocal(id);
    toast.dismiss(id);
  }

  function clearAll(): void {
    toasts.value = [];
    toast.dismiss();
  }

  onScopeDispose(() => {
    clearAll();
  });

  return {
    toasts,
    showToast,
    removeToast,
    clearAll,
    toastPromise: toast.promise,
  };
});
