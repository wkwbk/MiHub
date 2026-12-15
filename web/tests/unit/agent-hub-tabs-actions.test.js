// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import InboundListTab from '@/components/agents/InboundListTab.vue';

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

describe('InboundListTab 核心交互与操作测试', () => {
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
});
