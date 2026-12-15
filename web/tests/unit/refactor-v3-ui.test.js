// @vitest-environment happy-dom
import { computed } from 'vue';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n, setLocale } from '@/i18n/index.js';
import ProfileModal from '@/components/modals/ProfileModal.vue';
import ProfileForm from '@/components/modals/ProfileModal/ProfileForm.vue';
import SystemSettings from '@/components/settings/sections/SystemSettings.vue';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';

const {
  mockFetchAgentWorkers,
  mockFetchAgentInbounds,
  mockPreviewSelfHostedSource,
  mockRestoreLocalBackup,
  mockPickAndReadJsonFile,
  mockShowToast,
} = vi.hoisted(() => ({
  mockFetchAgentWorkers: vi.fn(),
  mockFetchAgentInbounds: vi.fn(),
  mockPreviewSelfHostedSource: vi.fn(),
  mockRestoreLocalBackup: vi.fn(),
  mockPickAndReadJsonFile: vi.fn(),
  mockShowToast: vi.fn(),
}));

vi.mock('@/composables/useManualNodes.js', () => ({
  useManualNodes: () => ({ manualNodeGroups: computed(() => []) }),
}));

vi.mock('@/lib/agent-api.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    fetchAgentWorkers: (...args) => mockFetchAgentWorkers(...args),
    fetchAgentInbounds: (...args) => mockFetchAgentInbounds(...args),
  };
});

vi.mock('@/lib/api.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    previewSelfHostedSource: (...args) => mockPreviewSelfHostedSource(...args),
    restoreLocalBackup: (...args) => mockRestoreLocalBackup(...args),
  };
});

vi.mock('@/utils/import-file.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    pickAndReadJsonFile: (...args) => mockPickAndReadJsonFile(...args),
  };
});

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({
    showToast: mockShowToast,
  }),
}));

