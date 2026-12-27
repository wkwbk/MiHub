import type { Ref } from 'vue';
import type { DeleteRecordPayload, MutationResult } from './types.js';
import { restoreOrderFromBaseline } from './serialization.js';

/** Manages keyed serial mutation queues, baseline snapshots, rollbacks, and in-flight delete deduplication. */
export function createDataStoreMutationController() {
  const mutationChains = new Map<string, Promise<unknown>>();
  const mutationSeq = new Map<string, number>();
  const baselineFieldsByKey = new Map<string, Record<string, unknown>>();
  const baselineOrderByKey = new Map<string, string[]>();
  const inFlightDeletes = new Set<string>();
  const inFlightDeletePromises = new Map<string, Promise<MutationResult<DeleteRecordPayload>>>();

  function enqueueKeyedMutation<T>(key: string, runner: (isLatest: () => boolean) => Promise<T>): Promise<T> {
    const seq = (mutationSeq.get(key) || 0) + 1;
    mutationSeq.set(key, seq);
    const isLatest = () => mutationSeq.get(key) === seq;
    const prev = mutationChains.get(key) ?? Promise.resolve();
    const next = prev.then(
      () => runner(isLatest),
      () => runner(isLatest),
    );
    const settled = next.then(
      () => undefined,
      () => undefined,
    );
    mutationChains.set(key, settled);
    void settled.then(() => {
      if (mutationChains.get(key) === settled && isLatest()) {
        mutationChains.delete(key);
      }
    });
    return next;
  }

  function recordFieldBaseline<T extends Record<string, unknown>>(
    key: string,
    currentRecord: T | undefined,
    patch: Record<string, unknown>,
  ): void {
    if (!currentRecord) return;
    const existing = baselineFieldsByKey.get(key) || {};
    for (const patchKey of Object.keys(patch)) {
      if (!Object.prototype.hasOwnProperty.call(existing, patchKey)) {
        existing[patchKey] = currentRecord[patchKey];
      }
    }
    baselineFieldsByKey.set(key, existing);
  }

  function advanceFieldBaseline<T extends Record<string, unknown>>(
    key: string,
    committedPatch: Record<string, unknown>,
    committedRecord: T,
  ): void {
    const existing = baselineFieldsByKey.get(key);
    if (!existing) return;
    for (const patchKey of Object.keys(committedPatch)) {
      existing[patchKey] = Object.prototype.hasOwnProperty.call(committedRecord, patchKey)
        ? committedRecord[patchKey]
        : committedPatch[patchKey];
    }
  }

  function rollbackFieldBaseline<T extends { id: string }>(listRef: Ref<T[]>, id: string, key: string): void {
    const baseline = baselineFieldsByKey.get(key);
    baselineFieldsByKey.delete(key);
    if (!baseline) return;
    const idx = listRef.value.findIndex((entry) => entry.id === id);
    if (idx !== -1) {
      const next = [...listRef.value];
      next[idx] = { ...next[idx], ...baseline };
      listRef.value = next;
    }
  }

  function clearFieldBaseline(key: string): void {
    baselineFieldsByKey.delete(key);
  }

  function ensureOrderBaseline<T extends { id: string }>(key: string, currentList: T[]): void {
    if (!baselineOrderByKey.has(key)) {
      baselineOrderByKey.set(
        key,
        currentList.map((item) => item.id),
      );
    }
  }

  function setOrderBaseline<T extends { id: string }>(key: string, items: T[]): void {
    baselineOrderByKey.set(
      key,
      items.map((item) => item.id),
    );
  }

  function consumeOrderBaseline(key: string): void {
    baselineOrderByKey.delete(key);
  }

  function restoreOrderBaseline<T extends { id: string }>(key: string, currentList: T[]): T[] {
    const baselineIds = baselineOrderByKey.get(key) || [];
    baselineOrderByKey.delete(key);
    return restoreOrderFromBaseline(currentList, baselineIds);
  }

  function getInFlightDelete(key: string): Promise<MutationResult<DeleteRecordPayload>> | undefined {
    return inFlightDeletePromises.get(key);
  }

  function setInFlightDelete(key: string, promise: Promise<MutationResult<DeleteRecordPayload>>): void {
    inFlightDeletePromises.set(key, promise);
  }

  function clearInFlightDelete(key: string, promise: Promise<MutationResult<DeleteRecordPayload>>): void {
    if (inFlightDeletePromises.get(key) === promise) {
      inFlightDeletePromises.delete(key);
    }
  }

  function markDeleting(key: string): void {
    inFlightDeletes.add(key);
  }

  function unmarkDeleting(key: string): void {
    inFlightDeletes.delete(key);
  }

  function isDeleting(key: string): boolean {
    return inFlightDeletes.has(key);
  }

  function reset(): void {
    mutationChains.clear();
    mutationSeq.clear();
    baselineFieldsByKey.clear();
    baselineOrderByKey.clear();
    inFlightDeletes.clear();
    inFlightDeletePromises.clear();
  }

  return {
    enqueueKeyedMutation,
    recordFieldBaseline,
    advanceFieldBaseline,
    rollbackFieldBaseline,
    clearFieldBaseline,
    ensureOrderBaseline,
    setOrderBaseline,
    consumeOrderBaseline,
    restoreOrderBaseline,
    getInFlightDelete,
    setInFlightDelete,
    clearInFlightDelete,
    markDeleting,
    unmarkDeleting,
    isDeleting,
    reset,
  };
}
