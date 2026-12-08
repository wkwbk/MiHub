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
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { Loader2, Save } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import SettingsLayout from '@/components/layout/SettingsLayout.vue';
import SettingsSidebar from '@/components/settings/SettingsSidebar.vue';
import { scheduleIdlePrefetch } from '@/utils/prefetch.js';
import type { BackupScope } from '@/composables/useBackupLogic.js';
import type { LocalBackupExportParams } from '@/lib/api.js';
import type { DisguiseConfig } from '@/composables/useSettingsLogic.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

/**
 * 设置界面的共享内容区。
 *
 * 将 section 列表、头部信息卡、加载态与保存按钮收敛到这里，与 SettingsView.vue 外壳配合。
 *
 * 注意：useSettingsLogic() 是工厂函数（每次调用创建独立的 ref 状态），
 * 所以数据一律由父组件通过 props 传入，本组件不再自行调用，避免出现两份状态。
 */
const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    activeTab: string;
    settings: AppSettingsConfig;
    disguiseConfig?: DisguiseConfig | Record<string, unknown>;
    isLoading?: boolean;
    isSaving?: boolean;
    hasWhitespace?: boolean;
    hasChanges?: boolean;
    /** 独立页面用 ?focus= 深链定位字段时高亮 */
    highlightedFocusId?: string;
    layoutClass?: string;
    exportBackup?:
      | ((options?: BackupScope | LocalBackupExportParams) => Promise<void>)
      | ((options?: BackupScope | LocalBackupExportParams) => unknown)
      | null;
    importBackup?: (() => void) | (() => unknown) | null;
    handleReset?: (() => Promise<void>) | (() => unknown) | null;
  }>(),
  {
    disguiseConfig: () => ({ pageType: 'default', redirectUrl: '' }),
    isLoading: false,
    isSaving: false,
    hasWhitespace: false,
    hasChanges: false,
    highlightedFocusId: '',
    layoutClass: 'h-full',
    exportBackup: null,
    importBackup: null,
    handleReset: null,
  },
);

const emit = defineEmits<{
  'update:activeTab': [value: string];
  'update:settings': [value: AppSettingsConfig];
  'update:disguiseConfig': [value: DisguiseConfig];
  'content-ready': [tab: string];
  save: [];
}>();

const activeTabModel = computed({
  get: () => props.activeTab,
  set: (value: string) => emit('update:activeTab', value),
});

const settingsModel = computed<AppSettingsConfig>({
  get: () => props.settings,
  set: (value: AppSettingsConfig) => emit('update:settings', value),
});

