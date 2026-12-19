import type { InjectionKey } from 'vue';
import { onUnmounted, ref, watch } from 'vue';

export type OverlayLayerKind = 'dialog' | 'alert-dialog' | 'popover';

export interface OverlayLayerEntry {
  id: symbol;
  kind: OverlayLayerKind;
}

export const DIALOG_LAYER_ID_KEY: InjectionKey<symbol> = Symbol('dialog-layer-id');

const overlayStack = ref<OverlayLayerEntry[]>([]);
let upperDismissGuardActive = false;
let guardGen = 0;

function armUpperDismissGuard() {
  upperDismissGuardActive = true;
  const gen = ++guardGen;
  queueMicrotask(() => {
    setTimeout(() => {
      if (guardGen === gen) {
        upperDismissGuardActive = false;
      }
    }, 0);
  });
}

export function registerOverlay(id: symbol, kind: OverlayLayerKind) {
  const existingIndex = overlayStack.value.findIndex((entry) => entry.id === id);
  if (existingIndex !== -1) {
    overlayStack.value = [
      ...overlayStack.value.slice(0, existingIndex),
      ...overlayStack.value.slice(existingIndex + 1),
      { id, kind },
    ];
    return;
  }
  overlayStack.value = [...overlayStack.value, { id, kind }];
}

export function unregisterOverlay(id: symbol) {
  const index = overlayStack.value.findIndex((entry) => entry.id === id);
  if (index === -1) return;

  const wasTop = index === overlayStack.value.length - 1;
  const next = [...overlayStack.value.slice(0, index), ...overlayStack.value.slice(index + 1)];
  overlayStack.value = next;

  if (next.length === 0) {
    guardGen += 1;
    upperDismissGuardActive = false;
    return;
  }

  if (wasTop) {
    armUpperDismissGuard();
  }
}

export function isOverlayRegistered(id: symbol): boolean {
  return overlayStack.value.some((entry) => entry.id === id);
}

export function isTopOverlay(id: symbol): boolean {
  const stack = overlayStack.value;
  return stack.length > 0 && stack[stack.length - 1].id === id;
}

export function canDismissOverlay(id: symbol): boolean {
  return !upperDismissGuardActive && isTopOverlay(id);
}

export function getDialogStackDepth(id: symbol): number {
  let depth = 0;
  for (const entry of overlayStack.value) {
    if (entry.id === id) {
      return depth;
    }
    if (entry.kind === 'dialog') {
      depth += 1;
    }
  }
  return 0;
}

export function resolveDialogZIndex(baseZIndex: string | number | undefined, depth: number): string | number {
  const fallback = baseZIndex ?? 'var(--z-modal)';
  if (depth <= 0) {
    return fallback;
  }

  const offset = depth * 10;
  if (typeof fallback === 'number') {
    return fallback + offset;
  }

  const trimmed = fallback.trim();
  if (/^-?\d+$/.test(trimmed)) {
    return Number(trimmed) + offset;
  }

  return `calc(${trimmed} + ${offset})`;
}

function isSonnerToastTarget(target: EventTarget | null): boolean {
  return target instanceof Element && Boolean(target.closest('[data-sonner-toaster]'));
}

function isToastInteractionEvent(event: unknown): boolean {
  if (!event || typeof event !== 'object') return false;
  const candidate = event as {
    target?: EventTarget | null;
    detail?: { originalEvent?: { target?: EventTarget | null } };
  };
  return (
    isSonnerToastTarget(candidate.detail?.originalEvent?.target ?? null) ||
    isSonnerToastTarget(candidate.target ?? null)
  );
}

export function useOverlayLayer(
  kind: OverlayLayerKind,
  isOpen: () => boolean,
  layerId: symbol = Symbol(`${kind}-layer`),
) {
  watch(
    isOpen,
    (open) => {
      if (open) {
        registerOverlay(layerId, kind);
      } else {
        unregisterOverlay(layerId);
      }
    },
    { immediate: true, flush: 'sync' },
  );

  onUnmounted(() => {
    unregisterOverlay(layerId);
  });

  function guardDismiss(event: { preventDefault: () => void }, emitFn: () => void) {
    if (isToastInteractionEvent(event) || !canDismissOverlay(layerId)) {
      event.preventDefault();
      return;
    }
    emitFn();
  }

  return {
    layerId,
    guardDismiss,
  };
}

export function resetOverlayStack() {
  overlayStack.value = [];
  guardGen += 1;
  upperDismissGuardActive = false;
}
