import { reactive, ref, type Ref, watch, type WatchSource } from 'vue';

/**
 * Tracks whether a modal trigger has ever become truthy.
 * Pairs with `defineAsyncComponent` + `v-if` so the async chunk is deferred
 * until first open while keeping the component mounted afterwards so Dialog
 * close transitions play smoothly.
 */
export function useEverOpened(source: WatchSource<unknown>): Readonly<Ref<boolean>> {
  const opened = ref(false);
  let stop: (() => void) | undefined;
  stop = watch(
    source,
    (value) => {
      if (value) {
        opened.value = true;
        stop?.();
      }
    },
    { immediate: true, flush: 'sync' },
  );
  if (opened.value) {
    stop();
  }
  return opened;
}

export function useLazyModals<T extends Record<string, WatchSource<unknown>>>(
  sources: T,
): Readonly<Record<keyof T, boolean>> {
  const state = reactive(
    Object.fromEntries(Object.keys(sources).map((key) => [key, false])) as Record<keyof T, boolean>,
  );
  for (const key of Object.keys(sources) as (keyof T)[]) {
    let stop: (() => void) | undefined;
    stop = watch(
      sources[key],
      (value) => {
        if (value) {
          (state as Record<keyof T, boolean>)[key] = true;
          stop?.();
        }
      },
      { immediate: true, flush: 'sync' },
    );
    if ((state as Record<keyof T, boolean>)[key]) {
      stop();
    }
  }
  return state as Readonly<Record<keyof T, boolean>>;
}
