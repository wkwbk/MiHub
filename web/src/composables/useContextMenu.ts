import { type Component, markRaw, reactive } from 'vue';

export type ContextMenuItem =
  | {
      type: 'separator';
    }
  | {
      type?: 'item';
      label: string;
      icon?: Component;
      destructive?: boolean;
      disabled?: boolean;
      action: () => void | Promise<void>;
    };

interface ContextMenuState {
  open: boolean;
  x: number;
  y: number;
  items: ContextMenuItem[];
}

const state = reactive<ContextMenuState>({
  open: false,
  x: 0,
  y: 0,
  items: [],
});

export function openContextMenu(event: MouseEvent, items: ContextMenuItem[]): void {
  if (!items.length) return;
  event.preventDefault();
  event.stopPropagation();
  state.x = event.clientX;
  state.y = event.clientY;
  state.items = items.map((item) =>
    item.type === 'separator' || !item.icon ? item : { ...item, icon: markRaw(item.icon) },
  );
  state.open = true;
}

export function closeContextMenu(): void {
  if (!state.open) return;
  state.open = false;
  state.items = [];
}

export function useContextMenuState(): ContextMenuState {
  return state;
}
