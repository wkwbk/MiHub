<script lang="ts">
import { markRaw, shallowReactive, type Component } from 'vue';
import { isChunkLoadError, shouldReloadForChunkError } from '@/utils/chunk-reload.js';

type SectionKey = 'basic' | 'home' | 'global' | 'transform' | 'service' | 'custom-page' | 'cloud-backup' | 'system';

type SectionModule = { default?: Component } | Component;
type SectionLoader = () => Promise<SectionModule>;

const sectionLoaders: Record<SectionKey, SectionLoader> = {
  basic: () => import('@/components/settings/sections/BasicSettings.vue'),
  home: () => import('@/components/settings/sections/HomeSettings.vue'),
  global: () => import('@/components/settings/sections/GlobalSettings.vue'),
  transform: () => import('@/components/settings/sections/TransformSettings.vue'),
  service: () => import('@/components/settings/sections/ServiceSettings.vue'),
  'custom-page': () => import('@/components/settings/sections/CustomPagesSettings.vue'),
  'cloud-backup': () => import('@/components/settings/sections/CloudBackupSettings.vue'),
  system: () => import('@/components/settings/sections/SystemSettings.vue'),
};

const sectionKeysByTab: Record<string, readonly SectionKey[]> = {
  basic: ['basic'],
  home: ['home'],
  global: ['global'],
  transform: ['transform'],
  service: ['service'],
  'custom-page': ['custom-page'],
  system: ['cloud-backup', 'system'],
};

const resolvedSections = shallowReactive<Partial<Record<SectionKey, Component>>>({});
const failedSections = shallowReactive<Partial<Record<SectionKey, boolean>>>({});
const pendingSectionLoads = new Map<SectionKey, Promise<Component | null>>();

function unwrapSectionModule(mod: SectionModule): Component | null {
  if (!mod) return null;
  if (typeof mod === 'object' && 'default' in mod && mod.default) {
    return markRaw(mod.default);
  }
  return markRaw(mod as Component);
}

function loadSection(key: SectionKey): Promise<Component | null> {
  if (resolvedSections[key]) {
    return Promise.resolve(resolvedSections[key]!);
  }
  const existing = pendingSectionLoads.get(key);
  if (existing) return existing;

  failedSections[key] = false;
  const promise = Promise.resolve()
    .then(() => sectionLoaders[key]())
    .then((mod) => {
      const comp = unwrapSectionModule(mod);
      if (comp) {
        resolvedSections[key] = comp;
      }
      return comp;
    })
    .catch((error) => {
      if (isChunkLoadError(error) && shouldReloadForChunkError()) {
        window.location.reload();
        return null;
      }
      failedSections[key] = true;
      return null;
    })
    .finally(() => {
      pendingSectionLoads.delete(key);
    });

  pendingSectionLoads.set(key, promise);
  return promise;
}
</script>

<script lang="ts" setup>
import { computed, nextTick, onMounted, onUnmounted, ref, unref, watch } from 'vue';
import { type LocationQueryRaw, useRoute, useRouter } from 'vue-router';
import { Loader2, Save } from '@lucide/vue';
import WorkspaceTopBar from '@/components/layout/WorkspaceTopBar.vue';
import SettingsSidebar from '@/components/settings/SettingsSidebar.vue';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import { useSettingsLogic } from '@/composables/useSettingsLogic.js';
import { useI18n } from '@/i18n/index.js';
import {
  resolveSettingsFocusAnchor,
  resolveSettingsFocusTab,
  resolveSettingsTab,
  SETTINGS_ACTIVE_TAB_STORAGE_KEY,
} from '@/utils/dashboard-deeplink.js';
import { scrollPrimaryContainerToTopIfScrolled } from '@/utils/desktop.js';
import { scheduleIdlePrefetch } from '@/utils/prefetch.js';
import { readSessionPreference, writeSessionPreference } from '@/utils/local-preference.js';

const { t } = useI18n();
const {
  settings,
  disguiseConfig,
  isLoading,
  isSaving,
  hasWhitespace,
  hasChanges,
  loadSettings,
  handleSave,
  handleReset,
  exportBackup,
} = useSettingsLogic({ initialLoading: true });

const route = useRoute();
const router = useRouter();

