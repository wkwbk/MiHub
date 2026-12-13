// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { ref } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import { useThemeStore } from '@/stores/useThemeStore.js';
import { shouldReloadForChunkError } from '@/utils/chunk-reload.js';
import { useListPagination } from '@/composables/useListPagination.js';
import { createProfileShare } from '@/lib/api.js';
import { api } from '@/lib/http.js';
import SystemLogsPanel from '@/components/log-center/SystemLogsPanel.vue';

const fetchSystemLogsMock = vi.hoisted(() => vi.fn());
const clearSystemLogsMock = vi.hoisted(() => vi.fn());
const updateSystemLogSettingsMock = vi.hoisted(() => vi.fn());
const downloadSystemLogFileMock = vi.hoisted(() => vi.fn());
const confirmActionMock = vi.hoisted(() => vi.fn());
const showToastMock = vi.hoisted(() => vi.fn());

vi.mock('@/lib/system-logs-api.js', () => ({
  fetchSystemLogs: (...args) => fetchSystemLogsMock(...args),
  clearSystemLogs: (...args) => clearSystemLogsMock(...args),
  updateSystemLogSettings: (...args) => updateSystemLogSettingsMock(...args),
  downloadSystemLogFile: (...args) => downloadSystemLogFileMock(...args),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: showToastMock }),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => confirmActionMock(...args),
}));

vi.mock('@/utils/import-file.js', () => ({
  downloadBlobFile: vi.fn(),
}));

class MockEventSource {
  static instances = [];

  constructor(url) {
    this.url = url;
    this.listeners = new Map();
    this.closed = false;
    this.onerror = null;
    MockEventSource.instances.push(this);
  }

  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }

  emit(type, data) {
    const fns = this.listeners.get(type) || [];
    for (const fn of fns) {
      fn({ data: typeof data === 'string' ? data : JSON.stringify(data) });
    }
  }

  close() {
    this.closed = true;
  }
}

const PassThroughStub = { template: '<div><slot /></div>' };
const SelectStub = {
  props: ['modelValue', 'disabled'],
  emits: ['update:modelValue'],
  template: '<div class="select-stub"><slot /></div>',
};
const SwitchStub = {
  props: ['modelValue', 'disabled'],
  emits: ['update:modelValue'],
  template: '<button type="button" role="switch" @click="$emit(\'update:modelValue\', !modelValue)" />',
};

