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
        <div v-if="item.type === 'separator'" class="more-menu-separator" role="separator"></div>
        <button
          v-else
          :class="['more-menu-item', { 'more-menu-item-destructive': item.destructive }]"
          :disabled="item.disabled"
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
