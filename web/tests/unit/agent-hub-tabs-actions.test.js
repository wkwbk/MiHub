import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { flushPromises } from '@vue/test-utils';
import InboundListTab from '@/components/agents/InboundListTab.vue';
import UsersListTab from '@/components/agents/UsersListTab.vue';
import AgentUserEditorModal from '@/components/agents/modals/AgentUserEditorModal.vue';
import { mountWithPlugins } from '../helpers/mount.js';
import {
  DIALOG_STUBS,
  MORE_ACTIONS_MENU_STUBS,
  PASSIVE_SELECT_STUBS,
  PassThroughStub,
  SwitchStub,
  TABS_STUBS,
} from '../helpers/stubs.js';

const requestMock = vi.hoisted(() => vi.fn());
const copyTextMock = vi.hoisted(() => vi.fn());
const confirmActionMock = vi.hoisted(() => vi.fn());

vi.mock('@/lib/http.js', () => ({
  APIError: class APIError extends Error {},
  request: (...args) => requestMock(...args),
}));

vi.mock('@/utils/clipboard.js', () => ({
  copyTextToClipboard: (...args) => copyTextMock(...args),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => confirmActionMock(...args),
}));

const SelectStub = PASSIVE_SELECT_STUBS.Select;

const WORKERS = [
  {
    id: 'w-1',
    name: 'Tokyo-01',
    publicHost: '1.1.1.1',
    os: 'linux',
    arch: 'amd64',
    version: '1.0.0',
    cores: { xray: { installed: true, running: true } },
    dryRun: false,
    configHash: 'a3f9c21deadbeef',
    appliedHash: 'a3f9c21deadbeef',
    inboundsCount: 2,
    online: true,
    lastSeen: '2026-01-01T00:00:00Z',
  },
  {
    id: 'w-2',
    name: 'SG-02',
    publicHost: '2.2.2.2',
    os: 'linux',
    arch: 'amd64',
    version: '1.0.0',
    cores: { xray: { installed: true, running: true } },
    dryRun: false,
    configHash: 'b4e8d10deadbeef',
    appliedHash: 'b4e8d10deadbeef',
    inboundsCount: 1,
    online: true,
    lastSeen: '2026-01-01T00:00:00Z',
  },
];

const INBOUNDS = [
  {
    id: 'ib-1',
    workerId: 'w-1',
    remark: 'JP-VLESS',
    tag: 'vless-24443',
    protocol: 'vless',
    port: 24443,
    listen: '0.0.0.0',
    enabled: true,
    clients: [],
  },
  {
    id: 'ib-2',
    workerId: 'w-2',
    remark: 'SG-HY2',
    tag: 'hy2-8443',
    protocol: 'hysteria2',
    port: 8443,
    listen: '0.0.0.0',
    enabled: false,
    clients: [],
  },
];