const disguiseConfigModel = computed<DisguiseConfig>({
  get: () => props.disguiseConfig as DisguiseConfig,
  set: (value: DisguiseConfig) => emit('update:disguiseConfig', value),
});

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
const visitedTabs = ref<Set<string>>(new Set(props.activeTab ? [props.activeTab] : []));
watch(
  () => props.activeTab,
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

const activeTabSectionKeys = computed<readonly SectionKey[]>(() => sectionKeysByTab[props.activeTab] ?? []);
const isActiveTabReady = computed(() => activeTabSectionKeys.value.every((key) => Boolean(resolvedSections[key])));
const hasActiveTabLoadError = computed(
  () => !isActiveTabReady.value && activeTabSectionKeys.value.some((key) => Boolean(failedSections[key])),
);
const showLoadingCard = computed(() => props.isLoading || (!isActiveTabReady.value && !hasActiveTabLoadError.value));

watch(showLoadingCard, (loading, wasLoading) => {
  if (wasLoading && !loading && !hasActiveTabLoadError.value) {
    emit('content-ready', props.activeTab);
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
  switch (props.activeTab) {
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

const saveDisabled = computed(() => props.isSaving || props.hasWhitespace || props.isLoading || !props.hasChanges);
const isMac = computed(
  () => typeof navigator !== 'undefined' && /mac|iphone|ipad/i.test(navigator.platform || navigator.userAgent),
);
const saveShortcutHint = computed(() => (isMac.value ? '⌘S' : 'Ctrl+S'));
const saveButtonTitle = computed(() => {
  if (props.hasWhitespace) return t('settings.noWhitespace');
  if (!props.hasChanges) return t('settings.noChanges');
  return `${t('settings.saveChanges')} (${saveShortcutHint.value})`;
});

function handleSaveClick(): void {
  if (props.isLoading || saveDisabled.value) return;
  emit('save');
}

function handleSaveShortcut(event: KeyboardEvent): void {
  if (!(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey) return;
  if (event.key.toLowerCase() !== 's') return;
  event.preventDefault();
  handleSaveClick();
}

let cancelSectionsPrefetch: () => void = () => {};

onMounted(() => {
  cancelSectionsPrefetch = scheduleIdlePrefetch(
    (Object.keys(sectionLoaders) as SectionKey[]).map((key) => () => loadSection(key)),
  );
  if (typeof window !== 'undefined') {
    window.addEventListener('keydown', handleSaveShortcut);
  }
});

onUnmounted(() => {
  cancelSectionsPrefetch();
  if (typeof window !== 'undefined') {
    window.removeEventListener('keydown', handleSaveShortcut);
  }
});
</script>

<template>
  <SettingsLayout :class="layoutClass">
    <template #sidebar>
      <SettingsSidebar v-model:activeTab="activeTabModel" />
    </template>

    <div
      v-if="showLoadingCard"
      class="text-center p-12 rounded-md border border-line bg-surface card-shadow"
      data-testid="settings-loading-card"
    >
      <Loader2 class="animate-spin h-6 w-6 text-fg-muted mx-auto mb-3" />
      <p class="text-xs text-fg-subtle">{{ t('settings.loading') }}</p>
    </div>

    <div
      v-else-if="hasActiveTabLoadError"
      class="text-center p-12 rounded-md border border-line bg-surface card-shadow"
      data-testid="settings-load-error-card"
    >
      <p class="text-xs text-fg-subtle mb-3">{{ t('settings.loadFailed') }}</p>
      <button
        class="h-7 px-3 rounded-md text-xs font-medium border border-line bg-surface text-fg hover:bg-hover hover:border-line-strong transition-colors cursor-pointer"
        type="button"
        @click="retryActiveTabSections"
      >
        {{ t('common.retry') }}
      </button>
    </div>

    <div
      v-if="!isLoading"
      v-show="!showLoadingCard && !hasActiveTabLoadError"
      :aria-label="currentTabLabel"
      class="flex flex-col gap-4 w-full"
      role="tabpanel"
    >
      <component
        :is="resolvedSections.basic"
        v-if="visitedTabs.has('basic') && resolvedSections.basic"
        v-show="activeTab === 'basic'"
        v-model:disguise-config="disguiseConfigModel"
        v-model:settings="settingsModel"
        :highlighted-focus-id="highlightedFocusId"
      />
      <component
        :is="resolvedSections.home"
        v-if="visitedTabs.has('home') && resolvedSections.home"
        v-show="activeTab === 'home'"
        v-model:settings="settingsModel"
      />
      <component
        :is="resolvedSections.global"
        v-if="visitedTabs.has('global') && resolvedSections.global"
        v-show="activeTab === 'global'"
        v-model:settings="settingsModel"
      />
      <component
        :is="resolvedSections.transform"
        v-if="visitedTabs.has('transform') && resolvedSections.transform"
        v-show="activeTab === 'transform'"
        v-model:settings="settingsModel"
      />
      <component
        :is="resolvedSections.service"
        v-if="visitedTabs.has('service') && resolvedSections.service"
        v-show="activeTab === 'service'"
        v-model:settings="settingsModel"
        :highlighted-focus-id="highlightedFocusId"
      />
      <component
        :is="resolvedSections['custom-page']"
        v-if="visitedTabs.has('custom-page') && resolvedSections['custom-page']"
        v-show="activeTab === 'custom-page'"
        v-model:settings="settingsModel"
        :is-active="activeTab === 'custom-page'"
        :is-saving="isSaving"
        :save-disabled="saveDisabled"
        @save="handleSaveClick"
      />
      <div
        v-if="visitedTabs.has('system') && resolvedSections['cloud-backup'] && resolvedSections.system"
        v-show="activeTab === 'system'"
        class="space-y-4"
      >
        <component :is="resolvedSections['cloud-backup']" v-model:settings="settingsModel" />
        <component
          :is="resolvedSections.system"
          v-model:settings="settingsModel"
          :exportBackup="exportBackup ?? undefined"
          :handleReset="handleReset ?? undefined"
          :importBackup="importBackup ?? undefined"
        />
      </div>
    </div>

    <template #footer>
      <div class="flex items-center gap-2 shrink-0">
        <button
          :class="
            saveDisabled
              ? 'bg-active border-line text-fg-subtle cursor-not-allowed opacity-60'
              : 'bg-surface border-line text-fg hover:bg-hover hover:border-line-strong shadow-[0_1px_2px_rgba(0,0,0,0.04)] cursor-pointer'
          "
          :disabled="saveDisabled"
          :title="saveButtonTitle"
          class="h-7 px-2.5 sm:px-3 rounded-md text-xs font-medium transition-colors inline-flex items-center justify-center gap-1.5 border whitespace-nowrap"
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
            class="hidden sm:inline ml-0.5 rounded bg-hover px-1 py-0.5 text-[10px] font-mono leading-none text-fg-muted"
          >
            {{ saveShortcutHint }}
          </kbd>
        </button>
      </div>
    </template>
  </SettingsLayout>
</template>