function resolveInitialTab(): string {
  const focusTab = resolveSettingsFocusTab(route.query?.focus);
  if (focusTab) return focusTab;

  const queryTab = resolveSettingsTab(route.query?.tab);
  if (queryTab) return queryTab;

  const rememberedTab = resolveSettingsTab(readSessionPreference(SETTINGS_ACTIVE_TAB_STORAGE_KEY));
  if (rememberedTab) return rememberedTab;

  return 'basic';
}

const activeTab = ref<string>(resolveInitialTab());

function syncTabToRoute(tabId: string): void {
  const currentQueryTab = resolveSettingsTab(route.query?.tab) || 'basic';
  const hasFocus = Boolean(route.query?.focus);
  if (!hasFocus && currentQueryTab === tabId) return;

  const nextQuery: LocationQueryRaw = { ...route.query };
  delete nextQuery.focus;
  if (tabId === 'basic') {
    delete nextQuery.tab;
  } else {
    nextQuery.tab = tabId;
  }

  Promise.resolve(router.replace({ query: nextQuery })).catch(() => {});
}

function handleActiveTabUpdate(nextTab: string): void {
  const resolved = resolveSettingsTab(nextTab) || 'basic';
  activeTab.value = resolved;
  writeSessionPreference(SETTINGS_ACTIVE_TAB_STORAGE_KEY, resolved);
  syncTabToRoute(resolved);
  scrollPrimaryContainerToTopIfScrolled();
}

// Dashboard deep links can land here with `?focus=<anchor>` to highlight a setting control.
const highlightedFocusId = ref('');
let highlightTimer: ReturnType<typeof setTimeout> | null = null;

function applyFocusFromQuery(): boolean {
  const focus = route.query?.focus;
  const tab = resolveSettingsFocusTab(focus);
  if (!tab) return false;

  activeTab.value = tab;
  writeSessionPreference(SETTINGS_ACTIVE_TAB_STORAGE_KEY, tab);

  const anchorId = resolveSettingsFocusAnchor(focus);
  if (!anchorId) return true;

  highlightedFocusId.value = anchorId;
  if (highlightTimer !== null) clearTimeout(highlightTimer);
  highlightTimer = setTimeout(() => {
    highlightedFocusId.value = '';
  }, 2400);

  nextTick(() => {
    const target = typeof document !== 'undefined' ? document.getElementById(anchorId) : null;
    target?.scrollIntoView?.({ behavior: 'smooth', block: 'center' });
  });

  return true;
}

function syncStateOnEnter() {
  if (applyFocusFromQuery()) return;

  const queryTab = resolveSettingsTab(route.query?.tab);
  if (queryTab) {
    activeTab.value = queryTab;
    writeSessionPreference(SETTINGS_ACTIVE_TAB_STORAGE_KEY, queryTab);
    return;
  }

  if (activeTab.value !== 'basic') {
    syncTabToRoute(activeTab.value);
  }
}

function ensureTabSectionsLoaded(tab: string): void {
  const keys = sectionKeysByTab[tab];
  if (!keys) return;
  for (const key of keys) {
    void loadSection(key);
  }
}

// 仅在首次访问对应 tab 时才挂载该分区组件，后续切换通过 v-show 保留内部状态；
// 同时立即预加载当前激活 tab 的异步 chunk，与 /api/settings 请求并行，
// 且保持加载态卡片直到数据与当前分区组件都就绪后再原子切换，避免中间闪现空白背景
const visitedTabs = ref<Set<string>>(new Set(activeTab.value ? [activeTab.value] : []));
watch(
  activeTab,
  (tab) => {
    if (!tab) return;
    ensureTabSectionsLoaded(tab);
    if (!visitedTabs.value.has(tab)) {
      const next = new Set(visitedTabs.value);
      next.add(tab);
      visitedTabs.value = next;
    }
  },
  { immediate: true },
);

const activeTabSectionKeys = computed<readonly SectionKey[]>(() => sectionKeysByTab[activeTab.value] ?? []);
const isActiveTabReady = computed(() => activeTabSectionKeys.value.every((key) => Boolean(resolvedSections[key])));
const hasActiveTabLoadError = computed(
  () => !isActiveTabReady.value && activeTabSectionKeys.value.some((key) => Boolean(failedSections[key])),
);
const showLoadingCard = computed(() => unref(isLoading) || (!isActiveTabReady.value && !hasActiveTabLoadError.value));

watch(showLoadingCard, (loading, wasLoading) => {
  if (wasLoading && !loading && !hasActiveTabLoadError.value && resolveSettingsFocusTab(route.query?.focus)) {
    applyFocusFromQuery();
  }
});

