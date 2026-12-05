<script setup lang="ts">
import { computed, markRaw, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import type { Component } from 'vue';
import { Check, FileText, Globe, Home, LayoutGrid, Server, Settings, SlidersHorizontal, Zap } from '@lucide/vue';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { useI18n } from '@/i18n/index.js';

interface SidebarTab {
  id: string;
  labelKey: string;
  descKey: string;
  icon: Component;
}

interface SidebarGroup {
  id: string;
  labelKey: string;
  tabs: SidebarTab[];
}

const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    activeTab: string;
    inModal?: boolean;
    horizontal?: boolean;
  }>(),
  {
    inModal: false,
    horizontal: false,
  },
);

const emit = defineEmits<{
  'update:activeTab': [tabId: string];
}>();

// 分组结构：按「站点展示 / 数据与集成 / 系统维护」三组归类，
// 桌面端提供分组标题与副标题说明，移动端提供单行横向标签栏 + 全部分类速查面板。
const tabGroups: SidebarGroup[] = [
  {
    id: 'site',
    labelKey: 'settings.groups.site',
    tabs: [
      {
        id: 'basic',
        labelKey: 'settings.tabs.basic',
        descKey: 'settings.tabDescriptions.basic',
        icon: markRaw(Settings),
      },
      {
        id: 'home',
        labelKey: 'settings.tabs.home',
        descKey: 'settings.tabDescriptions.home',
        icon: markRaw(Home),
      },
      {
        id: 'custom-page',
        labelKey: 'settings.tabs.customPage',
        descKey: 'settings.tabDescriptions.customPage',
        icon: markRaw(FileText),
      },
    ],
  },
  {
    id: 'data',
    labelKey: 'settings.groups.data',
    tabs: [
      {
        id: 'global',
        labelKey: 'settings.tabs.global',
        descKey: 'settings.tabDescriptions.global',
        icon: markRaw(Globe),
      },
      {
        id: 'transform',
        labelKey: 'settings.tabs.transform',
        descKey: 'settings.tabDescriptions.transform',
        icon: markRaw(SlidersHorizontal),
      },
      {
        id: 'service',
        labelKey: 'settings.tabs.service',
        descKey: 'settings.tabDescriptions.service',
        icon: markRaw(Zap),
      },
    ],
  },
  {
    id: 'maintenance',
    labelKey: 'settings.groups.maintenance',
    tabs: [
      {
        id: 'system',
        labelKey: 'settings.tabs.system',
        descKey: 'settings.tabDescriptions.system',
        icon: markRaw(Server),
      },
    ],
  },
];

const flatTabs = computed(() => tabGroups.flatMap((group) => group.tabs));

const mobileBarRef = ref<HTMLDivElement | null>(null);
const mobileScrollRef = ref<{ $el?: HTMLElement } | HTMLElement | null>(null);
const isMobileMenuOpen = ref(false);
const canScrollLeft = ref(false);
const canScrollRight = ref(false);

let resizeObserver: ResizeObserver | null = null;

function getMobileScrollEl(): HTMLElement | null {
  const target = mobileScrollRef.value;
  if (!target) return null;
  if (typeof HTMLElement !== 'undefined' && target instanceof HTMLElement) {
    return target;
  }
  return '$el' in target ? (target.$el ?? null) : null;
}

function selectTab(tabId: string) {
  isMobileMenuOpen.value = false;
  if (tabId !== props.activeTab) {
    emit('update:activeTab', tabId);
  }
}

function updateScrollIndicators() {
  const el = getMobileScrollEl();
  if (!el) return;
  const maxScrollLeft = el.scrollWidth - el.clientWidth;
  canScrollLeft.value = el.scrollLeft > 4;
  canScrollRight.value = maxScrollLeft - el.scrollLeft > 4;
}

function centerActiveMobileTab(behavior: ScrollBehavior = 'smooth') {
  const container = getMobileScrollEl();
  if (!container) return;
  const target = container.querySelector<HTMLElement>(`[data-mobile-tab="${props.activeTab}"]`);
  if (!target) return;

  const targetCenter = target.offsetLeft - (container.clientWidth - target.offsetWidth) / 2;
  const nextLeft = Math.max(0, Math.min(targetCenter, container.scrollWidth - container.clientWidth));
  if (typeof container.scrollTo === 'function') {
    container.scrollTo({ left: nextLeft, behavior });
  } else {
    container.scrollLeft = nextLeft;
  }
  updateScrollIndicators();
}

function handleDocumentPointerDown(event: PointerEvent) {
  if (!isMobileMenuOpen.value) return;
  if (mobileBarRef.value && !mobileBarRef.value.contains(event.target as Node | null)) {
    isMobileMenuOpen.value = false;
  }
}

function handleDocumentKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && isMobileMenuOpen.value) {
    isMobileMenuOpen.value = false;
  }
}

watch(
  () => props.activeTab,
  () => {
    nextTick(() => centerActiveMobileTab('smooth'));
  },
);

onMounted(() => {
  nextTick(() => {
    centerActiveMobileTab('auto');
    updateScrollIndicators();
  });

  const scrollEl = getMobileScrollEl();
  if (typeof ResizeObserver !== 'undefined' && scrollEl) {
    resizeObserver = new ResizeObserver(() => updateScrollIndicators());
    resizeObserver.observe(scrollEl);
  }

  if (typeof document !== 'undefined') {
    document.addEventListener('pointerdown', handleDocumentPointerDown);
    document.addEventListener('keydown', handleDocumentKeydown);
  }
});

onUnmounted(() => {
  resizeObserver?.disconnect?.();
  if (typeof document !== 'undefined') {
    document.removeEventListener('pointerdown', handleDocumentPointerDown);
    document.removeEventListener('keydown', handleDocumentKeydown);
  }
});
</script>

<template>
  <!-- 桌面客户端模式：顶部单行紧凑横向标签栏（与主侧边栏配合，避免双侧边栏嵌套） -->
  <Tabs
    v-if="horizontal"
    :model-value="activeTab"
    orientation="horizontal"
    @update:model-value="(val) => selectTab(String(val))"
  >
    <TabsList
      :aria-label="t('settings.navLabel')"
      as="nav"
      class="flex items-center gap-1 overflow-x-auto no-scrollbar py-0.5 border-0 bg-transparent p-0 rounded-none"
      data-testid="settings-desktop-tablist"
    >
      <TabsTrigger
        v-for="tab in flatTabs"
        :key="tab.id"
        :data-desktop-tab="tab.id"
        :title="t(tab.descKey)"
        :value="tab.id"
        class="shrink-0 whitespace-nowrap inline-flex items-center gap-1.5 px-2.5 py-1.5 text-xs font-medium rounded-md border border-transparent text-fg-muted hover:bg-hover hover:text-fg data-[state=active]:bg-active data-[state=active]:text-fg data-[state=active]:border-line-strong transition-colors"
      >
        <component
          :is="tab.icon"
          :class="activeTab === tab.id ? 'text-fg' : 'text-fg-subtle'"
          class="h-3.5 w-3.5 shrink-0"
        />
        <span>{{ t(tab.labelKey) }}</span>
      </TabsTrigger>
    </TabsList>
  </Tabs>

  <template v-else>
  <!-- 移动端：单行吸顶横向滑动标签栏 + 全部分类速查浮层（告别多行堆叠挤压） -->
  <div ref="mobileBarRef" class="md:hidden relative flex items-center gap-1.5">
    <div class="relative flex-1 min-w-0">
      <div
        v-show="canScrollLeft"
        :class="inModal ? 'from-elevated' : 'from-canvas'"
        aria-hidden="true"
        class="pointer-events-none absolute inset-y-0 left-0 z-10 w-5 bg-gradient-to-r to-transparent"
      ></div>

      <Tabs :model-value="activeTab" orientation="horizontal" @update:model-value="(val) => selectTab(String(val))">
        <TabsList
          ref="mobileScrollRef"
          :aria-label="t('settings.navLabel')"
          as="nav"
          class="flex items-center gap-1 overflow-x-auto no-scrollbar py-0.5 border-0 bg-transparent p-0 rounded-none"
          data-testid="settings-mobile-tablist"
          @scroll.passive="updateScrollIndicators"
        >
          <TabsTrigger
            v-for="tab in flatTabs"
            :key="tab.id"
            :data-mobile-tab="tab.id"
            :value="tab.id"
            class="shrink-0 whitespace-nowrap inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-md border border-transparent text-fg-muted hover:bg-hover hover:text-fg data-[state=active]:bg-active data-[state=active]:text-fg data-[state=active]:border-line-strong touch-target-min"
          >
            <component
              :is="tab.icon"
              :class="activeTab === tab.id ? 'text-fg' : 'text-fg-subtle'"
              class="h-3.5 w-3.5 shrink-0"
            />
            <span>{{ t(tab.labelKey) }}</span>
          </TabsTrigger>
        </TabsList>
      </Tabs>

      <div
        v-show="canScrollRight"
        :class="inModal ? 'from-elevated' : 'from-canvas'"
        aria-hidden="true"
        class="pointer-events-none absolute inset-y-0 right-0 z-10 w-6 bg-gradient-to-l to-transparent"
      ></div>
    </div>

    <!-- 移动端全部分类速查按钮 -->
    <div class="shrink-0 pl-1.5 border-l border-line">
      <button
        :aria-expanded="isMobileMenuOpen"
        :aria-label="t('settings.allSections')"
        :class="
          isMobileMenuOpen
            ? 'bg-active text-fg border-line-strong'
            : 'border-line bg-transparent text-fg-muted hover:bg-hover hover:text-fg'
        "
        :title="t('settings.allSections')"
        class="inline-flex h-8 w-8 items-center justify-center rounded-md border transition-colors touch-target-min"
        data-testid="settings-mobile-menu-trigger"
        type="button"
        @click="isMobileMenuOpen = !isMobileMenuOpen"
      >
        <LayoutGrid class="h-3.5 w-3.5" />
      </button>
    </div>

    <!-- 分组速查下拉面板 -->
    <Transition name="fade">
      <div
        v-if="isMobileMenuOpen"
        class="popover-surface absolute left-0 right-0 top-full mt-2 z-40 rounded-lg p-2 max-h-[70vh] overflow-y-auto"
        data-testid="settings-mobile-menu"
      >
        <div
          v-for="(group, groupIndex) in tabGroups"
          :key="group.id"
          :class="groupIndex > 0 ? 'mt-2 pt-2 border-t border-line-subtle' : ''"
        >
          <p class="px-2.5 py-1 text-xs font-semibold uppercase tracking-wider text-fg-subtle">
            {{ t(group.labelKey) }}
          </p>
          <div class="space-y-0.5">
            <button
              v-for="tab in group.tabs"
              :key="tab.id"
              :class="
                activeTab === tab.id
                  ? 'bg-active text-fg border border-line-strong'
                  : 'text-fg-muted border border-transparent hover:bg-hover hover:text-fg'
              "
              class="w-full flex items-center justify-between gap-3 px-2.5 py-2 rounded-md text-left transition-colors"
              type="button"
              @click="selectTab(tab.id)"
            >
              <span class="flex items-start gap-2.5 min-w-0">
                <component
                  :is="tab.icon"
                  :class="activeTab === tab.id ? 'text-fg' : 'text-fg-subtle'"
                  class="h-4 w-4 mt-0.5 shrink-0"
                />
                <span class="min-w-0">
                  <span class="block text-xs font-semibold leading-4 truncate">
                    {{ t(tab.labelKey) }}
                  </span>
                  <span
                    :class="activeTab === tab.id ? 'text-fg-muted' : 'text-fg-subtle'"
                    class="block mt-0.5 text-xs leading-snug truncate"
                  >
                    {{ t(tab.descKey) }}
                  </span>
                </span>
              </span>
              <Check v-if="activeTab === tab.id" class="h-3.5 w-3.5 shrink-0 text-fg" />
            </button>
          </div>
        </div>
      </div>
    </Transition>
  </div>

  <!-- 桌面端：分组垂直导航栏（带功能摘要与键盘方向键导航） -->
  <Tabs :model-value="activeTab" orientation="vertical" @update:model-value="(val) => selectTab(String(val))">
    <TabsList
      :aria-label="t('settings.navLabel')"
      as="nav"
      class="hidden md:flex md:flex-col md:items-stretch md:space-y-0.5 border-0 bg-transparent p-0 rounded-none"
      data-testid="settings-desktop-tablist"
    >
      <template v-for="(group, groupIndex) in tabGroups" :key="group.id">
        <p
          :class="groupIndex > 0 ? 'mt-3.5 pt-3 border-t border-line-subtle' : 'pt-1'"
          class="px-2.5 pb-1.5 text-xs font-semibold uppercase tracking-wider text-fg-subtle"
        >
          {{ t(group.labelKey) }}
        </p>
        <TabsTrigger
          v-for="tab in group.tabs"
          :key="tab.id"
          :data-desktop-tab="tab.id"
          :value="tab.id"
          class="group relative w-full justify-start items-start gap-2.5 px-2.5 py-2 text-left rounded-md border border-transparent text-fg-muted hover:bg-hover hover:text-fg data-[state=active]:bg-active data-[state=active]:text-fg data-[state=active]:border-line-strong"
        >
          <component
            :is="tab.icon"
            :class="activeTab === tab.id ? 'text-fg' : 'text-fg-subtle group-hover:text-fg-muted'"
            class="mt-0.5 h-4 w-4 shrink-0 transition-colors"
          />
          <span class="min-w-0 flex-1">
            <span class="block text-xs font-semibold leading-4 truncate">
              {{ t(tab.labelKey) }}
            </span>
            <span
              :class="activeTab === tab.id ? 'text-fg-muted' : 'text-fg-subtle group-hover:text-fg-muted'"
              class="block mt-0.5 text-xs leading-snug truncate"
            >
              {{ t(tab.descKey) }}
            </span>
          </span>
        </TabsTrigger>
      </template>
    </TabsList>
  </Tabs>
  </template>
</template>