describe('Native Refactor V3 UI', () => {
  let wrapper = null;
  let pinia = null;

  beforeEach(() => {
    vi.clearAllMocks();
    pinia = createPinia();
    setActivePinia(pinia);
    setLocale('zh-CN');
    mockPreviewSelfHostedSource.mockResolvedValue({
      matchedWorkers: [],
      matchedInbounds: [],
      summary: { totalWorkers: 1, onlineWorkers: 1, offlineWorkers: 0, totalInbounds: 1, skippedOfflineInbounds: 0, estimatedNodeCount: 1 },
    });
  });

  afterEach(() => {
    vi.useRealTimers();
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    document.body.innerHTML = '';
  });

  it('ProfileModal unifies 4 accordion cards, removes outer switch, syncs badge text, and auto-derives selfHostedSource.enabled', async () => {
    mockFetchAgentWorkers.mockResolvedValue({
      success: true,
      workers: [
        { id: 'wk-1', name: 'Tokyo-1', online: true, region: 'JP', tags: ['edge'] },
        { id: 'wk-2', name: 'SG-1', online: true, region: 'SG', tags: ['core'] },
      ],
    });
    mockFetchAgentInbounds.mockResolvedValue({
      success: true,
      inbounds: [
        { id: 'ib-1', workerId: 'wk-1', tag: 'vless-443', remark: 'JP-VLESS', protocol: 'vless', enabled: true },
        { id: 'ib-2', workerId: 'wk-2', tag: 'hy2-8443', remark: 'SG-HY2', protocol: 'hysteria2', enabled: true },
      ],
    });

    wrapper = mount(ProfileModal, {
      props: {
        show: true,
        isNew: true,
        profile: null,
        allManualNodes: [{ id: 'mn-1', name: 'Node 1', url: 'vless://...', enabled: true }],
        allSubscriptions: [{ id: 'sub-1', name: 'Airport 1', url: 'https://example.com', enabled: true }],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' }), pinia],
        stubs: {
          Teleport: true,
          TransformSchemeEditor: true,
          OperatorChain: true,
          DatePicker: true,
          TagInput: true,
          Draggable: true,
          ConfirmPopover: { template: '<div><slot name="trigger" :toggle="() => {}" /></div>' },
        },
      },
    });
    await flushPromises();

    await wrapper.get('[data-testid="profile-tab-resources"]').trigger('mousedown', { button: 0 });
    await wrapper.get('[data-testid="profile-tab-resources"]').trigger('click');
    await flushPromises();

    // No outer enable switch or disabled badge on Self-Hosted card
    expect(wrapper.find('[data-testid="self-hosted-source-enable-switch"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="profile-source-toggle-self-hosted"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="profile-source-toggle-subscriptions"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="profile-source-toggle-nodes"]').exists()).toBe(true);
    expect(wrapper.get('[data-testid="profile-source-self-hosted-badge"]').text()).toBe('已选 0 / 共 2 台');
    expect(wrapper.get('[data-testid="profile-resources-summary"]').text()).toContain('暂未选择任何节点来源');

    // Expand Self-Hosted accordion and check wk-1 -> auto-enables & updates badge and summary
    await wrapper.get('[data-testid="profile-source-toggle-self-hosted"]').trigger('click');
    await flushPromises();

    await wrapper.get('[data-testid="self-hosted-worker-checkbox-wk-1"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="profile-source-self-hosted-badge"]').text()).toBe('已选 1 / 共 2 台');
    expect(wrapper.get('[data-testid="profile-resources-summary"]').text()).toContain('自建节点');

    // Clear wk-1 -> auto-disables selfHostedSource.enabled & returns summary to empty
    await wrapper.get('[data-testid="self-hosted-worker-checkbox-wk-1"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="profile-source-self-hosted-badge"]').text()).toBe('已选 0 / 共 2 台');
    expect(wrapper.get('[data-testid="profile-resources-summary"]').text()).toContain('暂未选择任何节点来源');

    // Toggle All Servers ON -> badge shows 全部服务器 · 共 2 台
    await wrapper.get('[data-testid="self-hosted-all-servers-toggle"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="profile-source-self-hosted-badge"]').text()).toBe('全部服务器 · 共 2 台');
    expect(wrapper.get('[data-testid="profile-resources-summary"]').text()).toContain('自建节点');

    // Toggle All Servers OFF -> returns to 已选 0 / 共 2 台 and expands selector with rule filters
    await wrapper.get('[data-testid="self-hosted-all-servers-toggle"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="profile-source-self-hosted-badge"]').text()).toBe('已选 0 / 共 2 台');

    // Expand advanced rules & pick vless protocol -> auto-enables and displays rule filter badge
    await wrapper.get('[data-testid="self-hosted-advanced-toggle"]').trigger('click');
    await flushPromises();
    const vlessBtn = wrapper.findAll('button').find((btn) => btn.text().trim().toLowerCase() === 'vless');
    expect(vlessBtn).toBeTruthy();
    await vlessBtn.trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="profile-source-self-hosted-badge"]').text()).toBe('规则筛选 · 命中 1 入站');
    expect(wrapper.get('[data-testid="profile-resources-summary"]').text()).toContain('自建节点');
  });

  it('ProfileForm never renders any legacy compatibility badge', async () => {
    wrapper = mount(ProfileForm, {
      props: {
        localProfile: {
          id: 'prof-1',
          name: 'Clean Profile',
          legacyBoundMemberId: 'usr-old',
        },
        activeSection: 'basic',
        uiText: {},
      },
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          DatePicker: true,
          TagInput: true,
        },
      },
    });
    await flushPromises();
    expect(wrapper.find('[data-testid="profile-legacy-member-compat-badge"]').exists()).toBe(false);
    expect(wrapper.text()).not.toContain('历史专属订阅兼容模式');
  });

  it('SystemSettings auto-detects encrypted backup on import and keeps modal open with inline error on wrong password', async () => {
    const encryptedEnvelope = {
      encrypted: true,
      format: 'mihub-backup-v3',
      kdf: 'argon2id',
      cipher: 'aes-256-gcm',
      salt: 'AAAA',
      nonce: 'BBBB',
      ciphertext: 'CCCC',
    };
    mockPickAndReadJsonFile.mockResolvedValueOnce({
      file: { name: 'mihub-backup-encrypted-test.json' },
      data: encryptedEnvelope,
    });
    mockRestoreLocalBackup.mockRejectedValueOnce(new Error('备份密码错误或文件已损坏'));

    wrapper = mount(SystemSettings, {
      props: {
        settings: { ...DEFAULT_SETTINGS, storageType: 'sqlite' },
        exportBackup: vi.fn(),
        importBackup: vi.fn(),
        handleReset: vi.fn(),
      },
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Teleport: true,
        },
      },
    });
    await flushPromises();

    await wrapper.get('[data-testid="import-panel-backup-btn"]').trigger('click');
    await flushPromises();

    // Auto-detected encrypted backup displays password prompt
    expect(wrapper.find('[data-testid="backup-import-dialog"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="backup-import-password"]').exists()).toBe(true);

    // Submitting with wrong password keeps dialog open and renders inline backend error
    await wrapper.get('[data-testid="backup-import-password"]').setValue('wrong-pw');
    await wrapper.get('[data-testid="backup-import-confirm-btn"]').trigger('click');
    await flushPromises();

    expect(mockRestoreLocalBackup).toHaveBeenCalledWith(encryptedEnvelope, {
      scope: 'full',
      password: 'wrong-pw',
    });
    expect(wrapper.find('[data-testid="backup-import-dialog"]').exists()).toBe(true);
    expect(wrapper.get('[data-testid="backup-import-error"]').text()).toContain('备份密码错误或文件已损坏');
  });
});
