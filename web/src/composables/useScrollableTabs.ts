import { nextTick, onMounted, onUnmounted, ref, type Ref, watch } from 'vue';

export function useScrollableTabs(activeTab: Ref<string>) {
  const wrapperRef = ref<HTMLElement | null>(null);
  const canScrollLeft = ref(false);
  const canScrollRight = ref(false);

  let resizeObserver: ResizeObserver | null = null;
  let observedScrollEl: HTMLElement | null = null;

  function getScrollEl(): HTMLElement | null {
    return wrapperRef.value?.querySelector<HTMLElement>('[data-slot="tabs-list"]') || null;
  }

  function updateScrollHints() {
    const el = getScrollEl();
    if (!el) {
      canScrollLeft.value = false;
      canScrollRight.value = false;
      return;
    }
    const maxScroll = el.scrollWidth - el.clientWidth;
    canScrollLeft.value = maxScroll > 2 && el.scrollLeft > 4;
    canScrollRight.value = maxScroll > 2 && el.scrollLeft < maxScroll - 4;
  }

  function centerActiveTab(smooth = true) {
    const el = getScrollEl();
    if (!el) return;
    const activeEl = el.querySelector<HTMLElement>('[data-state="active"]');
    if (activeEl && typeof activeEl.scrollIntoView === 'function') {
      activeEl.scrollIntoView({
        behavior: smooth ? 'smooth' : 'auto',
        inline: 'center',
        block: 'nearest',
      });
    }
    updateScrollHints();
  }

  watch(activeTab, () => {
    void nextTick(() => {
      centerActiveTab(true);
    });
  });

  onMounted(() => {
    const el = getScrollEl();
    observedScrollEl = el;
    el?.addEventListener('scroll', updateScrollHints, { passive: true });
    if (typeof window !== 'undefined') {
      window.addEventListener('resize', updateScrollHints);
    }
    if (el && typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(() => {
        updateScrollHints();
      });
      resizeObserver.observe(el);
    }
    void nextTick(() => {
      centerActiveTab(false);
    });
  });

  onUnmounted(() => {
    observedScrollEl?.removeEventListener('scroll', updateScrollHints);
    observedScrollEl = null;
    if (typeof window !== 'undefined') {
      window.removeEventListener('resize', updateScrollHints);
    }
    resizeObserver?.disconnect();
    resizeObserver = null;
  });

  return {
    wrapperRef,
    canScrollLeft,
    canScrollRight,
    updateScrollHints,
    centerActiveTab,
  };
}
