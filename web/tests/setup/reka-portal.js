import { defineComponent, h, Teleport } from 'vue';
import { vi } from 'vitest';

// reka-ui's DialogPortal / AlertDialogPortal wrap an internal component named
// "Teleport" gated on useMounted(). In @vue/test-utils, `stubs: { Teleport: true }`
// matches that component name and replaces it with an empty stub (dropping slots),
// while synchronous mount() calls observe isMounted === false before nextTick().
// Forwarding directly to Vue's built-in Teleport keeps production primitives official
// while preserving standard VTU Teleport stubbing and synchronous test renders.
function createDirectPortal(name) {
  return defineComponent({
    name,
    props: {
      to: { type: [String, Object], default: 'body' },
      disabled: { type: Boolean, default: false },
      defer: { type: Boolean, default: false },
      forceMount: { type: Boolean, default: false },
    },
    setup(props, { slots }) {
      return () =>
        h(
          Teleport,
          {
            to: props.to || 'body',
            disabled: props.disabled,
            defer: props.defer,
          },
          slots.default ? slots.default() : undefined,
        );
    },
  });
}

vi.mock('reka-ui', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    DialogPortal: createDirectPortal('DialogPortal'),
    AlertDialogPortal: createDirectPortal('AlertDialogPortal'),
  };
});

// When unit tests mount Dialog/Modal components without attachTo: document.body,
// reka-ui's useHideOthers invokes aria-hidden on detached DOM nodes. aria-hidden then
// logs console.error('aria-hidden', target, 'in not contained inside', parent) which
// serializes happy-dom's entire Window/document tree (~23 MB / 500k+ lines of stderr)
// before returning null. Filter only this detached-mount diagnostic so real errors stay visible.
const rawConsoleError = console.error;
if (!rawConsoleError.__mihubAriaHiddenFiltered) {
  const filteredConsoleError = (...args) => {
    if (args[0] === 'aria-hidden' && typeof args[2] === 'string' && args[2].includes('not contained inside')) {
      return;
    }
    return rawConsoleError.apply(console, args);
  };
  filteredConsoleError.__mihubAriaHiddenFiltered = true;
  console.error = filteredConsoleError;
}