function retryActiveTabSections(): void {
  for (const key of activeTabSectionKeys.value) {
    if (!resolvedSections[key]) {
      void loadSection(key);
    }
  }
}

const currentTabLabel = computed(() => {
  switch (activeTab.value) {
    case 'basic':
      return t('settings.tabs.basic');
    case 'home':
      return t('settings.tabs.home');
    case 'global':
      return t('settings.tabs.global');
    case 'transform':
      return t('settings.tabs.transform');
    case 'service':
      return t('settings.tabs.service');
    case 'custom-page':
      return t('settings.tabs.customPage');
    case 'system':
      return t('settings.tabs.system');
    default:
      return t('settings.title');
  }
});

const saveDisabled = computed(() =>
  Boolean(unref(isSaving) || unref(hasWhitespace) || unref(isLoading) || !unref(hasChanges)),
);
const isMac = computed(
  () => typeof navigator !== 'undefined' && /mac|iphone|ipad/i.test(navigator.platform || navigator.userAgent),
);
const saveShortcutHint = computed(() => (isMac.value ? '⌘S' : 'Ctrl+S'));
const saveButtonTitle = computed(() => {
  if (unref(hasWhitespace)) return t('settings.noWhitespace');
  if (!unref(hasChanges)) return t('settings.noChanges');
  return `${t('settings.saveChanges')} (${saveShortcutHint.value})`;
});

function handleSaveClick(): void {
  if (unref(isLoading) || saveDisabled.value) return;
  void handleSave();
}

