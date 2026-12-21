import type { InjectionKey } from 'vue';
import { onUnmounted, ref, watch } from 'vue';

export type OverlayLayerKind = 'dialog' | 'alert-dialog' | 'popover';

export interface OverlayLayerEntry {
  id: symbol;
  kind: OverlayLayerKind;
  dismiss?: () => void;
  containsElement?: (el: Element | null) => boolean;
}

export interface RegisterOverlayOptions {
  dismiss?: () => void;
  getTriggerElement?: () => Element | null;
  containsElement?: (el: Element | null) => boolean;
}

export interface PopoverRootLike {
  open: { readonly value: boolean };
  onOpenChange: (open: boolean) => void;
  triggerElement: { readonly value: HTMLElement | undefined };
  contentId: string;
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

export function registerOverlay(id: symbol, kind: OverlayLayerKind, options?: RegisterOverlayOptions) {
  const nextEntry: OverlayLayerEntry = {
    id,
    kind,
    dismiss: options?.dismiss,
    containsElement: options?.containsElement,
  };

  if (kind === 'popover') {
    const triggerEl = options?.getTriggerElement?.() ?? null;
    const displaced = overlayStack.value.filter(
      (entry) =>
        entry.id !== id &&
        entry.kind === 'popover' &&
        Boolean(entry.dismiss) &&
        !(triggerEl && entry.containsElement?.(triggerEl)),
    );

    const displacedSet = new Set(displaced);
    const nextStack = overlayStack.value.filter((entry) => entry.id !== id && !displacedSet.has(entry));
    overlayStack.value = [...nextStack, nextEntry];

    for (const entry of displaced) {
      entry.dismiss?.();
    }
    return;
  }

  const existingIndex = overlayStack.value.findIndex((entry) => entry.id === id);
  if (existingIndex !== -1) {
    overlayStack.value = [
      ...overlayStack.value.slice(0, existingIndex),
      ...overlayStack.value.slice(existingIndex + 1),
      nextEntry,
    ];
    return;
  }
  overlayStack.value = [...overlayStack.value, nextEntry];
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
  options?: RegisterOverlayOptions,
) {
  watch(
    isOpen,
    (open) => {
      if (open) {
        registerOverlay(layerId, kind, options);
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

export function usePopoverOverlayLayer(
  rootContext: PopoverRootLike | null | undefined,
  emitCloseAutoFocus: (event: Event) => void,
) {
  let dismissedBySibling = false;

  if (rootContext) {
    watch(
      () => rootContext.open.value,
      (open) => {
        if (open) {
          dismissedBySibling = false;
        }
      },
      { flush: 'sync' },
    );
  }

  const options: RegisterOverlayOptions | undefined = rootContext
    ? {
        getTriggerElement: () => rootContext.triggerElement.value ?? null,
        containsElement: (el) =>
          Boolean(el && rootContext.contentId && document.getElementById(rootContext.contentId)?.contains(el)),
        dismiss: () => {
          dismissedBySibling = true;
          const contentEl = rootContext.contentId ? document.getElementById(rootContext.contentId) : null;
          if (contentEl && document.activeElement instanceof HTMLElement && contentEl.contains(document.activeElement)) {
            document.activeElement.blur();
          }
          rootContext.onOpenChange(false);
        },
      }
    : undefined;

  const { guardDismiss } = useOverlayLayer(
    'popover',
    () => Boolean(rootContext ? rootContext.open.value : true),
    undefined,
    options,
  );

  function handleCloseAutoFocus(event: Event) {
    if (dismissedBySibling) {
      dismissedBySibling = false;
      event.preventDefault();
      return;
    }
    emitCloseAutoFocus(event);
  }

  return {
    guardDismiss,
    handleCloseAutoFocus,
  };
}

export function resetOverlayStack() {
  overlayStack.value = [];
  guardGen += 1;
  upperDismissGuardActive = false;
}
