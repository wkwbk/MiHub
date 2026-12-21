import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { useVersionStore } from '@/stores/useVersionStore.js';
import { fetchGithubLatestRelease } from '@/lib/api/resources.js';

vi.mock('@/lib/api/resources.js', () => ({
  fetchGithubLatestRelease: vi.fn(),
}));

describe('useVersionStore', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    localStorage.clear();
    vi.clearAllMocks();
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-11-23T12:00:00Z'));
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('shows update notice and sets hasUpdate when upstream version is newer', async () => {
    fetchGithubLatestRelease.mockResolvedValue({
      tag_name: 'v9.9.9',
      html_url: 'https://github.com/wkwbk/MiHub/releases/tag/v9.9.9',
      body: 'New features',
    });

    const store = useVersionStore();
    await store.checkVersion(false);

    expect(store.hasUpdate).toBe(true);
    expect(store.showUpdateNotice).toBe(true);
    expect(fetchGithubLatestRelease).toHaveBeenCalledTimes(1);
  });

  it('persists dismissed version and suppresses repeat notice for the same version', async () => {
    fetchGithubLatestRelease.mockResolvedValue({
      tag_name: 'v9.9.9',
      html_url: 'https://github.com/wkwbk/MiHub/releases/tag/v9.9.9',
      body: 'New features',
    });

    const store = useVersionStore();
    await store.checkVersion(false);
    expect(store.showUpdateNotice).toBe(true);

    store.dismissUpdateNotice();
    expect(store.showUpdateNotice).toBe(false);
    expect(store.hasUpdate).toBe(true);

    // 模拟刷新页面后重新初始化 store（不再使用 localStorage 缓存 release 数据，但保留已忽略版本的偏好）
    setActivePinia(createPinia());
    const freshStore = useVersionStore();
    await freshStore.checkVersion(false);

    expect(freshStore.hasUpdate).toBe(true);
    expect(freshStore.showUpdateNotice).toBe(false);
    expect(fetchGithubLatestRelease).toHaveBeenCalledTimes(2);
    expect(localStorage.getItem('mihub_latest_release_cache')).toBeNull();
  });

  it('shows update notice again when an even newer version is released', async () => {
    fetchGithubLatestRelease.mockResolvedValueOnce({
      tag_name: 'v9.9.9',
      html_url: 'https://github.com/wkwbk/MiHub/releases/tag/v9.9.9',
      body: 'v9.9.9',
    });

    const store = useVersionStore();
    await store.checkVersion(false);
    store.dismissUpdateNotice();

    fetchGithubLatestRelease.mockResolvedValueOnce({
      tag_name: 'v10.0.0',
      html_url: 'https://github.com/wkwbk/MiHub/releases/tag/v10.0.0',
      body: 'v10.0.0',
    });

    setActivePinia(createPinia());
    const nextStore = useVersionStore();
    await nextStore.checkVersion(false);

    expect(fetchGithubLatestRelease).toHaveBeenCalledTimes(2);
    expect(nextStore.hasUpdate).toBe(true);
    expect(nextStore.showUpdateNotice).toBe(true);
  });

  it('bypasses query cache and passes force flag when force option is true', async () => {
    fetchGithubLatestRelease.mockResolvedValue({
      tag_name: 'v9.9.9',
      html_url: 'https://github.com/wkwbk/MiHub/releases/tag/v9.9.9',
      body: 'v9.9.9',
    });

    const store = useVersionStore();
    await store.checkVersion(false);
    await store.checkVersion(false);
    expect(fetchGithubLatestRelease).toHaveBeenCalledTimes(1);
    expect(fetchGithubLatestRelease).toHaveBeenLastCalledWith('wkwbk/MiHub', undefined);

    await store.checkVersion(false, { force: true });
    expect(fetchGithubLatestRelease).toHaveBeenCalledTimes(2);
    expect(fetchGithubLatestRelease).toHaveBeenLastCalledWith('wkwbk/MiHub', { force: true });
  });

  it('does not cache failed release checks', async () => {
    fetchGithubLatestRelease
      .mockRejectedValueOnce(new Error('network down'))
      .mockResolvedValueOnce({ tag_name: 'v9.9.9', body: 'notes' });

    const store = useVersionStore();
    await store.checkVersion(true);
    expect(store.latestRelease).toBeNull();

    await store.checkVersion(true);
    expect(fetchGithubLatestRelease).toHaveBeenCalledTimes(2);
    expect(store.latestRelease?.tag_name).toBe('v9.9.9');
  });
});
