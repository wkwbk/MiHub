import { computed, nextTick } from 'vue';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { routerKey } from 'vue-router';
import ProfileModal from '@/components/modals/ProfileModal.vue';
import ProfileCard from '@/components/profiles/ProfileCard.vue';
import { createI18n, setLocale } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { TeleportStub } from '../helpers/stubs.js';

const { mockFetchAgentWorkers, mockFetchAgentInbounds, mockPreviewSelfHostedSource } = vi.hoisted(() => ({
  mockFetchAgentWorkers: vi.fn(),
  mockFetchAgentInbounds: vi.fn(),
  mockPreviewSelfHostedSource: vi.fn(),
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

vi.mock('@/lib/api/resources.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    previewSelfHostedSource: (...args) => mockPreviewSelfHostedSource(...args),
  };
});

const activateTab = async (tabButton) => {
  await tabButton.trigger('mousedown', { button: 0, ctrlKey: false });
  await tabButton.trigger('click');
  await flushPromises();
  await nextTick();
};

const isVisibleSection = (sectionWrapper) => {
  return sectionWrapper.attributes('style') !== 'display: none;';
};

describe('ProfileModal 4-tab editor', () => {
  let wrapper = null;
  let pinia = null;

  beforeEach(() => {
    pinia = createPinia();
    setActivePinia(pinia);
    setLocale('zh-CN');
    mockFetchAgentWorkers.mockResolvedValue({ success: true, workers: [] });
    mockFetchAgentInbounds.mockResolvedValue({ success: true, inbounds: [] });
    mockPreviewSelfHostedSource.mockResolvedValue({
      matchedWorkers: [],
      matchedInbounds: [],
      summary: {
        totalWorkers: 1,
        onlineWorkers: 1,
        offlineWorkers: 0,
        totalInbounds: 1,
        skippedOfflineInbounds: 0,
        estimatedNodeCount: 1,
      },
    });
  });

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    document.body.innerHTML = '';
  });

  function mountModal(propsOverride = {}) {
    wrapper = mount(ProfileModal, {
      props: {
        show: true,
        isNew: false,
        profile: {
          id: 'prof-1',
          name: 'Main Profile',
          linkId: 'main-prof',
          manualNodes: ['n1'],
          subscriptions: ['s1'],
          subProfiles: [],
          enabled: true,
        },
        allManualNodes: [
          {
            id: 'n1',
            name: 'Node 1',
            url: 'ss://YWVzLTEyOC1nY206cGFzc0AxLjIuMy40OjQ0Mw==#Node1',
            enabled: true,
          },
        ],
        allSubscriptions: [{ id: 's1', name: 'Sub 1', url: 'https://example.com/sub', enabled: true }],
        ...propsOverride,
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
          ConfirmPopover: {
            template: '<div><slot name="trigger" :toggle="() => {}" /></div>',
          },
        },
      },
    });
    return wrapper;
  }

  it('switches across all 4 top-level tabs and shows selected resources count', async () => {
    mountModal();
    await flushPromises();

    const basicTab = wrapper.get('[data-testid="profile-tab-basic"]');
    const resourcesTab = wrapper.get('[data-testid="profile-tab-resources"]');
    const transformTab = wrapper.get('[data-testid="profile-tab-transform"]');
    const extensionsTab = wrapper.get('[data-testid="profile-tab-extensions"]');

    const basicSection = wrapper.get('[data-testid="profile-section-basic"]');
    const resourcesSection = wrapper.get('[data-testid="profile-section-resources"]');
    const transformSection = wrapper.get('[data-testid="profile-section-transform"]');
    const extensionsSection = wrapper.get('[data-testid="profile-section-extensions"]');

    expect(basicTab.attributes('data-state')).toBe('active');
    expect(isVisibleSection(basicSection)).toBe(true);
    expect(isVisibleSection(resourcesSection)).toBe(false);
    expect(isVisibleSection(transformSection)).toBe(false);
    expect(isVisibleSection(extensionsSection)).toBe(false);
    expect(wrapper.get('[data-testid="profile-tab-resources-count"]').text().trim()).toBe('(2)');

    await activateTab(resourcesTab);
    expect(resourcesTab.attributes('data-state')).toBe('active');
    expect(isVisibleSection(basicSection)).toBe(false);
    expect(isVisibleSection(resourcesSection)).toBe(true);
    expect(isVisibleSection(transformSection)).toBe(false);
    expect(isVisibleSection(extensionsSection)).toBe(false);

    await activateTab(transformTab);
    expect(transformTab.attributes('data-state')).toBe('active');
    expect(isVisibleSection(transformSection)).toBe(true);
    expect(isVisibleSection(resourcesSection)).toBe(false);

    await activateTab(extensionsTab);
    expect(extensionsTab.attributes('data-state')).toBe('active');
    expect(isVisibleSection(extensionsSection)).toBe(true);
    expect(isVisibleSection(transformSection)).toBe(false);
  });

  it('shows override indicators only when transform or extension overrides are set', async () => {
    mountModal();
    await flushPromises();

    expect(wrapper.find('[data-testid="profile-tab-transform-indicator"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="profile-tab-extensions-indicator"]').exists()).toBe(false);

    await wrapper.setProps({
      profile: {
        id: 'prof-2',
        name: 'Customized Profile',
        transformMode: 'smart',
        multiSocksEnabled: true,
        manualNodes: [],
        subscriptions: [],
        subProfiles: [],
      },
    });
    await flushPromises();

    expect(wrapper.find('[data-testid="profile-tab-transform-indicator"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="profile-tab-extensions-indicator"]').exists()).toBe(true);
  });

  it('switches to basic tab when confirming with empty name from another tab', async () => {
    mountModal({
      profile: {
        id: 'prof-empty',
        name: '',
        linkId: 'valid-id',
        manualNodes: [],
        subscriptions: [],
        subProfiles: [],
      },
    });
    await flushPromises();

    await activateTab(wrapper.get('[data-testid="profile-tab-resources"]'));
    expect(wrapper.get('[data-testid="profile-tab-resources"]').attributes('data-state')).toBe('active');

    await wrapper.get('[data-testid="profile-modal-confirm"]').trigger('click');
    await flushPromises();

    expect(wrapper.get('[data-testid="profile-tab-basic"]').attributes('data-state')).toBe('active');
    expect(wrapper.emitted('save')).toHaveLength(1);
  });

  it('switches to extensions tab, shows error toast, and blocks save on invalid multiSocks port', async () => {
    mountModal();
    await flushPromises();

    const toastStore = useToastStore(pinia);
    const toastSpy = vi.spyOn(toastStore, 'showToast');

    await activateTab(wrapper.get('[data-testid="profile-tab-extensions"]'));
    await wrapper.get('#profile-multisocks-start-port').setValue('80');
    await flushPromises();

    expect(wrapper.find('[data-testid="profile-tab-extensions-error"]').exists()).toBe(true);

    await activateTab(wrapper.get('[data-testid="profile-tab-basic"]'));
    expect(wrapper.get('[data-testid="profile-tab-basic"]').attributes('data-state')).toBe('active');

    await wrapper.get('[data-testid="profile-modal-confirm"]').trigger('click');
    await flushPromises();

    expect(wrapper.get('[data-testid="profile-tab-extensions"]').attributes('data-state')).toBe('active');
    expect(wrapper.emitted('save')).toBeUndefined();
    expect(toastSpy).toHaveBeenCalledWith('端口必须为 1024 到 60000 之间的整数', 'error');

    await wrapper.get('#profile-multisocks-start-port').setValue('42001');
    await wrapper.get('#profile-multisocks-max-ports').setValue('70000');
    await flushPromises();

    await activateTab(wrapper.get('[data-testid="profile-tab-basic"]'));
    await wrapper.get('[data-testid="profile-modal-confirm"]').trigger('click');
    await flushPromises();

    expect(wrapper.get('[data-testid="profile-tab-extensions"]').attributes('data-state')).toBe('active');
    expect(wrapper.emitted('save')).toBeUndefined();
    expect(toastSpy).toHaveBeenCalledWith('最大端口数必须为 1 到 65535 之间的整数', 'error');
  });

  it('resets active tab back to basic when reopened', async () => {
    mountModal();
    await flushPromises();

    await activateTab(wrapper.get('[data-testid="profile-tab-extensions"]'));
    expect(wrapper.get('[data-testid="profile-tab-extensions"]').attributes('data-state')).toBe('active');

    await wrapper.setProps({ show: false });
    await flushPromises();
    await wrapper.setProps({ show: true });
    await flushPromises();

    expect(wrapper.get('[data-testid="profile-tab-basic"]').attributes('data-state')).toBe('active');
  });

  it('unifies resource accordions, syncs self-hosted badge text, and auto-derives selfHostedSource.enabled', async () => {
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
          Teleport: TeleportStub,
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

    await activateTab(wrapper.get('[data-testid="profile-tab-resources"]'));

    const sourceCards = wrapper.findAll('[data-testid^="profile-source-card-"]');
    expect(sourceCards.map((card) => card.attributes('data-testid'))).toEqual([
      'profile-source-card-self-hosted',
      'profile-source-card-nodes',
      'profile-source-card-subscriptions',
      'profile-source-card-sub-profiles',
    ]);

    expect(wrapper.find('[data-testid="self-hosted-source-enable-switch"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="profile-source-toggle-self-hosted"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="profile-source-toggle-nodes"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="profile-source-toggle-subscriptions"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="self-hosted-source-selector"]').isVisible()).toBe(true);
    expect(isVisibleSection(wrapper.get('[data-testid="profile-source-card-nodes"] > div.border-t'))).toBe(false);
    expect(isVisibleSection(wrapper.get('[data-testid="profile-source-card-subscriptions"] > div.border-t'))).toBe(
      false,
    );
    expect(wrapper.get('[data-testid="profile-source-self-hosted-badge"]').text()).toBe('已选 0 / 共 2 台');
    expect(wrapper.get('[data-testid="profile-resources-summary"]').text()).toContain('暂未选择任何节点来源');

    await wrapper.get('[data-testid="self-hosted-worker-checkbox-wk-1"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="profile-source-self-hosted-badge"]').text()).toBe('已选 1 / 共 2 台');
    expect(wrapper.get('[data-testid="profile-resources-summary"]').text()).toContain('自建节点');

    await wrapper.get('[data-testid="profile-source-toggle-nodes"]').trigger('click');
    await flushPromises();
    await wrapper
      .get('[data-testid="profile-source-card-nodes"]')
      .findAll('button')
      .find((b) => b.text().trim() === '全选')
      .trigger('click');
    await flushPromises();
    await wrapper.get('[data-testid="profile-source-toggle-subscriptions"]').trigger('click');
    await flushPromises();
    await wrapper
      .get('[data-testid="profile-source-card-subscriptions"]')
      .findAll('button')
      .find((b) => b.text().trim() === '全选')
      .trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="profile-resources-summary"]').text()).toBe(
      '已选来源自建节点 · 独立节点 1 · 机场订阅 1',
    );

    await wrapper.get('[data-testid="self-hosted-worker-checkbox-wk-1"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="profile-source-self-hosted-badge"]').text()).toBe('已选 0 / 共 2 台');

    await wrapper.get('[data-testid="self-hosted-all-servers-toggle"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="profile-source-self-hosted-badge"]').text()).toBe('全部服务器 · 共 2 台');

    await wrapper.get('[data-testid="self-hosted-all-servers-toggle"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="profile-source-self-hosted-badge"]').text()).toBe('已选 0 / 共 2 台');

    await wrapper.get('[data-testid="self-hosted-advanced-toggle"]').trigger('click');
    await flushPromises();
    await wrapper
      .findAll('button')
      .find((btn) => btn.text().trim().toLowerCase() === 'vless')
      .trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="profile-source-self-hosted-badge"]').text()).toBe('规则筛选 · 命中 1 入站');
  });

  it('flattens resource selection without 2nd-level tabs, shows empty quick-jumps, and preserves selector state on save', async () => {
    wrapper = mount(ProfileModal, {
      props: { show: true, isNew: true, profile: null, allManualNodes: [], allSubscriptions: [] },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' }), pinia],
        stubs: {
          Teleport: TeleportStub,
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

    await activateTab(wrapper.get('[data-testid="profile-tab-resources"]'));
    expect(wrapper.find('[aria-label="资源标签页"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid^="profile-resource-tab-"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="profile-source-toggle-self-hosted"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="profile-source-empty-self-hosted"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="profile-source-goto-hosts"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="profile-source-goto-nodes"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="profile-source-goto-airports"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="profile-source-empty-sub-profiles"]').exists()).toBe(true);
    wrapper.unmount();

    wrapper = mount(ProfileModal, {
      props: {
        show: true,
        isNew: false,
        profile: {
          id: 'prof-sel',
          name: 'Selector Profile',
          linkId: 'sel-prof',
          enabled: true,
          subscriptions: [],
          manualNodes: [],
          subProfiles: [],
          selfHostedSource: { enabled: true, mode: 'selector', workerIds: ['wk-1'], regions: ['KR'] },
        },
        allManualNodes: [],
        allSubscriptions: [],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' }), pinia],
        stubs: {
          Teleport: TeleportStub,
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

    await activateTab(wrapper.get('[data-testid="profile-tab-resources"]'));
    expect(wrapper.find('[data-testid="profile-source-toggle-self-hosted"]').exists()).toBe(true);
    expect(wrapper.get('[data-testid="profile-source-self-hosted-badge"]').text()).toBe('暂无服务器');
    expect(wrapper.find('[data-testid="self-hosted-no-workers-hint"]').isVisible()).toBe(true);

    await wrapper.get('[data-testid="profile-modal-confirm"]').trigger('click');
    await flushPromises();
    const saved = wrapper.emitted('save')?.[0]?.[0];
    expect(saved?.selfHostedSource).toMatchObject({
      enabled: true,
      mode: 'selector',
      workerIds: ['wk-1'],
      regions: ['KR'],
    });
    expect(saved?.selfHostedSource).not.toHaveProperty('workerRegions');
  });

  it('uses 4xl dialog sizing with horizontal viewport margin and without forced min-height', async () => {
    mountModal();
    await flushPromises();

    const dialogContent = wrapper.get('[data-slot="dialog-content"]');
    expect(dialogContent.classes()).toContain('w-[calc(100%-2rem)]');
    expect(dialogContent.classes()).toContain('sm:max-w-4xl');
    expect(dialogContent.classes()).not.toContain('w-full');
    expect(dialogContent.classes()).not.toContain('sm:max-w-7xl');
    expect(dialogContent.classes()).not.toContain('md:min-h-[620px]');
  });
});

describe('ProfileCard switches', () => {
  it('emits updated enabled state when switch is toggled and omits legacy isPublic toggle', async () => {
    const profile = {
      id: 'p1',
      name: 'BIDC',
      enabled: true,
      subscriptions: [],
      manualNodes: [],
      subProfiles: [],
    };
    const wrapper = mount(ProfileCard, {
      props: { profile },
      global: { plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })] },
    });

    expect(wrapper.get('[data-testid="profile-resource-counts"]').text()).toBe('0 个订阅，0 个节点');
    expect(wrapper.find('[data-testid="profile-public-switch"]').exists()).toBe(false);

    await wrapper.get('[data-testid="profile-enabled-switch"]').trigger('click');

    expect(wrapper.emitted('change')).toEqual([[{ ...profile, enabled: false }]]);
  });

  it('renders userCount badge cleanly and shows unified counts and rounded-sm badges', async () => {
    const pinia = createPinia();
    const base = {
      enabled: true,
      subscriptions: ['s1'],
      manualNodes: ['n1'],
      subProfiles: [],
      tags: ['主力'],
      selfHostedSource: { enabled: true, mode: 'all' },
      selfHostedNodeCount: 4,
    };
    const personal = mount(ProfileCard, {
      props: { profile: { ...base, id: 'p-personal', name: '自用订阅', userCount: 0 } },
      global: { plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })] },
    });
    expect(personal.get('[data-testid="profile-member-count-badge"]').text()).toContain('用户 0');
    expect(personal.find('[data-testid="profile-self-hosted-badge"]').exists()).toBe(false);
    expect(personal.get('[data-testid="profile-resource-counts"]').text()).toBe('4 个自建，1 个订阅，1 个节点');
    expect(personal.get('[data-testid="profile-tag-badge"]').classes()).toContain('rounded-sm');
    personal.unmount();

    const pushMock = vi.fn();
    const team = mount(ProfileCard, {
      props: { profile: { ...base, id: 'p-team', name: '家庭共享', userCount: 3 } },
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
        provide: { [routerKey]: { push: pushMock } },
      },
    });
    expect(team.get('[data-testid="profile-member-count-badge"]').text()).toContain('用户 3');
    expect(team.get('[data-testid="profile-member-count-badge"]').classes()).toContain('rounded-sm');
    await team.get('[data-testid="profile-member-count-badge"]').trigger('click');
    expect(pushMock).toHaveBeenCalledWith({
      path: expect.stringContaining('/subscriptions'),
      query: { tab: 'users', planId: 'p-team' },
    });
    team.unmount();
  });
});
