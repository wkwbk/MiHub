import { defineStore } from 'pinia';
import { ref } from 'vue';
import { readRawPreference, writeRawPreference } from '@/utils/local-preference.js';

type LayoutMode = 'modern' | 'legacy';

export const useUIStore = defineStore('ui', () => {
  const isSettingsModalVisible = ref(false);
  const settingsModalFocus = ref('');
  const savedLayout = readRawPreference('layoutMode');
  const layoutMode = ref<LayoutMode>(savedLayout === 'legacy' ? 'legacy' : 'modern');

  function show(focus = ''): void {
    settingsModalFocus.value = typeof focus === 'string' ? focus.trim() : '';
    isSettingsModalVisible.value = true;
  }

  function hide(): void {
    isSettingsModalVisible.value = false;
    settingsModalFocus.value = '';
  }

  function clearSettingsModalFocus(): void {
    settingsModalFocus.value = '';
  }

  function toggleLayout(): void {
    const nextMode: LayoutMode = layoutMode.value === 'modern' ? 'legacy' : 'modern';
    writeRawPreference('layoutMode', nextMode);

    window.location.href = '/';
  }

  return {
    isSettingsModalVisible,
    settingsModalFocus,
    layoutMode,
    show,
    hide,
    clearSettingsModalFocus,
    toggleLayout,
  };
});
