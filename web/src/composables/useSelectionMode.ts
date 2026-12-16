import { computed, ref, type Ref } from 'vue';

export function useSelectionMode<T extends { id: string }>(visibleItems: Ref<readonly T[]>) {
  const isSelectionMode = ref(false);
  const selectedIds = ref(new Set<string>());

  const toggleSelectionMode = () => {
    isSelectionMode.value = !isSelectionMode.value;
    selectedIds.value.clear();
  };

  const clearSelection = () => {
    selectedIds.value.clear();
    isSelectionMode.value = false;
  };

  const toggleSelection = (id: string) => {
    if (selectedIds.value.has(id)) {
      selectedIds.value.delete(id);
    } else {
      selectedIds.value.add(id);
    }
  };

  const selectedCount = computed(() => selectedIds.value.size);

  const isAllSelected = computed(() => {
    if (visibleItems.value.length === 0) return false;
    return visibleItems.value.every((item) => selectedIds.value.has(item.id));
  });

  const toggleSelectAll = () => {
    if (isAllSelected.value) {
      visibleItems.value.forEach((item) => selectedIds.value.delete(item.id));
    } else {
      visibleItems.value.forEach((item) => selectedIds.value.add(item.id));
    }
  };

  return {
    isSelectionMode,
    selectedIds,
    selectedCount,
    isAllSelected,
    toggleSelectionMode,
    clearSelection,
    toggleSelection,
    toggleSelectAll,
  };
}
