import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { useSubscriptionForms } from '@/composables/useSubscriptionForms.js';
import { useSubscriptions } from '@/composables/useSubscriptions.js';
import { useDataStore } from '@/stores/useDataStore.js';

const { mockFetchNodeCount, mockApiPost, mockApiPatch } = vi.hoisted(() => ({
  mockFetchNodeCount: vi.fn(),
  mockApiPost: vi.fn(),
  mockApiPatch: vi.fn(),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({
    showToast: vi.fn(),
  }),
}));

vi.mock('@/lib/api/resources.js', async (importOriginal) => ({
  ...(await importOriginal()),
  fetchNodeCount: mockFetchNodeCount,
  batchUpdateNodes: vi.fn(),
}));

vi.mock('@/lib/http.js', async () => {
  const actual = await vi.importActual('@/lib/http.js');
  return {
    ...actual,
    api: {
      get: vi.fn(),
      post: mockApiPost,
      patch: mockApiPatch,
      del: vi.fn(),
    },
  };
});

describe('useSubscriptionForms', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    mockFetchNodeCount.mockReset();
    mockApiPost.mockReset();
    mockApiPatch.mockReset();
  });

  it('新增机场订阅时默认使用默认 UA（customUserAgent 为空）', () => {
    const { openAdd, editingSubscription } = useSubscriptionForms({
      addSubscription: vi.fn(),
      updateSubscription: vi.fn(),
    });

    openAdd();

    expect(editingSubscription.value.customUserAgent).toBe('');
  });

  it('新增机场订阅时保护性缓存节点和跳过立即拉取默认关闭', () => {
    const { openAdd, editingSubscription } = useSubscriptionForms({
      addSubscription: vi.fn(),
      updateSubscription: vi.fn(),
    });

    openAdd();

    expect(editingSubscription.value.enableNodeCache).toBe(false);
    expect(editingSubscription.value.skipInitialFetch).toBe(false);
  });

  it('#496 勾选保存时不立即拉取时剥离临时开关字段并跳过新建与改链自动拉取', async () => {
    mockFetchNodeCount.mockResolvedValue({ success: true, data: { nodeCount: 10, userInfo: null } });

    const dataStore = useDataStore();
    dataStore.overwriteSubscriptions([]);
    const { addSubscription, updateSubscription } = useSubscriptions();

    mockApiPost.mockResolvedValue({
      success: true,
      data: {
        id: 'sub-once-1',
        name: 'OneTimeSub',
        url: 'https://once.example.com/sub',
        enabled: true,
        autoUpdate: true,
        enableNodeCache: true,
        tags: [],
        configVersion: 1,
      },
    });

    const forms = useSubscriptionForms({ addSubscription, updateSubscription });
    forms.openAdd();
    forms.editingSubscription.value.name = 'OneTimeSub';
    forms.editingSubscription.value.url = 'https://once.example.com/sub';
    forms.editingSubscription.value.enableNodeCache = true;
    forms.editingSubscription.value.skipInitialFetch = true;

    const createdOk = await forms.handleSave();
    expect(createdOk).toBe(true);
    expect(mockApiPost).toHaveBeenCalledTimes(1);
    expect(mockApiPost.mock.calls[0][1]).not.toHaveProperty('skipInitialFetch');
    expect(mockFetchNodeCount).not.toHaveBeenCalled();

    // 修改 URL 且同样勾选 skipInitialFetch 时也应跳过自动拉取
    mockApiPatch.mockResolvedValue({
      success: true,
      data: {
        id: 'sub-once-1',
        name: 'OneTimeSub',
        url: 'https://once.example.com/sub-v2',
        enabled: true,
        autoUpdate: true,
        enableNodeCache: true,
        tags: [],
        configVersion: 2,
      },
    });

    forms.openEdit(dataStore.subscriptions[0]);
    expect(forms.editingSubscription.value.skipInitialFetch).toBe(false);
    forms.editingSubscription.value.url = 'https://once.example.com/sub-v2';
    forms.editingSubscription.value.skipInitialFetch = true;

    const updatedOk = await forms.handleSave();
    expect(updatedOk).toBe(true);
    expect(mockApiPatch).toHaveBeenCalledTimes(1);
    expect(mockApiPatch.mock.calls[0][1]).not.toHaveProperty('skipInitialFetch');
    expect(mockFetchNodeCount).not.toHaveBeenCalled();
  });

  it('#496 未勾选跳过立即拉取时保持新建自动拉取回归行为', async () => {
    mockFetchNodeCount.mockResolvedValue({ success: true, data: { nodeCount: 12, userInfo: null } });

    const dataStore = useDataStore();
    dataStore.overwriteSubscriptions([]);
    const { addSubscription, updateSubscription } = useSubscriptions();

    mockApiPost.mockResolvedValue({
      success: true,
      data: {
        id: 'sub-normal-1',
        name: 'NormalSub',
        url: 'https://normal.example.com/sub',
        enabled: true,
        autoUpdate: true,
        tags: [],
        configVersion: 1,
      },
    });

    const forms = useSubscriptionForms({ addSubscription, updateSubscription });
    forms.openAdd();
    forms.editingSubscription.value.name = 'NormalSub';
    forms.editingSubscription.value.url = 'https://normal.example.com/sub';

    const ok = await forms.handleSave();
    expect(ok).toBe(true);
    await vi.waitFor(() => {
      expect(mockFetchNodeCount).toHaveBeenCalledTimes(1);
    });
  });
});
