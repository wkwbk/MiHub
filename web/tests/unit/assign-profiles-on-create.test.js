import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { mount } from '@vue/test-utils';
import { appendResourcesToProfiles } from '@/utils/profile-assignment.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSubscriptionForms } from '@/composables/useSubscriptionForms.js';
import { useNodeForms } from '@/composables/useNodeForms.js';
import SubscriptionEditModal from '@/components/modals/SubscriptionEditModal.vue';
import ManualNodeEditModal from '@/components/modals/ManualNodeEditModal.vue';
import { createI18n } from '@/i18n/index.js';

const { mockApiPost, mockApiPatch } = vi.hoisted(() => ({
  mockApiPost: vi.fn(),
  mockApiPatch: vi.fn(),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({
    showToast: vi.fn(),
  }),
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

describe('#439 新增订阅或手动节点时可选直接加入已有订阅组', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    mockApiPost.mockReset();
    mockApiPatch.mockReset();
  });

  it('appendResourcesToProfiles 去重追加并保留已有对象引用格式', async () => {
    const updateProfileRecord = vi.fn().mockResolvedValue({ ok: true, data: {} });
    const storeLike = {
      profiles: [
        {
          id: 'p1',
          name: 'Daily',
          subscriptions: [{ id: 'sub-existing', exclude: '官网' }],
          manualNodes: ['node-existing'],
          configVersion: 3,
        },
        {
          id: 'p2',
          name: 'Work',
          subscriptions: ['sub-new'],
          manualNodes: [],
          configVersion: 2,
        },
      ],
      updateProfileRecord,
    };

    const resSub = await appendResourcesToProfiles(storeLike, ['p1', 'p2', 'missing'], 'subscriptions', ['sub-new']);
    expect(resSub).toEqual({ updatedCount: 1, failedCount: 0 });
    expect(updateProfileRecord).toHaveBeenCalledTimes(1);
    expect(updateProfileRecord).toHaveBeenCalledWith(
      'p1',
      { subscriptions: [{ id: 'sub-existing', exclude: '官网' }, 'sub-new'] },
      { expectedConfigVersion: 3, silent: true },
    );

    updateProfileRecord.mockClear();
    const resNode = await appendResourcesToProfiles(storeLike, ['p1', 'p2'], 'manualNodes', ['node-existing', 'n-2']);
    expect(resNode).toEqual({ updatedCount: 2, failedCount: 0 });
    expect(updateProfileRecord).toHaveBeenCalledWith(
      'p1',
      { manualNodes: ['node-existing', 'n-2'] },
      { expectedConfigVersion: 3, silent: true },
    );
    expect(updateProfileRecord).toHaveBeenCalledWith(
      'p2',
      { manualNodes: ['node-existing', 'n-2'] },
      { expectedConfigVersion: 2, silent: true },
    );
  });

  it('useSubscriptionForms 创建新订阅时剥离 targetProfileIds 并追加到选中的订阅组', async () => {
    const dataStore = useDataStore();
    dataStore.overwriteProfiles([
      { id: 'p1', name: '主力组', subscriptions: ['old-sub'], manualNodes: [], configVersion: 2 },
      { id: 'p2', name: '备用组', subscriptions: [], manualNodes: [], configVersion: 1 },
    ]);

    mockApiPatch.mockImplementation(async (url, patch) => ({
      success: true,
      data: {
        id: url.split('/').pop(),
        ...patch,
        configVersion: 99,
      },
    }));

    const addSubscription = vi.fn(async (sub) => ({
      ok: true,
      data: { ...sub, id: 'created-sub-123' },
    }));

    const forms = useSubscriptionForms({
      addSubscription,
      updateSubscription: vi.fn(),
    });
    forms.openAdd();
    forms.editingSubscription.value.name = 'NewSub';
    forms.editingSubscription.value.url = 'https://new.example.com/sub';
    forms.editingSubscription.value.targetProfileIds = ['p1', 'p2'];

    const ok = await forms.handleSave();
    expect(ok).toBe(true);
    expect(addSubscription).toHaveBeenCalledTimes(1);
    expect(addSubscription.mock.calls[0][0]).not.toHaveProperty('targetProfileIds');

    expect(mockApiPatch).toHaveBeenCalledTimes(2);
    expect(mockApiPatch.mock.calls[0][1].subscriptions).toEqual(['old-sub', 'created-sub-123']);
    expect(mockApiPatch.mock.calls[1][1].subscriptions).toEqual(['created-sub-123']);
  });

  it('useNodeForms 创建新手动节点时剥离 targetProfileIds 并追加到选中的订阅组', async () => {
    const dataStore = useDataStore();
    dataStore.overwriteProfiles([
      { id: 'p1', name: '主力组', subscriptions: [], manualNodes: ['old-n1'], configVersion: 4 },
    ]);

    mockApiPatch.mockImplementation(async (url, patch) => ({
      success: true,
      data: {
        id: url.split('/').pop(),
        ...patch,
        configVersion: 5,
      },
    }));

    const addNode = vi.fn(async (node) => ({
      ok: true,
      data: { ...node, id: 'created-node-456' },
    }));

    const nodeForms = useNodeForms({
      addNode,
      updateNode: vi.fn(),
    });
    nodeForms.openAdd();
    nodeForms.editingNode.value.name = 'ProxyNode';
    nodeForms.editingNode.value.url = 'vless://11111111-1111-1111-1111-111111111111@hk.example.com:443#HK';
    nodeForms.editingNode.value.targetProfileIds = ['p1'];

    const ok = await nodeForms.handleSave();
    expect(ok).toBe(true);
    expect(addNode).toHaveBeenCalledTimes(1);
    expect(addNode.mock.calls[0][0]).not.toHaveProperty('targetProfileIds');

    expect(mockApiPatch).toHaveBeenCalledTimes(1);
    expect(mockApiPatch.mock.calls[0][1].manualNodes).toEqual(['old-n1', 'created-node-456']);
  });

  it('SubscriptionEditModal 和 ManualNodeEditModal 仅在新建模式渲染订阅组选择器且支持多行导入关联', async () => {
    const dataStore = useDataStore();
    dataStore.overwriteSubscriptions([]);
    dataStore.overwriteProfiles([
      { id: 'p1', name: '日常组', subscriptions: [], manualNodes: [], configVersion: 1 },
      { id: 'p2', name: '海外组', subscriptions: [], manualNodes: [], configVersion: 1 },
    ]);

    const subDraft = {
      name: '',
      url: '',
      enabled: true,
      tags: [],
      targetProfileIds: [],
    };
    const subNewWrapper = mount(SubscriptionEditModal, {
      props: {
        show: true,
        isNew: true,
        editingSubscription: subDraft,
        'onUpdate:editingSubscription': async (next) => {
          Object.assign(subDraft, next);
          await subNewWrapper.setProps({ editingSubscription: { ...subDraft } });
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' }), dataStore.$pinia],
        stubs: {
          Teleport: true,
          EditForm: true,
          RuleSection: true,
          AdvancedOptions: true,
        },
      },
    });

    expect(subNewWrapper.find('[data-testid="profile-assign-selector"]').exists()).toBe(true);
    await subNewWrapper.get('[data-testid="profile-assign-option-p1"]').trigger('click');
    await subNewWrapper.get('[data-testid="profile-assign-option-p2"]').trigger('click');
    expect(subDraft.targetProfileIds).toEqual(['p1', 'p2']);

    const subEditWrapper = mount(SubscriptionEditModal, {
      props: {
        show: true,
        isNew: false,
        editingSubscription: { id: 's1', name: 'A', url: 'https://a.com', enabled: true, tags: [] },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' }), dataStore.$pinia],
        stubs: {
          Teleport: true,
          EditForm: true,
          RuleSection: true,
          AdvancedOptions: true,
        },
      },
    });
    expect(subEditWrapper.find('[data-testid="profile-assign-selector"]').exists()).toBe(false);

    // ManualNodeEditModal multi-line import (including bare HTTP proxy) with targetProfileIds
    mockApiPost.mockImplementation(async (url, body) => {
      if (url.includes('/nodes/batch')) {
        return { success: true, data: body.items };
      }
      return { success: true, data: {} };
    });
    mockApiPatch.mockImplementation(async (url, patch) => ({
      success: true,
      data: { id: url.split('/').pop(), ...patch, configVersion: 2 },
    }));

    const nodeDraft = {
      name: '',
      url: 'http://1.2.3.4:8080\nss://YWVzLTEyOC1nY206cGFzcw@hk.example.com:8388#HK',
      tags: ['BatchTag'],
      targetProfileIds: [],
    };
    const nodeModalWrapper = mount(ManualNodeEditModal, {
      props: {
        show: true,
        isNew: true,
        editingNode: nodeDraft,
        'onUpdate:editingNode': async (next) => {
          Object.assign(nodeDraft, next);
          await nodeModalWrapper.setProps({ editingNode: { ...nodeDraft } });
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' }), dataStore.$pinia],
        stubs: {
          Teleport: true,
        },
      },
    });

    expect(nodeModalWrapper.find('[data-testid="profile-assign-selector"]').exists()).toBe(true);
    await nodeModalWrapper.get('[data-testid="profile-assign-option-p2"]').trigger('click');
    expect(nodeDraft.targetProfileIds).toEqual(['p2']);

    const confirmBtn = nodeModalWrapper.findAll('.modal-chrome-footer button').at(-1);
    expect(confirmBtn).toBeTruthy();
    await confirmBtn.trigger('click');
    await vi.waitFor(() => {
      expect(mockApiPatch).toHaveBeenCalledTimes(1);
    });
    expect(mockApiPatch.mock.calls[0][1].manualNodes).toHaveLength(2);
  });
});
