import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DOMWrapper, flushPromises } from '@vue/test-utils';
import WorkerLogsModal from '@/components/agents/modals/WorkerLogsModal.vue';
import { mountWithPlugins } from '../helpers/mount.js';

const { mockFetchWorkerLogs, mockCopyTextToClipboard } = vi.hoisted(() => ({
  mockFetchWorkerLogs: vi.fn(),
  mockCopyTextToClipboard: vi.fn(),
}));

vi.mock('@/lib/agent-api.js', () => ({
  fetchAgentWorkerLogs: (...args) => mockFetchWorkerLogs(...args),
}));

vi.mock('@/utils/clipboard.js', () => ({
  copyTextToClipboard: (...args) => mockCopyTextToClipboard(...args),
}));

describe('WorkerLogsModal logs dialog layout', () => {
  beforeEach(() => {
    mockFetchWorkerLogs.mockReset();
    mockCopyTextToClipboard.mockReset();
    mockCopyTextToClipboard.mockResolvedValue(true);
  });

  afterEach(() => {
    document.body.innerHTML = '';
    vi.clearAllMocks();
  });

  it('places X close button in header, pins status callout above flattened pre body, and moves refresh/copy to footer', async () => {
    mockFetchWorkerLogs.mockResolvedValue({
      success: true,
      lines: ['line-1', 'line-2'],
      cores: {
        xray: { running: true, version: '26.11.9' },
        'sing-box': { running: false, version: '1.14.9' },
      },
      lastCommandResult: {
        action: 'run_netdiag',
        ok: true,
        message: 'CT:362ms',
      },
    });

    const { wrapper } = mountWithPlugins(WorkerLogsModal, {
      attachTo: document.body,
      props: {
        logsShow: true,
        logsWorker: { id: 'w1', name: 'BIDA', online: true, configVersion: 2 },
        upgradeShow: false,
        upgradeWorker: null,
        commandBusy: false,
      },
    });

    await flushPromises();
    await wrapper.vm.$nextTick();

    const body = new DOMWrapper(document.body);
    const header = body.find('[data-slot="dialog-header"]');
    const scrollArea = body.find('[data-slot="scroll-area"]');
    const footer = body.find('[data-slot="dialog-footer"]');

    const closeBtn = header.find('button[aria-label="关闭"]');
    expect(closeBtn.exists()).toBe(true);
    expect(closeBtn.find('svg').exists()).toBe(true);
    expect(header.text()).not.toContain('复制日志');
    expect(header.text()).not.toContain('刷新');

    const callout = body.find('.callout-success');
    expect(callout.exists()).toBe(true);
    expect(callout.element.closest('[data-slot="scroll-area"]')).toBeNull();

    const pre = scrollArea.find('pre');
    expect(pre.exists()).toBe(true);
    expect(pre.classes()).not.toContain('modal-inset-surface');
    expect(pre.classes()).not.toContain('rounded-md');
    expect(pre.text()).toContain('line-1');

    const footerButtons = footer.findAll('button');
    expect(footerButtons.map((btn) => btn.text().trim())).toEqual(['刷新', '复制日志']);
    expect(footer.text()).not.toContain('关闭');

    await footerButtons[1].trigger('click');
    await flushPromises();
    expect(mockCopyTextToClipboard).toHaveBeenCalledWith('line-1\nline-2');
    expect(wrapper.emitted('flash')).toEqual([['运行日志已复制到剪贴板', false]]);

    await footerButtons[0].trigger('click');
    await flushPromises();
    expect(mockFetchWorkerLogs).toHaveBeenCalledWith('w1', { refresh: true });

    await closeBtn.trigger('click');
    expect(wrapper.emitted('update:logsShow')).toEqual([[false]]);
  });
});
