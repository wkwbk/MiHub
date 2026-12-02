<script setup lang="ts">
import { computed, isRef, nextTick, onMounted, onUnmounted, ref, unref, watch } from 'vue';
import { useSettingsLogic, type DisguiseConfig } from '@/composables/useSettingsLogic.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import SettingsContent from '@/components/settings/SettingsContent.vue';
import { useUIStore } from '@/stores/useUiStore.js';
import {
  resolveSettingsFocusAnchor,
  resolveSettingsFocusTab,
  resolveSettingsTab,
  SETTINGS_ACTIVE_TAB_STORAGE_KEY,
} from '@/utils/dashboard-deeplink.js';
import { readSessionPreference, writeSessionPreference } from '@/utils/session-preference.js';

const {
  settings,
  disguiseConfig,
  isLoading,
  isSaving,
  hasWhitespace,
  loadSettings,
  handleSave,
  handleReset,
  exportBackup,
  importBackup,
} = useSettingsLogic({ initialLoading: true });

const uiStore = useUIStore();
const pendingFocus = ref(uiStore.settingsModalFocus);
const highlightedFocusId = ref('');
let highlightTimer: ReturnType<typeof setTimeout> | null = null;

const activeTab = ref<string>(
  resolveSettingsFocusTab(pendingFocus.value) ||
    resolveSettingsTab(readSessionPreference(SETTINGS_ACTIVE_TAB_STORAGE_KEY)) ||
    'basic',
);

watch(activeTab, (tabId: string) => {
  const resolved = resolveSettingsTab(tabId) || 'basic';
  writeSessionPreference(SETTINGS_ACTIVE_TAB_STORAGE_KEY, resolved);
});

function applyPendingFocus(): void {
  const focus = pendingFocus.value;
  const tab = resolveSettingsFocusTab(focus);
  if (!tab) return;

  activeTab.value = tab;
  writeSessionPreference(SETTINGS_ACTIVE_TAB_STORAGE_KEY, tab);

  const anchorId = resolveSettingsFocusAnchor(focus);
  if (!anchorId) return;

  highlightedFocusId.value = anchorId;
  if (highlightTimer !== null) clearTimeout(highlightTimer);
  highlightTimer = setTimeout(() => {
    highlightedFocusId.value = '';
  }, 2400);

  nextTick(() => {
    const target = typeof document !== 'undefined' ? document.getElementById(anchorId) : null;
    target?.scrollIntoView?.({ behavior: 'smooth', block: 'center' });
  });
}

// 组件挂载时加载设置
onMounted(() => {
  loadSettings();
  if (pendingFocus.value) {
    applyPendingFocus();
    uiStore.clearSettingsModalFocus();
  }
});

watch(
  () => unref(isLoading),
  (loading, wasLoading) => {
    if (wasLoading && !loading && pendingFocus.value) {
      applyPendingFocus();
    }
  },
);

onUnmounted(() => {
  if (highlightTimer !== null) {
    clearTimeout(highlightTimer);
    highlightTimer = null;
  }
  uiStore.clearSettingsModalFocus();
});

const saveDisabled = computed(() => isSaving.value || hasWhitespace.value);

const handleSaveAndReturnStatus = async (): Promise<boolean> => {
  return handleSave();
};

function handleSettingsUpdate(nextSettings: AppSettingsConfig): void {
  if (isRef(settings)) {
    settings.value = nextSettings;
  } else if (settings && typeof settings === 'object') {
    Object.assign(settings, nextSettings);
  }
}

function handleDisguiseConfigUpdate(nextDisguise: DisguiseConfig): void {
  if (isRef(disguiseConfig)) {
    disguiseConfig.value = nextDisguise;
  } else if (disguiseConfig && typeof disguiseConfig === 'object') {
    Object.assign(disguiseConfig, nextDisguise);
  }
}

// 暴露 handleSave 与保存状态给父组件（SettingsModal）
defineExpose({
  handleSave: handleSaveAndReturnStatus,
  isSaving,
  saveDisabled,
});
</script>

<template>
  <div class="w-full bg-transparent">
    <SettingsContent
      v-model:activeTab="activeTab"
      :disguise-config="disguiseConfig"
      :export-backup="exportBackup"
      :handle-reset="handleReset"
      :has-whitespace="hasWhitespace"
      :highlighted-focus-id="highlightedFocusId"
      :import-backup="importBackup"
      :is-loading="isLoading"
      :is-saving="isSaving"
      :settings="settings"
      hide-footer
      in-modal
      @save="handleSave"
      @update:disguise-config="handleDisguiseConfigUpdate"
      @update:settings="handleSettingsUpdate"
    />
  </div>
</template>
