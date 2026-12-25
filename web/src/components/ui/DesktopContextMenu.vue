<script lang="ts" setup>
import { nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import { closeContextMenu, type ContextMenuItem, useContextMenuState } from '@/composables/useContextMenu.js';

const state = useContextMenuState();
const menuRef = ref<HTMLElement | null>(null);
const posX = ref(0);
const posY = ref(0);

async function updatePosition(): Promise<void> {
  posX.value = state.x;
  posY.value = state.y;
  await nextTick();
  const el = menuRef.value;
  if (!el || typeof window === 'undefined') return;
  const rect = el.getBoundingClientRect();
  const pad = 8;
  const maxX = Math.max(pad, window.innerWidth - rect.width - pad);
  const maxY = Math.max(pad, window.innerHeight - rect.height - pad);
  posX.value = Math.round(Math.min(Math.max(pad, state.x), maxX));
  posY.value = Math.round(Math.min(Math.max(pad, state.y), maxY));
}

watch(
  () => [state.open, state.x, state.y, state.items.length],
  ([open]) => {
    if (open) {
      void updatePosition();
    }
  },
  { immediate: true },
);

function handleItemClick(item: Extract<ContextMenuItem, { action: () => void | Promise<void> }>): void {
  if (item.disabled) return;
  closeContextMenu();
  void item.action();
}

function handlePointerDown(event: MouseEvent): void {
  if (!state.open) return;
  if (menuRef.value && event.target instanceof Node && menuRef.value.contains(event.target)) {
    return;
  }
  closeContextMenu();
}

function handleKeyDown(event: KeyboardEvent): void {
  if (state.open && event.key === 'Escape') {
    event.preventDefault();
    closeContextMenu();
  }
}

function handleWindowDismiss(): void {
  if (state.open) closeContextMenu();
}

onMounted(() => {
  window.addEventListener('mousedown', handlePointerDown, true);
  window.addEventListener('keydown', handleKeyDown, true);
  window.addEventListener('resize', handleWindowDismiss);
  window.addEventListener('blur', handleWindowDismiss);
  window.addEventListener('scroll', handleWindowDismiss, true);
});

onUnmounted(() => {
  window.removeEventListener('mousedown', handlePointerDown, true);
  window.removeEventListener('keydown', handleKeyDown, true);
  window.removeEventListener('resize', handleWindowDismiss);
  window.removeEventListener('blur', handleWindowDismiss);
  window.removeEventListener('scroll', handleWindowDismiss, true);
});
</script>

<template>
  <Teleport to="body">
    <div
      v-if="state.open"
      ref="menuRef"
      :style="{ left: `${posX}px`, top: `${posY}px` }"
      class="popover-surface fixed z-1250000 min-w-42 rounded-lg p-1 select-none"
      role="menu"
      @contextmenu.prevent
    >
      <template v-for="(item, index) in state.items" :key="index">
        <div
          v-if="item.type === 'separator'"
          class="-mx-1 my-1 h-0 border-0 border-t border-border"
          role="separator"
        ></div>
        <button
          v-else
          :class="[
            'relative flex w-full cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm outline-none select-none transition-colors disabled:pointer-events-none disabled:opacity-50',
            item.destructive
              ? 'text-destructive hover:bg-destructive/10 focus-visible:bg-destructive/10 dark:hover:bg-destructive/20 dark:focus-visible:bg-destructive/20 [&_svg]:text-destructive'
              : 'text-fg hover:bg-popover-hover focus-visible:bg-popover-hover [&_svg]:text-muted-foreground',
          ]"
          :disabled="item.disabled"
          data-corner="surface"
          role="menuitem"
          type="button"
          @click="handleItemClick(item)"
        >
          <component :is="item.icon" v-if="item.icon" class="h-4 w-4 shrink-0" />
          <span class="truncate">{{ item.label }}</span>
        </button>
      </template>
    </div>
  </Teleport>
</template>
