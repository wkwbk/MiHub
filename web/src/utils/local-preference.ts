/**
 * 本机偏好（localStorage）与会话偏好（sessionStorage）的统一受控读写入口。
 *
 * 1. 隐私模式/禁用站点数据时，访问 Web Storage 本身即可能抛出 SecurityError；
 * 2. 写入后必须回读校验，识别「不抛错也不落盘」的静默丢失；
 * 3. 写操作返回布尔值，方便调用方感知失败。
 *
 * 注意：需要「读取 -> 判断 -> 写入」原子语义的场景（如 chunk-reload）必须在一个 try 内完成，不走本模块拼装。
 */

interface RawStorageAccessor {
  canUse: () => boolean;
  readRaw: (key: string) => string | null;
  writeRaw: (key: string, value: unknown) => boolean;
  remove: (key: string) => boolean;
}

function createRawStoragePreference(getStorage: () => Storage | undefined | null, tag: string): RawStorageAccessor {
  const resolveStorage = (): Storage | null => {
    try {
      const storage = getStorage();
      return storage !== undefined && storage !== null ? storage : null;
    } catch {
      return null;
    }
  };

  const canUse = (): boolean => resolveStorage() !== null;

  const readRaw = (key: string): string | null => {
    try {
      const storage = resolveStorage();
      return storage ? storage.getItem(key) : null;
    } catch (error) {
      console.warn(`[${tag}] Failed to read "${key}":`, error);
      return null;
    }
  };

  const writeRaw = (key: string, value: unknown): boolean => {
    try {
      const storage = resolveStorage();
      if (!storage) return false;
      const serialized = String(value);
      storage.setItem(key, serialized);
      return storage.getItem(key) === serialized;
    } catch (error) {
      console.warn(`[${tag}] Failed to write "${key}":`, error);
      return false;
    }
  };

  const remove = (key: string): boolean => {
    try {
      const storage = resolveStorage();
      if (!storage) return false;
      storage.removeItem(key);
      return storage.getItem(key) === null;
    } catch (error) {
      console.warn(`[${tag}] Failed to remove "${key}":`, error);
      return false;
    }
  };

  return { canUse, readRaw, writeRaw, remove };
}

const localAccessor = createRawStoragePreference(
  () => (typeof localStorage !== 'undefined' ? localStorage : undefined),
  'LocalPreference',
);
const sessionAccessor = createRawStoragePreference(
  () => (typeof sessionStorage !== 'undefined' ? sessionStorage : undefined),
  'SessionPreference',
);

export function canUseLocalStorage(): boolean {
  return localAccessor.canUse();
}

export function readPreference<T>(key: string, validate: (value: unknown) => T | undefined, fallback: T): T {
  try {
    const raw = localAccessor.readRaw(key);
    if (raw === null) return fallback;
    const normalized = validate(JSON.parse(raw) as unknown);
    return normalized === undefined ? fallback : normalized;
  } catch (error) {
    console.warn(`[LocalPreference] Failed to parse "${key}":`, error);
    return fallback;
  }
}

export function writePreference(key: string, value: unknown): boolean {
  try {
    return localAccessor.writeRaw(key, JSON.stringify(value));
  } catch (error) {
    console.warn(`[LocalPreference] Failed to serialize "${key}":`, error);
    return false;
  }
}

export function writeRawPreference(key: string, value: unknown): boolean {
  return localAccessor.writeRaw(key, value);
}

export function readRawPreference(key: string): string | null {
  return localAccessor.readRaw(key);
}

export function removePreference(key: string): boolean {
  return localAccessor.remove(key);
}

export function clearAllPreferences(): boolean {
  try {
    if (!canUseLocalStorage()) return false;
    localStorage.clear();
    return true;
  } catch (error) {
    console.warn('[LocalPreference] Failed to clear all preferences:', error);
    return false;
  }
}

export function canUseSessionStorage(): boolean {
  return sessionAccessor.canUse();
}

export function readSessionPreference(key: string): string | null {
  return sessionAccessor.readRaw(key);
}

export function writeSessionPreference(key: string, value: unknown): boolean {
  return sessionAccessor.writeRaw(key, value);
}

export function removeSessionPreference(key: string): boolean {
  return sessionAccessor.remove(key);
}
