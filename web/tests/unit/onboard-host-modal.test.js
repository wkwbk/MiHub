import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from '@/i18n/index.js';
import OnboardHostModal from '@/components/agents/modals/OnboardHostModal.vue';
import { mountWithPlugins } from '../helpers/mount.js';
import { ButtonStub, DIALOG_STUBS, SwitchStub, TABS_STUBS } from '../helpers/stubs.js';

const { requestMock, showToastMock } = vi.hoisted(() => ({
  requestMock: vi.fn(),
  showToastMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: showToastMock }),
}));

describe('OnboardHostModal', () => {
  beforeEach(() => {
    requestMock.mockReset();
    showToastMock.mockReset();
  });
  it('renders one-click install command aligned with mihub-worker.sh and auto-fills workerToken', async () => {
    const wrapper = mount(OnboardHostModal, {
      attachTo: document.body,
      props: {
        show: true,
        endpoint: 'https://panel.example.com',
        hasToken: true,
        tempToken: 'deadbeef0123456789abcdef01234567',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Teleport: true,
        },
      },
    });
    await flushPromises();

    const pre = wrapper.get('pre').text();
    expect(pre).toContain(
      'curl -fsSL https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/mihub-worker.sh | sudo bash -s --',
    );
    expect(pre).toContain('--master "https://panel.example.com"');
    expect(pre).toContain('--token "deadbeef0123456789abcdef01234567"');
    expect(pre).not.toContain('--region');

    await wrapper.get('input[placeholder="可选，如 JP-Tokyo-01"]').setValue('HK-Edge-01');
    await wrapper.get('input[placeholder="如 JP / SG / US"]').setValue('HK');
    await wrapper.get('input[placeholder="留空按服务器名生成"]').setValue('hk-01');
    await wrapper.get('input[placeholder="留空自动探测公网 IP"]').setValue('203.0.113.10');
    await wrapper.get('button[role="switch"]').trigger('click');
    await flushPromises();

    const updatedPre = wrapper.get('pre').text();
    expect(updatedPre).toContain('--name "HK-Edge-01"');
    expect(updatedPre).toContain('--region "HK"');
    expect(updatedPre).toContain('--id "hk-01"');
    expect(updatedPre).toContain('--public-host "203.0.113.10"');
    expect(updatedPre).toContain('--with-singbox');

    wrapper.unmount();
    document.body.innerHTML = '';
  });

  it('does not leak global workerToken into install command when editing a dial worker with custom token', async () => {
    const wrapper = mount(OnboardHostModal, {
      attachTo: document.body,
      props: {
        show: true,
        endpoint: 'https://panel.example.com',
        hasToken: true,
        tempToken: 'global-token-should-not-be-used',
        editingWorker: {
          id: 'dial-c12fa7ed',
          name: 'CUSB',
          region: 'US',
          publicHost: 'no.cusb.ijg.cc',
          connectionMode: 'dial',
          dialEndpoint: 'wss://no.cusb.ijg.cc:18443/ws/0ac1c5e81e51b39e',
          dialInsecureTls: true,
          hasToken: true,
          cores: { 'sing-box': { installed: true, running: false } },
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Teleport: true,
        },
      },
    });
    await flushPromises();

    const pre = wrapper.get('pre').text();
    expect(pre).toContain('--token "<CURRENT_NODE_TOKEN>"');
    expect(pre).not.toContain('global-token-should-not-be-used');
    expect(wrapper.text()).toContain('当前节点使用独立密钥');

    await wrapper.get('input[placeholder="留空保持当前密钥不变"]').setValue('new-node-token-123');
    await flushPromises();

    const updatedPre = wrapper.get('pre').text();
    expect(updatedPre).toContain('--token "new-node-token-123"');
    expect(wrapper.text()).not.toContain('当前节点使用独立密钥');

    wrapper.unmount();
    document.body.innerHTML = '';
  });

  it('injects githubProxy flags, pull proxy, and tlsInsecure flags into install snippet', async () => {
    const { wrapper } = mountWithPlugins(OnboardHostModal, {
      pinia: false,
      props: {
        show: true,
        endpoint: 'https://panel.example.com',
        hasToken: true,
        tempToken: 'wk-secret-token',
        githubProxy: 'https://ghfast.top',
      },
      stubs: { Teleport: true },
    });
    await flushPromises();

    let snippet = wrapper.get('pre').text();
    expect(snippet).toContain(
      'curl -fsSL https://ghfast.top/https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/mihub-worker.sh',
    );
    expect(snippet).toContain('--github-proxy "https://ghfast.top"');

    await wrapper.get('[data-testid="onboard-pull-proxy-input"]').setValue('socks5://127.0.0.1:7890');
    await wrapper.get('[data-testid="onboard-tls-insecure-switch"]').trigger('click');
    await flushPromises();

    snippet = wrapper.get('pre').text();
    expect(snippet).toContain('--proxy "socks5://127.0.0.1:7890"');
    expect(snippet).toContain('--tls-insecure');
  });

  it('shows WebSocket wait-online banner on new worker connect and supports Pull worker editing', async () => {
    const workersRef = [
      { id: 'wk-existing', name: 'Existing', publicHost: '1.1.1.1', online: true, connectionMode: 'pull' },
    ];
    const stubs = { ...DIALOG_STUBS, ...TABS_STUBS, Switch: SwitchStub, Button: ButtonStub, SettingHelpTip: true };
    const { wrapper } = mountWithPlugins(OnboardHostModal, {
      pinia: false,
      props: {
        show: true,
        endpoint: 'https://panel.example.com',
        hasToken: true,
        workers: workersRef,
        streamStatus: 'connected',
      },
      stubs,
    });
    await flushPromises();

    expect(wrapper.get('[data-testid="onboard-wait-online-bar"]').text()).toContain('WebSocket 实时监听中');
    expect(wrapper.find('[data-testid="onboard-view-online-host-btn"]').exists()).toBe(false);

    await wrapper.setProps({
      workers: [
        ...workersRef,
        { id: 'wk-new', name: 'SG-01', publicHost: '203.0.113.88', online: true, connectionMode: 'pull' },
      ],
    });
    await flushPromises();
    expect(wrapper.get('[data-testid="onboard-wait-online-bar"]').text()).toContain('SG-01');
    await wrapper.get('[data-testid="onboard-view-online-host-btn"]').trigger('click');
    expect(wrapper.emitted('select-worker')?.[0]).toEqual(['wk-new']);

    requestMock.mockResolvedValueOnce({
      success: true,
      worker: {
        id: 'wk-new',
        name: 'SG-Updated',
        region: 'SG',
        tags: ['Default', 'Prod'],
        publicHost: 'sg.example.com',
      },
    });
    const { wrapper: editWrapper } = mountWithPlugins(OnboardHostModal, {
      pinia: false,
      props: {
        show: true,
        endpoint: 'https://panel.example.com',
        hasToken: true,
        tags: ['Prod', 'Staging'],
        editingWorker: {
          id: 'wk-new',
          name: 'SG-01',
          region: 'SG',
          tags: ['Default'],
          publicHost: '203.0.113.88',
          connectionMode: 'pull',
          online: true,
        },
      },
      stubs,
    });
    await flushPromises();

    const tagsCombo = editWrapper.get('[data-testid="onboard-pull-tags-input"] input[role="combobox"]');
    await tagsCombo.setValue('Prod');
    await tagsCombo.trigger('keydown', { key: 'Enter' });
    await editWrapper.get('[data-testid="onboard-save-pull-btn"]').trigger('click');
    await flushPromises();

    expect(requestMock).toHaveBeenCalledWith('/api/agent/workers/wk-new', expect.objectContaining({ method: 'PUT' }));
    const patchBody = JSON.parse(requestMock.mock.calls[0][1].body);
    expect(patchBody.tags).toEqual(['Default', 'Prod']);
    expect(patchBody.group).toBeUndefined();
  });

  it('does not falsely detect an already-added offline pull worker when it reconnects', async () => {
    const stubs = { ...DIALOG_STUBS, ...TABS_STUBS, Switch: SwitchStub, Button: ButtonStub, SettingHelpTip: true };
    const { wrapper } = mountWithPlugins(OnboardHostModal, {
      pinia: false,
      props: {
        show: true,
        endpoint: 'https://panel.example.com',
        hasToken: true,
        workersLoaded: true,
        workers: [
          {
            id: 'bidb',
            name: 'BIDB',
            publicHost: 'no.bidb.ijg.cc',
            online: false,
            connectionMode: 'pull',
          },
        ],
        streamStatus: 'connected',
      },
      stubs,
    });
    await flushPromises();

    expect(wrapper.find('[data-testid="onboard-view-online-host-btn"]').exists()).toBe(false);

    await wrapper.setProps({
      workers: [
        {
          id: 'bidb',
          name: 'BIDB',
          publicHost: 'no.bidb.ijg.cc',
          online: true,
          connectionMode: 'pull',
        },
      ],
    });
    await flushPromises();

    expect(wrapper.find('[data-testid="onboard-view-online-host-btn"]').exists()).toBe(false);
    expect(wrapper.get('[data-testid="onboard-wait-online-bar"]').text()).toContain('WebSocket 实时监听中');
  });

  it('ignores dial workers coming online while Pull onboarding is open', async () => {
    const stubs = { ...DIALOG_STUBS, ...TABS_STUBS, Switch: SwitchStub, Button: ButtonStub, SettingHelpTip: true };
    const existingDialOffline = {
      id: 'dial-1',
      name: 'Dial-Existing',
      publicHost: 'dial1.example.com',
      online: false,
      connectionMode: 'dial',
    };
    const { wrapper } = mountWithPlugins(OnboardHostModal, {
      pinia: false,
      props: {
        show: true,
        endpoint: 'https://panel.example.com',
        hasToken: true,
        workersLoaded: true,
        workers: [existingDialOffline],
        streamStatus: 'connected',
      },
      stubs,
    });
    await flushPromises();

    await wrapper.setProps({
      workers: [
        { ...existingDialOffline, online: true },
        {
          id: 'dial-2',
          name: 'Dial-New',
          publicHost: 'dial2.example.com',
          online: true,
          connectionMode: 'dial',
        },
      ],
    });
    await flushPromises();

    expect(wrapper.find('[data-testid="onboard-view-online-host-btn"]').exists()).toBe(false);
    expect(wrapper.get('[data-testid="onboard-wait-online-bar"]').text()).toContain('WebSocket 实时监听中');
  });

  it('waits for workersLoaded before capturing baseline so initial existing servers are not flagged as new', async () => {
    const stubs = { ...DIALOG_STUBS, ...TABS_STUBS, Switch: SwitchStub, Button: ButtonStub, SettingHelpTip: true };
    const { wrapper } = mountWithPlugins(OnboardHostModal, {
      pinia: false,
      props: {
        show: true,
        endpoint: 'https://panel.example.com',
        hasToken: true,
        workersLoaded: false,
        workers: [],
        streamStatus: 'connected',
      },
      stubs,
    });
    await flushPromises();

    const existingOnline = {
      id: 'bidb',
      name: 'BIDB',
      publicHost: 'no.bidb.ijg.cc',
      online: true,
      connectionMode: 'pull',
    };
    await wrapper.setProps({
      workers: [existingOnline],
      workersLoaded: true,
    });
    await flushPromises();

    expect(wrapper.find('[data-testid="onboard-view-online-host-btn"]').exists()).toBe(false);
    expect(wrapper.get('[data-testid="onboard-wait-online-bar"]').text()).toContain('WebSocket 实时监听中');

    await wrapper.setProps({
      workers: [
        existingOnline,
        {
          id: 'wk-brand-new',
          name: 'JP-New',
          publicHost: 'jp.example.com',
          online: true,
          connectionMode: 'pull',
        },
      ],
    });
    await flushPromises();

    expect(wrapper.get('[data-testid="onboard-wait-online-bar"]').text()).toContain('JP-New');
    expect(wrapper.find('[data-testid="onboard-view-online-host-btn"]').exists()).toBe(true);
  });

  it('snapshots newly connected workers into baseline when modal is closed and reopened', async () => {
    const stubs = { ...DIALOG_STUBS, ...TABS_STUBS, Switch: SwitchStub, Button: ButtonStub, SettingHelpTip: true };
    const existing = {
      id: 'wk-1',
      name: 'Existing',
      publicHost: '1.1.1.1',
      online: true,
      connectionMode: 'pull',
    };
    const firstNew = {
      id: 'wk-2',
      name: 'Second',
      publicHost: '2.2.2.2',
      online: true,
      connectionMode: 'pull',
    };
    const { wrapper } = mountWithPlugins(OnboardHostModal, {
      pinia: false,
      props: {
        show: true,
        endpoint: 'https://panel.example.com',
        hasToken: true,
        workersLoaded: true,
        workers: [existing],
        streamStatus: 'connected',
      },
      stubs,
    });
    await flushPromises();

    await wrapper.setProps({ workers: [existing, firstNew] });
    await flushPromises();
    expect(wrapper.get('[data-testid="onboard-wait-online-bar"]').text()).toContain('Second');

    await wrapper.setProps({ show: false });
    await flushPromises();
    await wrapper.setProps({ show: true });
    await flushPromises();

    expect(wrapper.find('[data-testid="onboard-view-online-host-btn"]').exists()).toBe(false);
    expect(wrapper.get('[data-testid="onboard-wait-online-bar"]').text()).toContain('WebSocket 实时监听中');
  });
});
