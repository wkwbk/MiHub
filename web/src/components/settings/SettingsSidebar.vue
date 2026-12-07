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

const props = defineProps<{
  activeTab: string;
}>();

const emit = defineEmits<{
  'update:activeTab': [tabId: string];
}>();

// 分组结构：按「站点展示 / 数据与集成 / 系统维护」三组归类（移动端速查抽屉按组展示）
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
  <!-- 统一单行下划线标签栏（网页端与桌面客户端一致，移动端提供横向滚动与分类速查浮层） -->
  <div ref="mobileBarRef" class="flex items-center gap-1.5">
    <div class="relative flex-1 min-w-0 -mb-px">
      <div
        v-show="canScrollLeft"
        aria-hidden="true"
        class="pointer-events-none absolute inset-y-0 left-0 z-10 w-6 app-chrome-fade-left"
      ></div>

      <Tabs :model-value="activeTab" orientation="horizontal" @update:model-value="(val) => selectTab(String(val))">
        <TabsList
          ref="mobileScrollRef"
          :aria-label="t('settings.navLabel')"
          as="nav"
          variant="underline"
          class="flex flex-nowrap justify-start"
          data-testid="settings-tablist"
          @scroll.passive="updateScrollIndicators"
        >
          <TabsTrigger
            v-for="tab in flatTabs"
            :key="tab.id"
            :data-desktop-tab="tab.id"
            :data-mobile-tab="tab.id"
            :title="t(tab.descKey)"
            :value="tab.id"
            variant="underline"
            class="group shrink-0 px-2 sm:px-2.5"
          >
            <component
              :is="tab.icon"
              class="hidden sm:block h-3.5 w-3.5 shrink-0"
              stroke-width="1.75"
            />
            <span class="truncate">{{ t(tab.labelKey) }}</span>
          </TabsTrigger>
        </TabsList>
      </Tabs>

      <div
        v-show="canScrollRight"
        aria-hidden="true"
        class="pointer-events-none absolute inset-y-0 right-0 z-10 w-5 sm:w-7 app-chrome-fade-right"
      ></div>
    </div>

    <!-- 移动端全部分类速查按钮 -->
    <div class="sm:hidden shrink-0 flex items-center gap-1.5 py-1.5">
      <span aria-hidden="true" class="h-4 w-px bg-line/70"></span>
      <button
        :aria-expanded="isMobileMenuOpen"
        :aria-label="t('settings.allSections')"
        :class="
          isMobileMenuOpen
            ? 'bg-active text-fg border-line-strong'
            : 'border-line bg-surface text-fg-muted hover:bg-hover hover:text-fg hover:border-line-strong shadow-[0_1px_2px_rgba(0,0,0,0.04)]'
        "
        :title="t('settings.allSections')"
        class="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-colors"
        data-testid="settings-mobile-menu-trigger"
        type="button"
        @click="isMobileMenuOpen = !isMobileMenuOpen"
      >
        <LayoutGrid class="h-3.5 w-3.5" />
      </button>
    </div>

    <!-- 分组速查下拉面板（移动端） -->
    <Transition name="fade">
      <div
        v-if="isMobileMenuOpen"
        class="popover-surface sm:hidden absolute left-4 right-4 top-full mt-1.5 z-40 rounded-lg p-2 max-h-[70vh] overflow-y-auto"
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
</template>
