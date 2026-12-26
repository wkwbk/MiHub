import { defineAsyncComponent, defineComponent, h, type AsyncComponentLoader, type Component } from 'vue';
import AsyncPanelError from '@/components/ui/AsyncPanelError.vue';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import { useI18n } from '@/i18n/index.js';
import { isChunkLoadError, shouldReloadForChunkError } from '@/utils/chunk-reload.js';
import { extractErrorMessage } from '@/utils/error-handler.js';

export type TabSkeletonVariant = 'overview' | 'analytics' | 'logs' | 'cards' | 'table' | 'settings';

export interface DefineAsyncPanelOptions {
  skeleton?: TabSkeletonVariant;
  columns?: 2 | 3;
  filterRows?: 1 | 2;
}

/**
 * Wrap a lazy panel/view loader with a zero-delay full-page loading skeleton, an error card,
 * and automatic chunk-load recovery so tab switches never flash blank or jump.
 */
export function defineAsyncPanel<T extends Component = Component>(
  loader: AsyncComponentLoader<T>,
  options?: DefineAsyncPanelOptions,
): T {
  const variant = options?.skeleton ?? 'cards';
  const columns = options?.columns ?? 2;
  const filterRows = options?.filterRows ?? 1;

  const loadingComponent = defineComponent({
    name: `AsyncPanelSkeleton_${variant}`,
    setup() {
      const { t } = useI18n();
      return () =>
        h(TabSkeleton, {
          variant,
          columns,
          filterRows,
          label: t('common.loading'),
          'data-testid': 'async-panel-loading',
        });
    },
  });

  const effectiveLoader: AsyncComponentLoader<T> = () => loader();

  return defineAsyncComponent({
    loader: effectiveLoader,
    loadingComponent,
    errorComponent: AsyncPanelError,
    delay: 0,
    onError(error, _retry, fail) {
      if (isChunkLoadError(extractErrorMessage(error)) && shouldReloadForChunkError()) {
        window.location.reload();
        return;
      }
      fail();
    },
  });
}
