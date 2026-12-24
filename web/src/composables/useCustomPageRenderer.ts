import { type ComputedRef, nextTick, onMounted, onUnmounted, type Ref, ref, watch } from 'vue';
import { sanitizeCustomPageCss } from '@/utils/custom-page-source.js';

export interface UseCustomPageRendererOptions {
  styleId: string;
  css: Ref<string> | ComputedRef<string>;
  renderedHtml: ComputedRef<string>;
}

/**
 * 统一管理自定义公共页与门户页的样式表注入/卸载及 Teleport 就绪时序，
 * 避免父级模板 DOM 尚未挂载前 Teleport 目标缺失导致警告。
 */
export function useCustomPageRenderer(options: UseCustomPageRendererOptions) {
  const { styleId, css, renderedHtml } = options;
  const disableTeleport = ref(false);
  const isReady = ref(false);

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
    styleEl.textContent = sanitizeCustomPageCss(css.value);
  };

  const hasSlot = (name: string): boolean => renderedHtml.value.includes(`data-slot="${name}"`);

  watch(
    renderedHtml,
    async () => {
      isReady.value = false;
      await nextTick();
      isReady.value = true;
    },
    { immediate: true },
  );

  onMounted(injectStyles);
  watch(css, injectStyles);
  onUnmounted(() => {
    disableTeleport.value = true;
    isReady.value = false;
    removeStyles();
  });

  return {
    disableTeleport,
    isReady,
    hasSlot,
  };
}
