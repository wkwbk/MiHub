import { getActivePinia, type Pinia } from 'pinia';

const piniaResetHooks = new WeakMap<Pinia, Set<() => void>>();
const fallbackResetHooks = new Set<() => void>();

function getHookSet(): Set<() => void> {
  const pinia = getActivePinia();
  if (!pinia) {
    return fallbackResetHooks;
  }
  let hooks = piniaResetHooks.get(pinia);
  if (!hooks) {
    hooks = new Set<() => void>();
    piniaResetHooks.set(pinia, hooks);
  }
  return hooks;
}

export function registerCacheResetHook(fn: () => void): void {
  getHookSet().add(fn);
}

export function runCacheResetHooks(): void {
  for (const fn of getHookSet()) {
    fn();
  }
}
