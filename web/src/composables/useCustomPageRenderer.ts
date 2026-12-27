import { type ComputedRef, nextTick, onMounted, onUnmounted, type Ref, ref, watch } from 'vue';
import { scopeCustomPageCss } from '@/utils/custom-page-source.js';

export interface UseCustomPageRendererOptions {
  styleId: string;
  scopeSelector: string;
  css: Ref<string> | ComputedRef<string>;
  renderedHtml: ComputedRef<string>;
  containerRef: Ref<HTMLElement | null>;
}

/**
 * 统一管理自定义公共页与门户页的作用域样式表注入/卸载及 Teleport 就绪时序，
 * 并在实际 DOM 提交后检测真实存在的 [data-slot] 元素，避免正文文本误匹配或目标缺失崩溃。
 */
export function useCustomPageRenderer(options: UseCustomPageRendererOptions) {
  const { styleId, scopeSelector, css, renderedHtml, containerRef } = options;
  const disableTeleport = ref(false);
  const isReady = ref(false);
  const availableSlots = ref<Set<string>>(new Set());

  const removeStyles = (): void => {
    if (typeof document === 'undefined') return;
    const styleEl = document.getElementById(styleId);
    if (styleEl) {
      styleEl.remove();
    }
  };

  const injectStyles = (): void => {
    if (typeof document === 'undefined') return;
    let styleEl = document.getElementById(styleId);
    if (!styleEl) {
      styleEl = document.createElement('style');
      styleEl.id = styleId;
      document.head.appendChild(styleEl);
    }
    styleEl.textContent = scopeCustomPageCss(css.value, scopeSelector);
  };

  const refreshAvailableSlots = (): void => {
    const next = new Set<string>();
    const root = containerRef.value;
    if (root) {
      root.querySelectorAll('[data-slot]').forEach((el) => {
        const slotName = el.getAttribute('data-slot')?.trim();
        if (slotName) {
          next.add(slotName);
        }
      });
    }
    availableSlots.value = next;
  };

  const hasSlot = (name: string): boolean => availableSlots.value.has(name);

  watch(
    [renderedHtml, containerRef],
    async () => {
      isReady.value = false;
      availableSlots.value = new Set();
      await nextTick();
      refreshAvailableSlots();
      isReady.value = true;
    },
    { immediate: true },
  );

  onMounted(injectStyles);
  watch(css, injectStyles);
  onUnmounted(() => {
    disableTeleport.value = true;
    isReady.value = false;
    availableSlots.value = new Set();
    removeStyles();
  });

  return {
    disableTeleport,
    isReady,
    hasSlot,
  };
}
