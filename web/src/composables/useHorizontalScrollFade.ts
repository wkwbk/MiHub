import { computed, type MaybeRefOrGetter, nextTick, onBeforeUnmount, ref, toValue, watch, type WatchSource } from 'vue';

export interface UseHorizontalScrollFadeOptions {
  enabled?: MaybeRefOrGetter<boolean>;
  threshold?: number;
  deps?: WatchSource<unknown> | WatchSource<unknown>[] | null;
}

export function useHorizontalScrollFade(options: UseHorizontalScrollFadeOptions = {}) {
  const { enabled = true, threshold = 2, deps = null } = options;

  const scrollRef = ref<HTMLElement | null>(null);
  const canScrollLeft = ref(false);
  const canScrollRight = ref(false);

  let resizeObserver: ResizeObserver | null = null;
  let scrollListenerEl: HTMLElement | null = null;
  let rafId: number | null = null;

  const scheduleUpdateScrollFade = (): void => {
    if (typeof requestAnimationFrame === 'undefined') {
      updateScrollFade();
      return;
    }
    if (rafId !== null) return;
    rafId = requestAnimationFrame(() => {
      rafId = null;
      updateScrollFade();
    });
  };

  const updateScrollFade = (): void => {
    const el = scrollRef.value;
    if (!el || !toValue(enabled)) {
      canScrollLeft.value = false;
      canScrollRight.value = false;
      return;
    }

    const maxScrollLeft = el.scrollWidth - el.clientWidth;
    if (maxScrollLeft <= threshold) {
      canScrollLeft.value = false;
      canScrollRight.value = false;
      return;
    }

    canScrollLeft.value = el.scrollLeft > threshold;
    canScrollRight.value = maxScrollLeft - el.scrollLeft > threshold;
  };

  const cleanupObserver = (): void => {
    if (rafId !== null && typeof cancelAnimationFrame !== 'undefined') {
      cancelAnimationFrame(rafId);
      rafId = null;
    }
    if (scrollListenerEl) {
      scrollListenerEl.removeEventListener('scroll', scheduleUpdateScrollFade);
      scrollListenerEl = null;
    }
    if (resizeObserver) {
      resizeObserver.disconnect();
      resizeObserver = null;
    }
  };

  watch(
    [scrollRef, () => toValue(enabled)],
    ([el, isEnabled]) => {
      cleanupObserver();
      if (!el || !isEnabled) {
        canScrollLeft.value = false;
        canScrollRight.value = false;
        return;
      }

      scrollListenerEl = el;
      el.addEventListener('scroll', scheduleUpdateScrollFade, { passive: true });
      nextTick(updateScrollFade);

      if (typeof ResizeObserver !== 'undefined') {
        resizeObserver = new ResizeObserver(scheduleUpdateScrollFade);
        resizeObserver.observe(el);
      }
    },
    { flush: 'post', immediate: true },
  );

  if (deps) {
    watch(deps, () => {
      nextTick(updateScrollFade);
    });
  }

  onBeforeUnmount(cleanupObserver);

  const scrollFadeClass = computed(() => {
    if (canScrollLeft.value && canScrollRight.value) return 'scroll-fade-both';
    if (canScrollLeft.value) return 'scroll-fade-left';
    if (canScrollRight.value) return 'scroll-fade-right';
    return '';
  });

  return {
    scrollRef,
    canScrollLeft,
    canScrollRight,
    scrollFadeClass,
    updateScrollFade,
  };
}
