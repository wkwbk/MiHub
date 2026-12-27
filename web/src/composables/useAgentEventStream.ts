import { computed, onScopeDispose, ref, watch, type Ref } from 'vue';
import { getActivePinia } from 'pinia';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import type { LiveStreamStatus } from '@/composables/useLiveStreamIndicator.js';
import type { AgentPanelStreamEvent } from '@/stores/useAgentStore.js';
import { useDataStore } from '@/stores/useDataStore.js';

export type AgentStreamStatus = LiveStreamStatus;

export interface UseAgentEventStreamOptions {
  initialLoaded: Ref<boolean>;
  initialLoading?: Ref<boolean>;
  liveEnabled: Ref<boolean>;
  hasConsumers?: Ref<boolean>;
  endpoint: Ref<string>;
  onWorkersPayload: (payload: AgentPanelStreamEvent) => void;
  onResourcesChanged: () => void;
  onReconnected: () => void;
  onVisibilityResumed: () => void;
}

interface PanelWSEnvelope {
  event?: string;
  data?: AgentPanelStreamEvent;
}

function resolvePanelEventWSUrl(): string {
  if (typeof window !== 'undefined' && window.location?.host) {
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${protocol}//${window.location.host}${API_ENDPOINTS.AGENT_EVENTS_WS}`;
  }
  return API_ENDPOINTS.AGENT_EVENTS_WS;
}

export function useAgentEventStream(options: UseAgentEventStreamOptions) {
  const isPageVisible = ref(typeof document === 'undefined' ? true : document.visibilityState === 'visible');
  const wantStream = computed(
    () =>
      options.initialLoaded.value &&
      options.liveEnabled.value &&
      Boolean(options.endpoint.value) &&
      (options.hasConsumers ? options.hasConsumers.value : true),
  );
  const shouldStream = computed(() => wantStream.value && isPageVisible.value);

  let socket: WebSocket | null = null;
  let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  let reconnectDelayMs = 2000;
  let hasEverConnected = false;
  let visibilityListening = false;
  let disposed = false;

  function inactiveStatus(): AgentStreamStatus {
    if (disposed || !options.liveEnabled.value || !isPageVisible.value) {
      return 'paused';
    }
    if (options.initialLoading?.value && !options.initialLoaded.value) {
      return 'connecting';
    }
    return 'paused';
  }

  const streamStatus = ref<AgentStreamStatus>(inactiveStatus());

  function attachVisibilityListener() {
    if (visibilityListening || typeof document === 'undefined') return;
    document.addEventListener('visibilitychange', handleVisibilityChange);
    visibilityListening = true;
  }

  function detachVisibilityListener() {
    if (!visibilityListening || typeof document === 'undefined') return;
    document.removeEventListener('visibilitychange', handleVisibilityChange);
    visibilityListening = false;
  }

  function closeSocketGracefully() {
    const prev = socket;
    socket = null;
    if (prev) {
      try {
        prev.close();
      } catch {
        // ignore close errors
      }
    }
  }

  function closeEventStream() {
    if (reconnectTimer !== null) {
      clearTimeout(reconnectTimer);
      reconnectTimer = null;
    }
    closeSocketGracefully();
    if (!shouldStream.value || disposed) {
      streamStatus.value = inactiveStatus();
    }
  }

  function stopEventStream() {
    detachVisibilityListener();
    if (reconnectTimer !== null) {
      clearTimeout(reconnectTimer);
      reconnectTimer = null;
    }
    closeSocketGracefully();
    hasEverConnected = false;
    reconnectDelayMs = 2000;
    streamStatus.value = 'paused';
  }

  function handleSocketDisconnect(ws: WebSocket) {
    if (socket !== ws) return;
    socket = null;
    try {
      ws.close();
    } catch {
      // ignore close errors on already-closed socket
    }
    if (!shouldStream.value || disposed) {
      streamStatus.value = inactiveStatus();
      return;
    }
    streamStatus.value = 'reconnecting';
    const delay = reconnectDelayMs;
    reconnectDelayMs = Math.min(reconnectDelayMs * 2, 15000);
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null;
      if (shouldStream.value && !disposed) {
        connectEventStream(true);
      }
    }, delay);
  }

  function connectEventStream(isRetry = false) {
    closeEventStream();
    if (!shouldStream.value || disposed || typeof WebSocket === 'undefined') {
      streamStatus.value = inactiveStatus();
      return;
    }

    streamStatus.value = isRetry ? 'reconnecting' : 'connecting';
    const ws = new WebSocket(resolvePanelEventWSUrl());
    socket = ws;

    ws.onmessage = (evt: MessageEvent) => {
      if (socket !== ws || disposed) return;
      try {
        const parsed = JSON.parse(String(evt.data)) as PanelWSEnvelope;
        if (!parsed || typeof parsed !== 'object' || !parsed.data || typeof parsed.data !== 'object') {
          return;
        }
        const eventName = parsed.event;
        const payload = parsed.data;

        if (eventName === 'ready') {
          const wasReconnecting = hasEverConnected;
          hasEverConnected = true;
          reconnectDelayMs = 2000;
          streamStatus.value = 'connected';
          options.onWorkersPayload(payload);
          if (wasReconnecting && isPageVisible.value) {
            options.onReconnected();
          }
          return;
        }

        if (eventName === 'update') {
          streamStatus.value = 'connected';
          options.onWorkersPayload(payload);
          if (payload.resourcesChanged) {
            if (getActivePinia()) {
              useDataStore().markDataStale();
            }
            options.onResourcesChanged();
          }
        }
      } catch {
        // ignore malformed frame
      }
    };

    ws.onerror = () => handleSocketDisconnect(ws);
    ws.onclose = () => handleSocketDisconnect(ws);
  }

  watch(
    wantStream,
    (wanted) => {
      if (wanted) {
        isPageVisible.value = typeof document === 'undefined' ? true : document.visibilityState === 'visible';
        attachVisibilityListener();
      } else {
        detachVisibilityListener();
      }
    },
    { immediate: true },
  );

  watch(
    [shouldStream, () => Boolean(options.initialLoading?.value)],
    ([active], prev) => {
      const wasActive = prev?.[0];
      if (active) {
        if (!wasActive) {
          connectEventStream();
        }
      } else {
        closeEventStream();
      }
    },
    { immediate: true },
  );

  function handleVisibilityChange() {
    if (typeof document === 'undefined') return;
    const visible = document.visibilityState === 'visible';
    const wasHidden = !isPageVisible.value;
    isPageVisible.value = visible;
    if (visible && wasHidden && wantStream.value) {
      options.onVisibilityResumed();
    }
  }

  onScopeDispose(() => {
    disposed = true;
    stopEventStream();
  });

  return {
    streamStatus,
    isPageVisible,
    stopEventStream,
  };
}
