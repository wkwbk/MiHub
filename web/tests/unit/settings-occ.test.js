import { describe, it, expect, vi, beforeEach } from 'vitest';
import { QueryClient } from '@tanstack/vue-query';
import { QUERY_KEYS } from '@/lib/query-client.js';

const { patchMock } = vi.hoisted(() => ({
  patchMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  api: {
    patch: patchMock,
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    delete: vi.fn(),
  },
}));

import { saveSettingsWithQueryClient } from '@/queries/useAppDataQueries.js';

describe('saveSettingsWithQueryClient OCC configVersion', () => {
  beforeEach(() => {
    patchMock.mockReset();
  });

  it('forwards configVersion from currentConfig and updates cached version on success', async () => {
    const qc = new QueryClient();
    qc.setQueryData(QUERY_KEYS.settings, { fileName: 'Old', configVersion: 3 });
    qc.setQueryData(QUERY_KEYS.appData, {
      resources: [],
      profiles: [],
      ruleTemplates: [],
      config: { fileName: 'Old', configVersion: 3 },
    });

    patchMock.mockResolvedValue({
      success: true,
      configVersion: 4,
      data: { fileName: 'New', configVersion: 4 },
    });

    const res = await saveSettingsWithQueryClient(
      qc,
      { fileName: 'New' },
      { currentConfig: { fileName: 'Old', configVersion: 3 } },
    );

    expect(patchMock).toHaveBeenCalledWith(
      '/api/settings',
      { fileName: 'New', configVersion: 3 },
      {},
    );
    expect(res.configVersion).toBe(4);
    expect(qc.getQueryData(QUERY_KEYS.settings)).toMatchObject({ fileName: 'New', configVersion: 4 });
    expect(qc.getQueryData(QUERY_KEYS.appData)).toMatchObject({
      config: { fileName: 'New', configVersion: 4 },
    });
  });

  it('rolls back optimistic update and syncs latest server data on 409 VERSION_CONFLICT', async () => {
    const qc = new QueryClient();
    const invalidateSpy = vi.spyOn(qc, 'invalidateQueries');
    qc.setQueryData(QUERY_KEYS.settings, { fileName: 'Local', configVersion: 2 });
    qc.setQueryData(QUERY_KEYS.appData, {
      resources: [],
      profiles: [],
      ruleTemplates: [],
      config: { fileName: 'Local', configVersion: 2 },
    });

    const conflictErr = Object.assign(new Error('系统设置已被其他会话修改，请刷新后重试'), {
      status: 409,
      data: {
        success: false,
        code: 'VERSION_CONFLICT',
        configVersion: 5,
        data: { fileName: 'RemoteLatest', configVersion: 5 },
      },
    });
    patchMock.mockRejectedValue(conflictErr);

    await expect(
      saveSettingsWithQueryClient(
        qc,
        { fileName: 'StaleEdit' },
        { currentConfig: { fileName: 'Local', configVersion: 2 } },
      ),
    ).rejects.toThrow('系统设置已被其他会话修改');

    expect(qc.getQueryData(QUERY_KEYS.settings)).toMatchObject({ fileName: 'RemoteLatest', configVersion: 5 });
    expect(qc.getQueryData(QUERY_KEYS.appData)).toMatchObject({
      config: { fileName: 'RemoteLatest', configVersion: 5 },
    });
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: QUERY_KEYS.settings });
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: QUERY_KEYS.appData });
  });
});
