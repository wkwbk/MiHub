// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import InboundListTab from '@/components/agents/InboundListTab.vue';
import UserListTab from '@/components/agents/UserListTab.vue';

const requestMock = vi.hoisted(() => vi.fn());
const copyTextMock = vi.hoisted(() => vi.fn());

vi.mock('@/lib/http.js', () => ({
  APIError: class APIError extends Error {},
  request: (...args) => requestMock(...args),
}));

vi.mock('@/utils/clipboard.js', () => ({
  copyTextToClipboard: (...args) => copyTextMock(...args),
}));

const SelectStub = {
  props: ['modelValue'],
  emits: ['update:modelValue'],
  template: '<div class="select-stub"><slot /></div>',
};

const PassThroughStub = {
  template: '<div><slot /></div>',
};

const SwitchStub = {
  props: ['modelValue', 'disabled'],
  emits: ['update:modelValue'],
  template:
    '<button type="button" role="switch" :aria-checked="Boolean(modelValue)" :disabled="disabled" @click="$emit(\'update:modelValue\', !modelValue)" />',
};

const MoreActionsMenuStub = {
  template: '<div class="more-actions-stub"><slot name="menu" :close="() => {}" /></div>',
};

const WORKERS = [
  {
    id: 'w-1',
    name: 'Tokyo-01',
    publicHost: '1.1.1.1',
    os: 'linux',
    arch: 'amd64',
    version: '1.0.0',
    xrayInstalled: true,
    xrayRunning: true,
    dryRun: false,
    configVersion: 1,
    appliedVersion: 1,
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
    xrayInstalled: true,
    xrayRunning: true,
    dryRun: false,
    configVersion: 1,
    appliedVersion: 1,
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

describe('InboundListTab 与 UserListTab 核心交互与操作测试', () => {
  const mountedWrappers = [];

  beforeEach(() => {
    setActivePinia(createPinia());
    requestMock.mockReset();
    requestMock.mockResolvedValue({ success: true });
    copyTextMock.mockReset();
    copyTextMock.mockResolvedValue(true);
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop()?.unmount();
    }
    vi.clearAllMocks();
  });

  it('InboundListTab 支持按主机/协议/关键词筛选，并正确执行启停、批量操作、重置流量与删除', async () => {
    const wrapper = mount(InboundListTab, {
      props: {
        inbounds: INBOUNDS,
        workers: WORKERS,
        filterWorkerId: '',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Select: SelectStub,
          SelectTrigger: PassThroughStub,
          SelectValue: PassThroughStub,
          SelectContent: PassThroughStub,
          SelectItem: PassThroughStub,
          Switch: SwitchStub,
          MoreActionsMenu: MoreActionsMenuStub,
        },
      },
    });
    mountedWrappers.push(wrapper);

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

  it('UserListTab 支持状态与入站筛选、流量重置自动重启用、批量操作及复制节点链接', async () => {
    const users = [
      {
        id: 'u-active',
        email: 'active@example.com',
        enable: true,
        expiryTime: 0,
        totalGB: 1024,
        up: 100,
        down: 100,
        subSync: true,
        inboundIds: ['ib-1'],
        links: [
          {
            inboundId: 'ib-1',
            workerName: 'Tokyo-01',
            remark: 'JP',
            protocol: 'vless',
            port: 24443,
            enabled: true,
            shareLink: 'vless://a',
          },
          {
            inboundId: 'ib-2',
            workerName: 'SG-02',
            remark: 'SG',
            protocol: 'hy2',
            port: 8443,
            enabled: true,
            shareLink: 'hy2://b',
          },
        ],
      },
      {
        id: 'u-quota',
        email: 'quota@example.com',
        enable: false,
        expiryTime: 0,
        totalGB: 1000,
        up: 600,
        down: 500,
        subSync: true,
        inboundIds: ['ib-2'],
        links: [],
      },
      {
        id: 'u-expired',
        email: 'expired@example.com',
        enable: true,
        expiryTime: Date.now() - 86400 * 1000,
        totalGB: 0,
        up: 0,
        down: 0,
        subSync: false,
        inboundIds: ['ib-1'],
        links: [],
      },
    ];

    const wrapper = mount(UserListTab, {
      props: {
        users,
        inbounds: INBOUNDS,
        workers: WORKERS,
        filterInboundId: '',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Select: SelectStub,
          SelectTrigger: PassThroughStub,
          SelectValue: PassThroughStub,
          SelectContent: PassThroughStub,
          SelectItem: PassThroughStub,
          Switch: SwitchStub,
          MoreActionsMenu: MoreActionsMenuStub,
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
        },
      },
    });
    mountedWrappers.push(wrapper);

    expect(wrapper.findAll('tbody tr')).toHaveLength(3);

    // 筛选超限用户并重置流量（应传 reEnable: true）
    const statusSelect = wrapper.findComponent(SelectStub);
    await statusSelect.vm.$emit('update:modelValue', 'quota');
    expect(wrapper.findAll('tbody tr')).toHaveLength(1);
    expect(wrapper.text()).toContain('quota@example.com');

    const resetBtn = wrapper.findAll('button').find((b) => b.text().includes('重置用户流量'));
    await resetBtn.trigger('click');
    await flushPromises();
    expect(requestMock).toHaveBeenCalledWith('/api/agent/users/u-quota/reset-traffic', {
      method: 'POST',
      body: JSON.stringify({ reEnable: true }),
    });

    // 复制空链接列表时给出提示
    const copyEmptyBtn = wrapper.findAll('button').find((b) => b.text().includes('复制全部链接'));
    await copyEmptyBtn.trigger('click');
    expect(copyTextMock).not.toHaveBeenCalled();
    expect(wrapper.emitted('flash')?.slice(-1)?.[0]).toEqual(['该用户暂无可复制的节点链接', true]);

    // 切回全部状态，过滤入站 ib-1 并复制 active 用户全部链接
    await statusSelect.vm.$emit('update:modelValue', 'all');
    await wrapper.setProps({ filterInboundId: 'ib-1' });
    expect(wrapper.findAll('tbody tr')).toHaveLength(2);

    const copyBtn = wrapper.findAll('button').find((b) => b.text().includes('复制全部链接'));
    await copyBtn.trigger('click');
    await flushPromises();
    expect(copyTextMock).toHaveBeenCalledWith('vless://a\nhy2://b');

    // 批量启用用户
    requestMock.mockResolvedValueOnce({ success: true, updatedUsers: [users[0]] });
    await wrapper.get('tbody button[role="checkbox"]').trigger('click');
    const batchEnableBtn = wrapper.findAll('button').find((b) => b.text().trim() === '批量启用');
    await batchEnableBtn.trigger('click');
    await flushPromises();
    expect(requestMock).toHaveBeenLastCalledWith('/api/agent/users/batch', {
      method: 'POST',
      body: JSON.stringify({ action: 'enable', ids: ['u-active'] }),
    });

    // 清除入站筛选
    await wrapper.get('button[aria-label="清除入站筛选"]').trigger('click');
    expect(wrapper.emitted('clear-inbound-filter')).toHaveLength(1);
  });
});
