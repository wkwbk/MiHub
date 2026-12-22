import { computed, onMounted, ref, watch, type Component, type Ref } from 'vue';
import { useRoute, useRouter, type LocationQueryRaw } from 'vue-router';
import { useScrollableTabs } from '@/composables/useScrollableTabs.js';
import { scrollPrimaryContainerToTopIfScrolled } from '@/utils/desktop.js';
import { prefetchLoader, type PrefetchLoader } from '@/utils/prefetch.js';
import { readSessionPreference, writeSessionPreference } from '@/utils/local-preference.js';
import { bindElementRef } from '@/utils/template-ref.js';

export interface WorkspaceTabOption<T extends string = string> {
  id: T;
  labelKey?: string;
  label?: string;
  icon?: Component;
}

export interface UseWorkspaceTabsOptions<T extends string> {
  tabs: readonly T[];
  defaultTab: T;
  storageKey: string;
  activeTabRef?: Ref<T>;
  loaders?: Partial<Record<T, PrefetchLoader>>;
  clearSubQueryOnSwitch?: boolean;
  clearQueryKeysOnSwitch?: (nextTab: T) => readonly string[];
  syncOnMount?: boolean;
}

export function useWorkspaceTabs<T extends string>(options: UseWorkspaceTabsOptions<T>) {
  const route = useRoute();
  const router = useRouter();

  function resolveTab(raw: unknown): T | null {
    if (typeof raw !== 'string') return null;
    const lower = raw.trim().toLowerCase() as T;
    return options.tabs.includes(lower) ? lower : null;
  }

  function normalizeTab(raw: unknown): T {
    return resolveTab(raw) ?? options.defaultTab;
  }

  function resolveInitialTab(): T {
    return (
      resolveTab(route?.query?.tab) ??
      resolveTab(readSessionPreference(options.storageKey)) ??
      (options.activeTabRef ? resolveTab(options.activeTabRef.value) : null) ??
      options.defaultTab
    );
  }

  const activeTab = (options.activeTabRef ?? ref<T>(resolveInitialTab())) as Ref<T>;
  if (options.activeTabRef) {
    const resolved = resolveInitialTab();
    if (activeTab.value !== resolved) {
      activeTab.value = resolved;
    }
  }

  const activeTabString = computed(() => activeTab.value);
  const {
    wrapperRef: tabsWrapperRef,
    canScrollLeft,
    canScrollRight,
    scrollFadeClass,
    updateScrollHints,
  } = useScrollableTabs(activeTabString);
  const setTabsWrapperRef = bindElementRef(tabsWrapperRef);

  function syncTabToRoute(tab: T, { clearSubQuery = false } = {}): void {
    if (!router || typeof router.replace !== 'function' || !route) return;
    const rawQueryTab = typeof route.query?.tab === 'string' ? route.query.tab.trim().toLowerCase() : '';
    const currentQueryTab = resolveTab(rawQueryTab) ?? options.defaultTab;
    const clearKeys = options.clearQueryKeysOnSwitch?.(tab) ?? [];
    const hasSubQuery = Boolean(clearSubQuery && (route.query?.status || route.query?.focus));
    const hasClearedCustomKey = clearKeys.some((key) => Boolean(route.query?.[key]));
    const needsCanonicalDefault = tab === options.defaultTab && rawQueryTab !== '';
    if (currentQueryTab === tab && !needsCanonicalDefault && !hasSubQuery && !hasClearedCustomKey) {
      return;
    }

    const nextQuery: LocationQueryRaw = { ...route.query };
    if (clearSubQuery) {
      delete nextQuery.status;
      delete nextQuery.focus;
    }
    for (const key of clearKeys) {
      delete nextQuery[key];
    }
    if (tab === options.defaultTab) {
      delete nextQuery.tab;
    } else {
      nextQuery.tab = tab;
    }
    Promise.resolve(router.replace({ query: nextQuery })).catch(() => {});
  }

  if (options.syncOnMount !== false) {
    onMounted(() => {
      const queryTab = resolveTab(route?.query?.tab);
      if (queryTab) {
        activeTab.value = queryTab;
        writeSessionPreference(options.storageKey, queryTab);
      } else if (activeTab.value !== options.defaultTab) {
        syncTabToRoute(activeTab.value);
      }
    });
  }

  watch(
    () => route?.query?.tab,
    (newRawTab, oldRawTab) => {
      const nextTab = resolveTab(newRawTab);
      if (nextTab) {
        if (nextTab !== activeTab.value) {
          activeTab.value = nextTab;
        }
        writeSessionPreference(options.storageKey, nextTab);
        return;
      }

      if (oldRawTab !== undefined && newRawTab === undefined) {
        activeTab.value = options.defaultTab;
        writeSessionPreference(options.storageKey, options.defaultTab);
      }
    },
  );

  function handleTabChange(next: string | number): void {
    const resolved = normalizeTab(String(next));
    activeTab.value = resolved;
    writeSessionPreference(options.storageKey, resolved);
    syncTabToRoute(resolved, { clearSubQuery: options.clearSubQueryOnSwitch });
    scrollPrimaryContainerToTopIfScrolled();
  }

  function prefetchTab(tabId: string): void {
    const loader = options.loaders?.[tabId as T];
    if (loader) prefetchLoader(loader);
  }

  return {
    activeTab,
    tabsWrapperRef,
    setTabsWrapperRef,
    canScrollLeft,
    canScrollRight,
    scrollFadeClass,
    updateScrollHints,
    syncTabToRoute,
    handleTabChange,
    prefetchTab,
  };
}
