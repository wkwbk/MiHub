import { computed, onScopeDispose, ref, watch, type Ref } from 'vue';

export interface UseVirtualListOptions<T> {
  items: Ref<T[]>;
  itemHeight?: number;
  overscan?: number;
  threshold?: number;
}

export function useVirtualList<T>({ items, itemHeight = 49, overscan = 8, threshold = 60 }: UseVirtualListOptions<T>) {
  const containerRef = ref<HTMLElement | null>(null);
  const scrollTop = ref(0);
  const viewportHeight = ref(480);

  const listLength = computed(() => (Array.isArray(items.value) ? items.value.length : 0));
  const isVirtualized = computed(() => listLength.value > threshold);

  let resizeObserver: ResizeObserver | null = null;
  const disconnectResizeObserver = () => {
    if (resizeObserver) {
      resizeObserver.disconnect();
      resizeObserver = null;
    }
  };

  watch(
    containerRef,
    (el) => {
      disconnectResizeObserver();
      if (!el) return;
      if (el.clientHeight > 0) {
        viewportHeight.value = el.clientHeight;
      }
      if (typeof ResizeObserver !== 'undefined') {
        resizeObserver = new ResizeObserver((entries) => {
          const entryHeight = entries[0]?.contentRect?.height || el.clientHeight;
          if (entryHeight > 0) {
            viewportHeight.value = entryHeight;
          }
        });
        resizeObserver.observe(el);
      }
    },
    { flush: 'post', immediate: true },
  );

  onScopeDispose(() => {
    disconnectResizeObserver();
  });

  watch(listLength, (total) => {
    const effectiveHeight = containerRef.value?.clientHeight || viewportHeight.value || 480;
    const maxScrollTop = Math.max(0, total * itemHeight - effectiveHeight);
    if (scrollTop.value > maxScrollTop) {
      scrollTop.value = maxScrollTop;
      if (containerRef.value) {
        containerRef.value.scrollTop = maxScrollTop;
      }
    }
  });

  const windowRange = computed(() => {
    const total = listLength.value;
    if (!isVirtualized.value) {
      return { start: 0, end: total };
    }
    const effectiveHeight = containerRef.value?.clientHeight || viewportHeight.value || 480;
    const visibleCount = Math.max(1, Math.ceil(effectiveHeight / itemHeight));
    const maxStart = Math.max(0, total - visibleCount);
    const rawStart = Math.max(0, Math.floor(scrollTop.value / itemHeight) - overscan);
    const start = Math.min(rawStart, maxStart);
    const end = Math.min(total, start + visibleCount + overscan * 2);
    return { start, end };
  });

  const visibleItems = computed<T[]>(() => {
    const list = Array.isArray(items.value) ? items.value : [];
    if (!isVirtualized.value) return list;
    const { start, end } = windowRange.value;
    return list.slice(start, end);
  });

  const topSpacerHeight = computed(() => (isVirtualized.value ? windowRange.value.start * itemHeight : 0));
  const bottomSpacerHeight = computed(() =>
    isVirtualized.value ? Math.max(0, (listLength.value - windowRange.value.end) * itemHeight) : 0,
  );

  const handleScroll = (event?: Event): void => {
    const target = (event?.target as HTMLElement | null) || containerRef.value;
    if (!target) {
      scrollTop.value = 0;
      return;
    }
    scrollTop.value = target.scrollTop || 0;
  };

  return {
    containerRef,
    isVirtualized,
    visibleItems,
    topSpacerHeight,
    bottomSpacerHeight,
    handleScroll,
  };
}
