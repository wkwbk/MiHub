import { nextTick, onMounted, ref, watch, type Ref } from 'vue';
import { useHorizontalScrollFade } from '@/composables/useHorizontalScrollFade.js';

export function useScrollableTabs(activeTab: Ref<string>) {
  const wrapperRef = ref<HTMLElement | null>(null);
  const { scrollRef, canScrollLeft, canScrollRight, scrollFadeClass, updateScrollFade } = useHorizontalScrollFade({
    threshold: 4,
  });

  function syncScrollEl(): HTMLElement | null {
    const el =
      wrapperRef.value?.querySelector<HTMLElement>('[data-slot="tabs-list"]') ??
      wrapperRef.value?.querySelector<HTMLElement>('[role="tablist"]') ??
      null;
    if (scrollRef.value !== el) {
      scrollRef.value = el;
    }
    return el;
  }

  function centerActiveTab(behavior: ScrollBehavior = 'smooth'): void {
    const el = syncScrollEl();
    if (!el || el.scrollWidth <= el.clientWidth + 4) return;
    const activeEl = el.querySelector<HTMLElement>('[aria-selected="true"], [data-state="active"]');
    if (!activeEl) return;

    const elRect = el.getBoundingClientRect();
    const tabRect = activeEl.getBoundingClientRect();
    const currentCenterOffset = tabRect.left - elRect.left + tabRect.width / 2;
    const targetScrollLeft = el.scrollLeft + (currentCenterOffset - el.clientWidth / 2);
    const maxScroll = Math.max(0, el.scrollWidth - el.clientWidth);
    const clamped = Math.max(0, Math.min(maxScroll, targetScrollLeft));
    if (typeof el.scrollTo === 'function') {
      el.scrollTo({ left: clamped, behavior });
    } else {
      el.scrollLeft = clamped;
    }
    updateScrollFade();
  }

  onMounted(() => {
    void nextTick(() => {
      syncScrollEl();
      centerActiveTab('auto');
      updateScrollFade();
    });
  });

  watch(wrapperRef, () => {
    void nextTick(() => {
      syncScrollEl();
      updateScrollFade();
    });
  });

  watch(activeTab, () => {
    void nextTick(() => {
      centerActiveTab('smooth');
    });
  });

  return {
    wrapperRef,
    canScrollLeft,
    canScrollRight,
    scrollFadeClass,
    updateScrollHints: updateScrollFade,
    centerActiveTab,
  };
}
