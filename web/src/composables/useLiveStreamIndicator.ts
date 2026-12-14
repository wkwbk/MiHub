import { computed, onScopeDispose, ref, watch, type ComputedRef, type Ref } from 'vue';

export type LiveStreamStatus = 'connecting' | 'connected' | 'reconnecting' | 'paused';
export type LiveStreamIndicator = 'healthy' | 'degraded' | 'paused';

export interface UseLiveStreamIndicatorOptions {
  isPageVisible?: Ref<boolean>;
  graceMs?: number;
}

/**
 * Collapses fine-grained WebSocket states into a flicker-free UI health indicator
 * with an optimistic grace period during initial connection and manual resume.
 */
export function useLiveStreamIndicator(
  liveEnabled: Ref<boolean>,
  streamStatus: Ref<LiveStreamStatus>,
  options?: UseLiveStreamIndicatorOptions,
): { indicator: ComputedRef<LiveStreamIndicator> } {
  const graceMs = options?.graceMs ?? 500;
  const connectingSlow = ref(false);
  let graceTimer: ReturnType<typeof setTimeout> | null = null;

  function clearGraceTimer() {
    if (graceTimer !== null) {
      clearTimeout(graceTimer);
      graceTimer = null;
    }
  }

  watch(
    [liveEnabled, streamStatus],
    ([enabled, status]) => {
      clearGraceTimer();
      if (enabled && status === 'connecting') {
        connectingSlow.value = false;
        graceTimer = setTimeout(() => {
          graceTimer = null;
          if (liveEnabled.value && streamStatus.value === 'connecting') {
            connectingSlow.value = true;
          }
        }, graceMs);
        return;
      }
      connectingSlow.value = false;
    },
    { immediate: true },
  );

  onScopeDispose(() => {
    clearGraceTimer();
  });

  const indicator = computed<LiveStreamIndicator>(() => {
    if (!liveEnabled.value || (options?.isPageVisible && !options.isPageVisible.value)) {
      return 'paused';
    }
    if (streamStatus.value === 'reconnecting') {
      return 'degraded';
    }
    if (streamStatus.value === 'connecting') {
      return connectingSlow.value ? 'degraded' : 'healthy';
    }
    if (streamStatus.value === 'connected') {
      return 'healthy';
    }
    return 'paused';
  });

  return { indicator };
}
