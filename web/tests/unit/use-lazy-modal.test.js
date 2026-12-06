import { describe, expect, it } from 'vitest';
import { ref } from 'vue';
import { useEverOpened, useLazyModals } from '@/composables/useLazyModal.js';

describe('useLazyModal', () => {
  it('useEverOpened stays false until first truthy value, then remains true after closing', () => {
    const open = ref(false);
    const mounted = useEverOpened(open);

    expect(mounted.value).toBe(false);

    open.value = true;
    expect(mounted.value).toBe(true);

    open.value = false;
    expect(mounted.value).toBe(true);
  });

  it('useEverOpened initializes to true when source is already truthy', () => {
    const open = ref(true);
    const mounted = useEverOpened(open);

    expect(mounted.value).toBe(true);

    open.value = false;
    expect(mounted.value).toBe(true);
  });

  it('useLazyModals tracks multiple refs and getter sources independently', () => {
    const showA = ref(false);
    const showB = ref(false);
    const showC = ref(false);

    const lazy = useLazyModals({
      a: showA,
      bc: () => showB.value || showC.value,
    });

    expect(lazy.a).toBe(false);
    expect(lazy.bc).toBe(false);

    showC.value = true;
    expect(lazy.a).toBe(false);
    expect(lazy.bc).toBe(true);

    showC.value = false;
    expect(lazy.bc).toBe(true);

    showA.value = true;
    expect(lazy.a).toBe(true);
    showA.value = false;
    expect(lazy.a).toBe(true);
  });
});
