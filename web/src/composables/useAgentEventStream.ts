import { computed, onScopeDispose, ref, watch, type Ref } from 'vue';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import type { AgentPanelStreamEvent } from '@/stores/useAgentStore.js';
import { notifyAppDataStale } from '@/utils/data-stale-bus.js';

export type AgentSseStatus = 'connected' | 'reconnecting' | 'paused';

export interface UseAgentEventStreamOptions {
  initialLoaded: Ref<boolean>;
  liveEnabled: Ref<boolean>;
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
  const sseStatus = ref<AgentSseStatus>('paused');
  const isPageVisible = ref(typeof document === 'undefined' ? true : document.visibilityState === 'visible');
  const wantStream = computed(
    () => options.initialLoaded.value && options.liveEnabled.value && Boolean(options.endpoint.value),
  );
  const shouldStream = computed(() => wantStream.value && isPageVisible.value);

  let socket: WebSocket | null = null;
  let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  let reconnectDelayMs = 2000;
  let hasEverConnected = false;
  let visibilityListening = false;
  let disposed = false;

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
      sseStatus.value = 'paused';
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
    sseStatus.value = 'paused';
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
      sseStatus.value = 'paused';
      return;
    }
    sseStatus.value = 'reconnecting';
    const delay = reconnectDelayMs;
    reconnectDelayMs = Math.min(reconnectDelayMs * 2, 15000);
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null;
      if (shouldStream.value && !disposed) {
        connectEventStream();
      }
    }, delay);
  }

  function connectEventStream() {
    closeEventStream();
    if (!shouldStream.value || disposed || typeof WebSocket === 'undefined') {
      sseStatus.value = 'paused';
      return;
    }

    sseStatus.value = 'reconnecting';
    const ws = new WebSocket(resolvePanelEventWSUrl());
    socket = ws;

    ws.onmessage = (evt: MessageEvent) => {
      if (socket !== ws || disposed) return;
      try {
        const raw = JSON.parse(String(evt.data)) as PanelWSEnvelope | AgentPanelStreamEvent;
        const envelope = raw && typeof raw === 'object' ? (raw as PanelWSEnvelope) : {};
        const eventName = typeof envelope.event === 'string' ? envelope.event : '';
        const payload = (
          envelope.data && typeof envelope.data === 'object' ? envelope.data : raw
        ) as AgentPanelStreamEvent;

        if (eventName === 'ready') {
          const wasReconnecting = hasEverConnected;
          hasEverConnected = true;
          reconnectDelayMs = 2000;
          sseStatus.value = 'connected';
          options.onWorkersPayload(payload);
          if (wasReconnecting && isPageVisible.value) {
            options.onReconnected();
          }
          return;
        }

        if (eventName === 'update' || (!eventName && Array.isArray(payload.workers))) {
          sseStatus.value = 'connected';
          options.onWorkersPayload(payload);
          if (payload.resourcesChanged) {
            notifyAppDataStale();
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
    sseStatus,
    isPageVisible,
    connectEventStream,
    closeEventStream,
    stopEventStream,
    handleVisibilityChange,
  };
}