describe('batch 2 audit regressions', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    localStorage.clear();
    document.documentElement.className = '';
    MockEventSource.instances = [];
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  it('falls back to prefers-color-scheme when stored theme is invalid', () => {
    localStorage.setItem('theme', 'invalid-theme');
    window.matchMedia = vi.fn().mockImplementation((query) => ({
      matches: query === '(prefers-color-scheme: dark)',
    }));

    const store = useThemeStore();
    store.initTheme();

    expect(store.theme).toBe('dark');
    expect(document.documentElement.classList.contains('dark')).toBe(true);
  });

  it('returns false from shouldReloadForChunkError when sessionStorage.setItem silently fails', () => {
    vi.stubGlobal('sessionStorage', {
      getItem: () => null,
      setItem: () => {},
      removeItem: () => {},
    });

    expect(shouldReloadForChunkError()).toBe(false);
  });

  it('clamps paginatedItems immediately on the same tick when list shrinks', () => {
    const items = ref(Array.from({ length: 25 }, (_, i) => i + 1));
    const { paginatedItems, changePage } = useListPagination(items, { defaultPageSize: 10 });

    changePage(3);
    expect(paginatedItems.value).toEqual([21, 22, 23, 24, 25]);

    items.value = [1, 2];
    expect(paginatedItems.value).toEqual([1, 2]);
  });

  it('rejects createProfileShare when response data is missing', async () => {
    vi.spyOn(api, 'post').mockResolvedValueOnce({ success: true });

    await expect(createProfileShare('profile-1', {})).rejects.toThrow('Empty profile share response');
  });

  it('slices SystemLogsPanel rows to 150 initially, coalesces SSE bursts in RAF, and cancels RAF on unmount', async () => {
    const initialEntries = Array.from({ length: 220 }, (_, idx) => {
      const seq = 220 - idx;
      return {
        seq,
        time: '2026-12-13T10:00:00Z',
        level: 'INFO',
        module: 'api',
        message: `msg-${seq}`,
        attrs: {},
      };
    });

    fetchSystemLogsMock.mockResolvedValue({
      entries: initialEntries,
      total: 220,
      hasMore: false,
      level: 'info',
      format: 'text',
      logHttpAll: false,
      bufferSize: 220,
      bufferCap: 2000,
      files: [{ name: 'master.log', size: 100, modTime: '2026-12-13T10:00:00Z', current: true }],
    });

    const rafQueue = [];
    let nextRafId = 1;
    const rafMock = vi.fn((cb) => {
      const id = nextRafId++;
      rafQueue.push({ id, cb });
      return id;
    });
    const cancelRafMock = vi.fn((id) => {
      const idx = rafQueue.findIndex((item) => item.id === id);
      if (idx !== -1) rafQueue.splice(idx, 1);
    });

    vi.stubGlobal('EventSource', MockEventSource);
    vi.stubGlobal('requestAnimationFrame', rafMock);
    vi.stubGlobal('cancelAnimationFrame', cancelRafMock);

    const wrapper = mount(SystemLogsPanel, {
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Select: SelectStub,
          SelectContent: PassThroughStub,
          SelectItem: PassThroughStub,
          SelectTrigger: PassThroughStub,
          SelectValue: PassThroughStub,
          Switch: SwitchStub,
        },
      },
    });
    await flushPromises();

    // Initial render capped at 150 rows + show-more footer button.
    expect(wrapper.findAll('[data-testid="system-log-row"]').length).toBe(150);
    const showMoreBtn = wrapper.find('[data-testid="system-logs-show-more"]');
    expect(showMoreBtn.exists()).toBe(true);

    // Expanding shows all 220 loaded rows and hides show-more.
    await showMoreBtn.trigger('click');
    await flushPromises();
    expect(wrapper.findAll('[data-testid="system-log-row"]').length).toBe(220);
    expect(wrapper.find('[data-testid="system-logs-show-more"]').exists()).toBe(false);

    // Burst SSE frames: leading edge applies immediately, duplicates dropped, trailing frames coalesced into 1 RAF.
    expect(MockEventSource.instances.length).toBe(1);
    const es = MockEventSource.instances[0];
    es.emit('ready', { level: 'info' });
    for (const seq of [221, 222, 222, 223]) {
      es.emit('log', {
        seq,
        time: '2026-12-13T10:01:00Z',
        level: 'INFO',
        module: 'api',
        message: `msg-${seq}`,
        attrs: {},
      });
    }
    await flushPromises();

    expect(rafMock).toHaveBeenCalledTimes(1);
    expect(wrapper.findAll('[data-testid="system-log-row"]').length).toBe(221);

    // Run coalesced animation frame -> applies 222 and 223 in newest-first order.
    expect(rafQueue.length).toBe(1);
    rafQueue.shift().cb();
    await flushPromises();

    const rowsAfterFlush = wrapper.findAll('[data-testid="system-log-row"]');
    expect(rowsAfterFlush.length).toBe(223);
    expect(rowsAfterFlush[0].text()).toContain('msg-223');
    expect(rowsAfterFlush[1].text()).toContain('msg-222');
    expect(rowsAfterFlush[2].text()).toContain('msg-221');

    // Emit another event to arm a pending RAF, then unmount and verify cancellation.
    es.emit('log', {
      seq: 224,
      time: '2026-12-13T10:02:00Z',
      level: 'INFO',
      module: 'api',
      message: 'msg-224',
      attrs: {},
    });
    expect(rafMock).toHaveBeenCalledTimes(2);
    const pendingId = rafQueue[0].id;

    wrapper.unmount();
    expect(cancelRafMock).toHaveBeenCalledWith(pendingId);
    expect(es.closed).toBe(true);
  });
});