describe('InboundListTab 核心交互与操作测试', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    requestMock.mockReset();
    requestMock.mockResolvedValue({ success: true });
    copyTextMock.mockReset();
    copyTextMock.mockResolvedValue(true);
    confirmActionMock.mockReset();
    confirmActionMock.mockResolvedValue(true);
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('InboundListTab 支持按主机/协议/关键词筛选，并正确执行启停、批量操作、重置流量与删除', async () => {
    const { wrapper } = mountWithPlugins(InboundListTab, {
      pinia: false,
      props: { inbounds: INBOUNDS, workers: WORKERS, filterWorkerId: '' },
      stubs: { ...PASSIVE_SELECT_STUBS, Switch: SwitchStub, ...MORE_ACTIONS_MENU_STUBS },
    });

    expect(wrapper.findAll('tbody tr')).toHaveLength(2);

    // 按内核与协议筛选（Select 顺序: [0]=主机, [1]=内核, [2]=协议）
    const selects = wrapper.findAllComponents(SelectStub);
    await selects[1].vm.$emit('update:modelValue', 'sing-box');
    expect(wrapper.findAll('tbody tr')).toHaveLength(1);
    expect(wrapper.text()).toContain('SG-HY2');

    await selects[1].vm.$emit('update:modelValue', '__all__');
    await selects[2].vm.$emit('update:modelValue', 'hysteria2');
    expect(wrapper.findAll('tbody tr')).toHaveLength(1);
    expect(wrapper.text()).toContain('SG-HY2');

    // 恢复全部协议并按主机名关键词搜索
    await selects[2].vm.$emit('update:modelValue', '__all__');
    await wrapper.get('input[type="text"]').setValue('Tokyo-01');
    expect(wrapper.findAll('tbody tr')).toHaveLength(1);
    expect(wrapper.text()).toContain('JP-VLESS');

    // 切换入站启停状态
    await wrapper.get('tbody button[role="switch"]').trigger('click');
    await flushPromises();
    expect(requestMock).toHaveBeenCalledWith('/api/agent/inbounds/ib-1/toggle', {
      method: 'POST',
      body: JSON.stringify({ enabled: false }),
    });
    expect(wrapper.emitted('refresh')).toHaveLength(1);

    // 勾选后执行批量操作（含部分错误提示）
    requestMock.mockResolvedValueOnce({
      success: true,
      updatedInbounds: [INBOUNDS[0]],
      errors: ['SG-02 offline'],
    });
    await wrapper.get('tbody button[role="checkbox"]').trigger('click');
    const batchDisableBtn = wrapper.findAll('button').find((b) => b.text().trim() === '批量停用');
    await batchDisableBtn.trigger('click');
    await flushPromises();
    expect(requestMock).toHaveBeenLastCalledWith('/api/agent/inbounds/batch', {
      method: 'POST',
      body: JSON.stringify({ action: 'disable', ids: ['ib-1'] }),
    });
    expect(wrapper.emitted('flash')?.slice(-1)?.[0]?.[1]).toBe(true);

    // 重置流量与删除入站
    const resetBtn = wrapper.findAll('button').find((b) => b.text().includes('重置流量'));
    await resetBtn.trigger('click');
    await flushPromises();
    expect(requestMock).toHaveBeenCalledWith('/api/agent/inbounds/ib-1/reset-traffic', {
      method: 'POST',
      body: JSON.stringify({}),
    });

    const delBtn = wrapper.findAll('button').find((b) => b.text().includes('删除入站'));
    await delBtn.trigger('click');
    await flushPromises();
    expect(requestMock).toHaveBeenCalledWith('/api/agent/inbounds/ib-1', { method: 'DELETE' });
  });

  it('displays inbound tags and authorized client count without profile reverse lookup', () => {
    const { wrapper } = mountWithPlugins(InboundListTab, {
      props: {
        workers: WORKERS,
        inbounds: [
          {
            ...INBOUNDS[0],
            tags: ['cn2', 'streaming'],
            clients: [
              { id: 'u-1', email: 'alice@home', enable: true },
              { id: 'u-2', email: 'bob@home', enable: true },
            ],
          },
        ],
      },
      stubs: { ...MORE_ACTIONS_MENU_STUBS },
    });

    expect(wrapper.text()).toContain('cn2');
    expect(wrapper.text()).toContain('streaming');
    expect(wrapper.text()).toContain('授权用户');
    expect(wrapper.text()).toContain('2 位授权用户');
    expect(wrapper.find('[data-testid="inbound-referenced-profiles-trigger"]').exists()).toBe(false);
  });

  it('UsersListTab renders PanelHeaderCard tray search and table rows with actions', async () => {
    const sampleUsers = [
      {
        id: 'u-1',
        email: 'alice@home',
        note: 'Primary phone',
        tags: ['vip'],
        enable: true,
        online: true,
        onlineIps: ['1.2.3.4'],
        up: 1024,
        down: 2048,
        totalGB: 0,
        expiryTime: 0,
        nodeCount: 2,
        scope: { enabled: true, mode: 'all' },
        links: [
          {
            inboundId: 'ib-1',
            workerId: 'w-1',
            workerName: 'Tokyo-01',
            remark: 'JP-VLESS',
            protocol: 'vless',
            port: 443,
            enabled: true,
            shareLink: 'vless://a@1.1.1.1:443#JP',
          },
        ],
        createdAt: '2026-01-01T00:00:00Z',
      },
      {
        id: 'u-2',
        email: 'bob@home',
        enable: false,
        up: 0,
        down: 0,
        totalGB: 0,
        expiryTime: 0,
        nodeCount: 0,
        scope: { enabled: false, mode: 'selector' },
        links: [],
        createdAt: '2026-01-01T00:00:00Z',
      },
    ];

    const { wrapper } = mountWithPlugins(UsersListTab, {
      pinia: false,
      props: { users: sampleUsers, workers: WORKERS, inbounds: INBOUNDS },
      stubs: { Switch: SwitchStub, ...MORE_ACTIONS_MENU_STUBS },
    });

    expect(wrapper.find('[data-testid="agent-users-table"]').exists()).toBe(true);
    expect(wrapper.findAll('tbody tr')).toHaveLength(2);
    expect(wrapper.text()).toContain('alice@home');
    expect(wrapper.text()).toContain('2 个节点');
    expect(wrapper.text()).toContain('未授权入站');

    // Search filter rendered inside PanelHeaderCard #tray
    await wrapper.get('input[type="text"]').setValue('alice');
    expect(wrapper.findAll('tbody tr')).toHaveLength(1);

    // View links & edit emits
    await wrapper.get('[data-testid="agent-user-links-btn"]').trigger('click');
    expect(wrapper.emitted('links')?.[0]?.[0]?.id).toBe('u-1');

    await wrapper.get('[data-testid="agent-user-edit-btn"]').trigger('click');
    expect(wrapper.emitted('edit')?.[0]?.[0]?.id).toBe('u-1');

    // Toggle switch calls /api/agent/users/{id}/toggle
    await wrapper.get('tbody button[role="switch"]').trigger('click');
    await flushPromises();
    expect(requestMock).toHaveBeenCalledWith('/api/agent/users/u-1/toggle', {
      method: 'POST',
      body: JSON.stringify({ enable: false }),
    });
    expect(wrapper.emitted('refresh')).toHaveLength(1);
  });

  it('UsersListTab supports checkbox multi-select, Shift+Click range select, and batch actions', async () => {
    const sampleUsers = [
      {
        id: 'u-1',
        email: 'alice@home',
        enable: true,
        up: 100,
        down: 200,
        totalGB: 0,
        expiryTime: 0,
        nodeCount: 1,
        scope: { enabled: true, mode: 'all' },
        links: [],
        createdAt: '2026-01-01T00:00:00Z',
      },
      {
        id: 'u-2',
        email: 'bob@home',
        enable: true,
        up: 300,
        down: 400,
        totalGB: 0,
        expiryTime: 0,
        nodeCount: 0,
        scope: { enabled: false, mode: 'selector' },
        links: [],
        createdAt: '2026-01-01T00:00:00Z',
      },
      {
        id: 'u-3',
        email: 'carol@home',
        enable: false,
        up: 0,
        down: 0,
        totalGB: 0,
        expiryTime: 0,
        nodeCount: 0,
        scope: { enabled: false, mode: 'selector' },
        links: [],
        createdAt: '2026-01-01T00:00:00Z',
      },
    ];

    const { wrapper } = mountWithPlugins(UsersListTab, {
      pinia: false,
      props: { users: sampleUsers, workers: WORKERS, inbounds: INBOUNDS },
      stubs: {
        ...DIALOG_STUBS,
        DialogBody: PassThroughStub,
        DialogCloseButton: PassThroughStub,
        InboundScopeSelector: {
          props: ['modelValue'],
          emits: ['update:modelValue'],
          template: '<div data-testid="scope-selector-stub" />',
        },
        Switch: SwitchStub,
        ...MORE_ACTIONS_MENU_STUBS,
      },
    });

    expect(wrapper.find('[data-testid="agent-users-batch-bar"]').exists()).toBe(false);

    // Select first row then Shift+Click third row -> selects all 3
    await wrapper.get('[data-testid="agent-user-checkbox-u-1"]').trigger('click');
    expect(wrapper.get('[data-testid="agent-users-batch-count"]').text()).toContain('1');

    await wrapper.get('[data-testid="agent-user-row-u-3"]').trigger('click', { shiftKey: true });
    expect(wrapper.get('[data-testid="agent-users-batch-count"]').text()).toContain('3');

    // Batch disable
    requestMock.mockResolvedValueOnce({ success: true, updatedUsers: sampleUsers });
    await wrapper.get('[data-testid="agent-users-batch-disable"]').trigger('click');
    await flushPromises();
    expect(requestMock).toHaveBeenLastCalledWith('/api/agent/users/batch', {
      method: 'POST',
      body: JSON.stringify({ action: 'disable', ids: ['u-1', 'u-2', 'u-3'] }),
    });
    expect(wrapper.find('[data-testid="agent-users-batch-bar"]').exists()).toBe(false);

    // Select All header checkbox -> batch set_scope dialog submit
    await wrapper.get('[data-testid="agent-users-select-all"]').trigger('click');
    expect(wrapper.get('[data-testid="agent-users-batch-count"]').text()).toContain('3');

    await wrapper.get('[data-testid="agent-users-batch-scope"]').trigger('click');
    expect(wrapper.find('[data-testid="agent-users-batch-scope-dialog"]').exists()).toBe(true);
    requestMock.mockResolvedValueOnce({ success: true, updatedUsers: sampleUsers });
    await wrapper.get('[data-testid="agent-users-batch-scope-submit"]').trigger('click');
    await flushPromises();
    expect(requestMock).toHaveBeenLastCalledWith(
      '/api/agent/users/batch',
      expect.objectContaining({
        method: 'POST',
      }),
    );
    const scopeBody = JSON.parse(requestMock.mock.calls.at(-1)[1].body);
    expect(scopeBody.action).toBe('set_scope');
    expect(scopeBody.ids).toEqual(['u-1', 'u-2', 'u-3']);
    expect(scopeBody.scope.enabled).toBe(true);

    // Select one row -> batch reset_traffic & batch delete with confirmAction
    await wrapper.get('[data-testid="agent-user-checkbox-u-2"]').trigger('click');
    requestMock.mockResolvedValueOnce({ success: true, updatedUsers: [sampleUsers[1]] });
    await wrapper.get('[data-testid="agent-users-batch-reset-traffic"]').trigger('click');
    await flushPromises();
    expect(confirmActionMock).toHaveBeenCalledTimes(1);
    expect(requestMock).toHaveBeenLastCalledWith('/api/agent/users/batch', {
      method: 'POST',
      body: JSON.stringify({ action: 'reset_traffic', ids: ['u-2'] }),
    });

    await wrapper.get('[data-testid="agent-user-checkbox-u-2"]').trigger('click');
    requestMock.mockResolvedValueOnce({ success: true, deletedIds: ['u-2'] });
    await wrapper.get('[data-testid="agent-users-batch-delete"]').trigger('click');
    await flushPromises();
    expect(confirmActionMock).toHaveBeenCalledTimes(2);
    expect(requestMock).toHaveBeenLastCalledWith('/api/agent/users/batch', {
      method: 'POST',
      body: JSON.stringify({ action: 'delete', ids: ['u-2'] }),
    });
  });

  it('AgentUserEditorModal renders 3 structured sections with DatePicker and saves clean payload', async () => {
    const { wrapper } = mountWithPlugins(AgentUserEditorModal, {
      pinia: false,
      props: {
        show: true,
        editingUser: null,
        workers: WORKERS,
        inbounds: INBOUNDS,
      },
      stubs: {
        ...DIALOG_STUBS,
        DialogBody: PassThroughStub,
        DialogSubheader: PassThroughStub,
        DialogCloseButton: PassThroughStub,
        ...TABS_STUBS,
        ...PASSIVE_SELECT_STUBS,
        Switch: SwitchStub,
        DatePicker: {
          props: ['modelValue', 'presets'],
          emits: ['update:modelValue'],
          template:
            '<button type="button" data-testid="agent-user-expiry-picker" @click="$emit(\'update:modelValue\', \'2027-06-30\')">{{ modelValue }}</button>',
        },
        TagInput: {
          props: ['modelValue'],
          emits: ['update:modelValue'],
          template: '<div data-testid="tag-input-stub" />',
        },
        InboundScopeSelector: PassThroughStub,
      },
    });

    expect(wrapper.find('[data-testid="agent-user-section-identity"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="agent-user-section-credentials"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="agent-user-section-quota"]').exists()).toBe(true);
    expect(wrapper.find('input[type="date"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="agent-user-expiry-picker"]').exists()).toBe(true);
    expect(wrapper.text()).toContain('用户标签（可选）');
    expect(wrapper.text()).not.toContain('公开页展示标签');

    await wrapper.get('[data-testid="agent-user-email-input"]').setValue('dave@home');
    await wrapper.get('[data-testid="agent-user-expiry-picker"]').trigger('click');
    requestMock.mockResolvedValueOnce({ success: true, user: { id: 'u-new', email: 'dave@home' } });
    await wrapper.get('[data-testid="agent-user-save-btn"]').trigger('click');
    await flushPromises();

    expect(requestMock).toHaveBeenCalledWith(
      '/api/agent/users',
      expect.objectContaining({
        method: 'POST',
      }),
    );
    const savedPayload = JSON.parse(requestMock.mock.calls.at(-1)[1].body);
    expect(savedPayload.email).toBe('dave@home');
    expect(savedPayload.enable).toBe(true);
    expect(savedPayload.expiryTime).toBe(Date.parse('2027-06-30T23:59:59.999Z'));
    expect(wrapper.emitted('saved')).toHaveLength(1);
  });
});
