import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DOMWrapper, flushPromises } from '@vue/test-utils';
import MasterOpsModals from '@/components/agents/modals/MasterOpsModals.vue';
import { mountWithPlugins } from '../helpers/mount.js';

const { mockFetchConfigPreview, mockCopyTextToClipboard } = vi.hoisted(() => ({
  mockFetchConfigPreview: vi.fn(),
  mockCopyTextToClipboard: vi.fn(),
}));

vi.mock('@/lib/agent-api.js', () => ({
  fetchAgentWorkerConfigPreview: (...args) => mockFetchConfigPreview(...args),
}));

vi.mock('@/utils/clipboard.js', () => ({
  copyTextToClipboard: (...args) => mockCopyTextToClipboard(...args),
}));

function createDeferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

describe('MasterOpsModals', () => {
  beforeEach(() => {
    mockFetchConfigPreview.mockReset();
    mockCopyTextToClipboard.mockReset();
    mockCopyTextToClipboard.mockResolvedValue(true);
  });

  afterEach(() => {
    document.body.innerHTML = '';
    vi.clearAllMocks();
  });

  it('places the X close button in DialogHeader, tabs on a dedicated row, flattened preview body, and Copy JSON in DialogFooter', async () => {
    const deferred = createDeferred();
    mockFetchConfigPreview.mockReturnValue(deferred.promise);

    const { wrapper } = mountWithPlugins(MasterOpsModals, {
      attachTo: document.body,
      props: {
        previewShow: true,
        previewWorker: { id: 'w1', name: 'BIDA', online: true, configVersion: 2 },
      },
    });
    const body = new DOMWrapper(document.body);
    await wrapper.vm.$nextTick();

    const header = body.find('[data-slot="dialog-header"]');
    const tabsList = body.find('[data-slot="tabs-list"]');
    const scrollArea = body.find('[data-slot="scroll-area"]');
    const footer = body.find('[data-slot="dialog-footer"]');

    const closeBtn = header.find('button[aria-label="关闭"]');
    expect(closeBtn.exists()).toBe(true);
    expect(closeBtn.find('svg').exists()).toBe(true);
    expect(header.find('[role="tab"]').exists()).toBe(false);
    expect(header.text()).not.toContain('复制 JSON');

    expect(tabsList.exists()).toBe(true);
    expect(tabsList.classes()).toContain('w-full');
    expect(tabsList.element.closest('[data-slot="dialog-header"]')).toBeNull();
    expect(tabsList.element.closest('[data-slot="scroll-area"]')).toBeNull();
    const tabButtons = tabsList.findAll('button[role="tab"]');
    expect(tabButtons.map((btn) => btn.text())).toEqual(['Xray Config', 'sing-box Config']);

    const previewPre = scrollArea.find('pre');
    expect(previewPre.exists()).toBe(true);
    expect(previewPre.classes()).not.toContain('modal-inset-surface');
    expect(previewPre.classes()).not.toContain('rounded-md');

    const footerButtons = footer.findAll('button');
    expect(footerButtons).toHaveLength(1);
    const copyBtn = footerButtons[0];
    expect(copyBtn.text()).toContain('复制 JSON');
    expect(footer.text()).not.toContain('关闭');
    expect(copyBtn.attributes('disabled')).toBeDefined();

    deferred.resolve({
      success: true,
      workerName: 'BIDA',
      configVersion: 2,
      xrayConfig: '{"routing":{}}',
      singboxConfig: '',
    });
    await flushPromises();

    expect(copyBtn.attributes('disabled')).toBeUndefined();

    await copyBtn.trigger('click');
    await flushPromises();
    expect(mockCopyTextToClipboard).toHaveBeenCalledWith('{"routing":{}}');
    expect(wrapper.emitted('flash')).toEqual([['配置 JSON 已复制到剪贴板', false]]);

    const singboxTab = tabButtons.find((btn) => btn.text().includes('sing-box Config'));
    expect(singboxTab).toBeDefined();
    await singboxTab.trigger('mousedown', { button: 0, ctrlKey: false });
    await singboxTab.trigger('click');
    await flushPromises();
    await wrapper.vm.$nextTick();
    expect(copyBtn.attributes('disabled')).toBeDefined();

    await closeBtn.trigger('click');
    expect(wrapper.emitted('update:previewShow')).toEqual([[false]]);
  });
});