function handleSaveShortcut(event: KeyboardEvent): void {
  if (!(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey) return;
  if (event.key.toLowerCase() !== 's') return;
  event.preventDefault();
  handleSaveClick();
}

let cancelSectionsPrefetch: () => void = () => {};

onMounted(() => {
  void loadSettings();
  syncStateOnEnter();
  cancelSectionsPrefetch = scheduleIdlePrefetch(
    (Object.keys(sectionLoaders) as SectionKey[]).map((key) => () => loadSection(key)),
  );
  if (typeof window !== 'undefined') {
    window.addEventListener('keydown', handleSaveShortcut);
  }
});

watch(
  () => unref(isLoading),
  (loading, wasLoading) => {
    if (wasLoading && !loading && resolveSettingsFocusTab(route.query?.focus)) {
      applyFocusFromQuery();
    }
  },
);

watch(
  () => route.query.focus,
  () => {
    applyFocusFromQuery();
  },
);

watch(
  () => route.query.tab,
  (newRawTab, oldRawTab) => {
    if (resolveSettingsFocusTab(route.query?.focus)) return;

    const nextTab = resolveSettingsTab(newRawTab);
    if (nextTab) {
      activeTab.value = nextTab;
      writeSessionPreference(SETTINGS_ACTIVE_TAB_STORAGE_KEY, nextTab);
      return;
    }

    if (oldRawTab !== undefined && newRawTab === undefined) {
      activeTab.value = 'basic';
      writeSessionPreference(SETTINGS_ACTIVE_TAB_STORAGE_KEY, 'basic');
    }
  },
);

onUnmounted(() => {
  if (highlightTimer !== null) clearTimeout(highlightTimer);
  cancelSectionsPrefetch();
  if (typeof window !== 'undefined') {
    window.removeEventListener('keydown', handleSaveShortcut);
  }
});

defineExpose({
  activeTab,
  highlightedFocusId,
});
</script>

<template>
  <div class="w-full relative h-full">
    <WorkspaceTopBar actions-test-id="settings-footer" data-testid="settings-topbar">
      <div class="min-w-0 max-w-full flex-1">
        <SettingsSidebar :active-tab="activeTab" @update:active-tab="handleActiveTabUpdate" />
      </div>
      <template #actions>
        <div class="flex items-center gap-2 shrink-0">
          <button
            :class="
              saveDisabled
                ? 'bg-active border-line text-fg-subtle cursor-not-allowed opacity-60'
                : 'bg-surface border-line text-fg hover:bg-hover hover:border-line-strong shadow-[0_1px_2px_rgba(0,0,0,0.04)] cursor-pointer'
            "
            :disabled="saveDisabled"
            :title="saveButtonTitle"
            class="h-(--mihub-nav-track-height) px-2.5 sm:px-3 rounded-md text-xs font-medium transition-colors inline-flex items-center justify-center gap-1.5 border whitespace-nowrap"
            data-testid="settings-save-button"
            type="button"
            @click="handleSaveClick"
          >
            <Loader2 v-if="isSaving" class="animate-spin h-3.5 w-3.5 text-fg-subtle" />
            <Save v-else class="h-3.5 w-3.5 text-fg-muted shrink-0" />
            <span class="sm:hidden">{{ isSaving ? t('settings.saving') : t('actions.save') }}</span>
            <span class="hidden sm:inline">{{ isSaving ? t('settings.saving') : t('settings.saveChanges') }}</span>
            <kbd
              v-if="!isSaving"
              class="hidden sm:inline ml-0.5 rounded-sm bg-hover px-1 py-0.5 text-[10px] font-mono leading-none text-fg-muted"
            >
              {{ saveShortcutHint }}
            </kbd>
          </button>
        </div>
      </template>
    </WorkspaceTopBar>

    <div class="app-page-container app-page-top min-w-0 relative">
      <div class="contain-[layout_style]">
        <TabSkeleton
          v-if="showLoadingCard"
          :label="t('settings.loading')"
          data-testid="settings-loading-card"
          variant="settings"
        />

        <div v-else-if="hasActiveTabLoadError" class="bezel-card" data-testid="settings-load-error-card">
          <div class="bezel-card-inner text-center p-12">
            <p class="text-xs text-fg-subtle mb-3">{{ t('settings.loadFailed') }}</p>
            <button
              class="h-7 px-3 rounded-md text-xs font-medium border border-line bg-surface text-fg hover:bg-hover hover:border-line-strong transition-colors cursor-pointer"
              type="button"
              @click="retryActiveTabSections"
            >
              {{ t('common.retry') }}
            </button>
          </div>
        </div>

        <div
          v-if="!isLoading"
          v-show="!showLoadingCard && !hasActiveTabLoadError"
          :aria-label="currentTabLabel"
          class="flex flex-col gap-4 w-full"
          role="tabpanel"
        >
          <Transition name="tab-enter">
            <component
              :is="resolvedSections.basic"
              v-if="visitedTabs.has('basic') && resolvedSections.basic"
              v-show="activeTab === 'basic'"
              v-model:disguise-config="disguiseConfig"
              v-model:settings="settings"
              :highlighted-focus-id="highlightedFocusId"
            />
          </Transition>
          <Transition name="tab-enter">
            <component
              :is="resolvedSections.home"
              v-if="visitedTabs.has('home') && resolvedSections.home"
              v-show="activeTab === 'home'"
              v-model:settings="settings"
            />
          </Transition>
          <Transition name="tab-enter">
            <component
              :is="resolvedSections.global"
              v-if="visitedTabs.has('global') && resolvedSections.global"
              v-show="activeTab === 'global'"
              v-model:settings="settings"
              :highlighted-focus-id="highlightedFocusId"
            />
          </Transition>
          <Transition name="tab-enter">
            <component
              :is="resolvedSections.transform"
              v-if="visitedTabs.has('transform') && resolvedSections.transform"
              v-show="activeTab === 'transform'"
              v-model:settings="settings"
            />
          </Transition>
          <Transition name="tab-enter">
            <component
              :is="resolvedSections.service"
              v-if="visitedTabs.has('service') && resolvedSections.service"
              v-show="activeTab === 'service'"
              v-model:settings="settings"
              :highlighted-focus-id="highlightedFocusId"
            />
          </Transition>
          <Transition name="tab-enter">
            <component
              :is="resolvedSections['custom-page']"
              v-if="visitedTabs.has('custom-page') && resolvedSections['custom-page']"
              v-show="activeTab === 'custom-page'"
              v-model:settings="settings"
              :is-active="activeTab === 'custom-page'"
              :is-saving="isSaving"
              :save-disabled="saveDisabled"
              @save="handleSaveClick"
            />
          </Transition>
          <Transition name="tab-enter">
            <div
              v-if="visitedTabs.has('system') && resolvedSections['cloud-backup'] && resolvedSections.system"
              v-show="activeTab === 'system'"
              class="space-y-4"
            >
              <component :is="resolvedSections['cloud-backup']" v-model:settings="settings" />
              <component
                :is="resolvedSections.system"
                v-model:settings="settings"
                :exportBackup="exportBackup ?? undefined"
                :handleReset="handleReset ?? undefined"
              />
            </div>
          </Transition>
        </div>
      </div>
    </div>
  </div>
</template>
