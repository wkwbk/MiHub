import { computed, onScopeDispose, ref, watch, type ComputedRef, type Ref } from 'vue';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import type { AgentPanelStreamEvent } from '@/stores/useAgentStore.js';
import { notifyAppDataStale } from '@/utils/data-stale-bus.js';

export type AgentSseStatus = 'connected' | 'reconnecting' | 'paused';

export interface UseAgentEventStreamOptions {
  initialLoaded: Ref<boolean>;
  liveEnabled: Ref<boolean>;
  endpoint: Ref<string>;
  anyModalOpen: ComputedRef<boolean>;
  isUnmounted: () => boolean;
  onWorkersPayload: (payload: AgentPanelStreamEvent) => void;
  onSilentRefresh: () => void | Promise<void>;
}

export function useAgentEventStream(options: UseAgentEventStreamOptions) {
  const sseStatus = ref<AgentSseStatus>('paused');
  const isPageVisible = ref(typeof document === 'undefined' ? true : document.visibilityState === 'visible');
  const shouldStream = computed(
    () =>
      options.initialLoaded.value && options.liveEnabled.value && Boolean(options.endpoint.value) && isPageVisible.value,
  );

  let eventSource: EventSource | null = null;
  let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  let reconnectDelayMs = 2000;
  let hasEverConnected = false;

  function closeEventStream() {
    if (reconnectTimer !== null) {
      clearTimeout(reconnectTimer);
      reconnectTimer = null;
    }
    if (eventSource) {
      eventSource.close();
      eventSource = null;
    }
    if (!shouldStream.value || options.isUnmounted()) {
      sseStatus.value = 'paused';
    }
  }

  function connectEventStream() {
    closeEventStream();
    if (!shouldStream.value || options.isUnmounted() || typeof EventSource === 'undefined') {
      sseStatus.value = 'paused';
      return;
    }

    sseStatus.value = 'reconnecting';
    const es = new EventSource(API_ENDPOINTS.AGENT_EVENTS, { withCredentials: true });
    eventSource = es;

    es.addEventListener('ready', (evt: MessageEvent<string>) => {
      if (eventSource !== es || options.isUnmounted()) return;
      const wasReconnecting = hasEverConnected;
      hasEverConnected = true;
      reconnectDelayMs = 2000;
      sseStatus.value = 'connected';
      try {
        const parsed = JSON.parse(evt.data) as AgentPanelStreamEvent;
        options.onWorkersPayload(parsed);
      } catch {
        // ignore malformed frame
      }
      if (wasReconnecting && !options.anyModalOpen.value && isPageVisible.value) {
        void options.onSilentRefresh();
      }
    });

    es.addEventListener('update', (evt: MessageEvent<string>) => {
      if (eventSource !== es || options.isUnmounted()) return;
      sseStatus.value = 'connected';
      try {
        const parsed = JSON.parse(evt.data) as AgentPanelStreamEvent;
        options.onWorkersPayload(parsed);
        if (parsed.resourcesChanged) {
          notifyAppDataStale();
          if (!options.anyModalOpen.value && isPageVisible.value) {
            void options.onSilentRefresh();
          }
        }
      } catch {
        // ignore malformed frame
      }
    });

    es.onerror = () => {
      es.close();
      if (eventSource === es) {
        eventSource = null;
      }
      if (!shouldStream.value || options.isUnmounted()) {
        sseStatus.value = 'paused';
        return;
      }
      sseStatus.value = 'reconnecting';
      const delay = reconnectDelayMs;
      reconnectDelayMs = Math.min(reconnectDelayMs * 2, 15000);
      reconnectTimer = setTimeout(() => {
        reconnectTimer = null;
        if (shouldStream.value && !options.isUnmounted()) {
          connectEventStream();
        }
      }, delay);
    };
  }

  watch(
    shouldStream,
    (active) => {
      if (active) {
        connectEventStream();
      } else {
        closeEventStream();
      }
    },
    { immediate: true },
  );

  function handleVisibilityChange() {
    const visible = document.visibilityState === 'visible';
    const wasHidden = !isPageVisible.value;
    isPageVisible.value = visible;
    if (visible && wasHidden && options.liveEnabled.value && options.endpoint.value && !options.anyModalOpen.value) {
      void options.onSilentRefresh();
    }
  }

  onScopeDispose(closeEventStream);

  return {
    sseStatus,
    isPageVisible,
    connectEventStream,
    closeEventStream,
    handleVisibilityChange,
  };
}
