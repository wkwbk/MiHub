import { defineAsyncComponent, type AsyncComponentLoader, type Component } from 'vue';
import AsyncPanelError from '@/components/ui/AsyncPanelError.vue';
import AsyncPanelFallback from '@/components/ui/AsyncPanelFallback.vue';
import { isChunkLoadError, shouldReloadForChunkError } from '@/utils/chunk-reload.js';
import { extractErrorMessage } from '@/utils/error-handler.js';

/**
 * Wrap a lazy panel/view loader with a zero-delay loading card, an error card,
 * and automatic chunk-load recovery so tab switches never flash blank.
 */
export function defineAsyncPanel<T extends Component = Component>(loader: AsyncComponentLoader<T>): T {
  return defineAsyncComponent({
    loader,
    loadingComponent: AsyncPanelFallback,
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
