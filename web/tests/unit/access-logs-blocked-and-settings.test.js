import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import BasicSettings from '@/components/settings/sections/BasicSettings.vue';
import DashboardAnalyticsPanel from '@/components/analytics/DashboardAnalyticsPanel.vue';
import LogModal from '@/components/modals/LogModal.vue';
import { Select } from '@/components/ui/select/index.js';
import { createI18n } from '@/i18n/index.js';
import { appQueryClient } from '@/lib/query-client.js';
import { formatRejectReason } from '@/utils/access-log-format.js';

const { apiGet, apiDel, confirmActionMock, showToastMock } = vi.hoisted(() => ({
  apiGet: vi.fn(),
  apiDel: vi.fn(),
  confirmActionMock: vi.fn(),
  showToastMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  api: {
    get: apiGet,
    del: apiDel,
  },
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: confirmActionMock,
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: showToastMock }),
}));

vi.mock('echarts/core', () => ({
  use: vi.fn(),
  getMap: vi.fn(() => true),
  registerMap: vi.fn(),
  init: vi.fn(() => ({
    setOption: vi.fn(),
    resize: vi.fn(),
    dispose: vi.fn(),
  })),
}));

describe('formatRejectReason', () => {
  it('formats known, share_denied, unknown, and empty reasons', () => {
    const { t } = createI18n({ initialLocale: 'zh-CN' });

    expect(formatRejectReason('crawler_blocked', t)).toBe('爬虫/内置浏览器拦截');
    expect(formatRejectReason('share_denied:expired', t)).toBe('分享链接已到期');
    expect(formatRejectReason('rate_limited', t)).toBe('严格限频拦截 (429)');
    expect(formatRejectReason('custom_reason_code', t)).toBe('custom_reason_code');
    expect(formatRejectReason('', t)).toBe('访问被拒绝');
  });
});

describe('BasicSettings access log retention & blocked access controls', () => {
  it('renders controls when enableAccessLog is enabled, hides deprecated CF KV controls, and clamps retention days on blur', async () => {
    const settings = {
      fileName: 'MiHub',
      myToken: '',
      profileToken: 'sub',
      panelBasePath: '',
      enablePublicPage: true,
      enableAccessLog: true,
      recordBlockedSubAccess: true,
      accessLogRetentionDays: 30,
    };

    const wrapper = mount(BasicSettings, {
      props: {
        settings,
        disguiseConfig: { enabled: false, pageType: 'default', redirectUrl: '' },
        'onUpdate:settings': (next) => {
          Object.assign(settings, next);
          wrapper.setProps({ settings: { ...settings } });
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Switch: {
            props: ['modelValue'],
            emits: ['update:modelValue'],
            template: '<button type="button" @click="$emit(\'update:modelValue\', !modelValue)" />',
          },
        },
      },
    });
    await wrapper.vm.$nextTick();

    expect(wrapper.find('[data-testid="record-blocked-sub-access-switch"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="access-log-max-entries-input"]').exists()).toBe(false);
    expect(wrapper.text()).not.toContain('访问日志持久化模式');

    const daysInput = wrapper.get('[data-testid="access-log-retention-days-input"]');
    await daysInput.setValue('90');
    await flushPromises();
    expect(settings.accessLogRetentionDays).toBe(90);

    await daysInput.setValue('0');
    await daysInput.trigger('blur');
    await flushPromises();
    expect(settings.accessLogRetentionDays).toBe(1);

    await daysInput.setValue('500');
    await daysInput.trigger('blur');
    await flushPromises();
    expect(settings.accessLogRetentionDays).toBe(365);

    await wrapper.get('[data-testid="record-blocked-sub-access-switch"]').trigger('click');
    await flushPromises();
    expect(settings.recordBlockedSubAccess).toBe(false);
  });
});

describe('DashboardAnalyticsPanel blocked visualization, partial status & pagination', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    appQueryClient.clear();
    apiGet.mockReset();
    apiDel.mockReset();
    confirmActionMock.mockReset();
    showToastMock.mockReset();
  });

  it('shows top rejection reason chips, partial badges, search, and paginates >50 rows', async () => {
    const now = Date.now();
    const allEvents = [
      {
        id: 'b-1',
        outcome: 'blocked',
        rejectReason: 'crawler_blocked',
        httpStatus: 404,
        profileName: 'MainProf',
        clientIp: '8.8.8.8',
        clientName: 'TelegramBot',
        os: 'Unknown',
        device: 'Bot',
        deviceType: 'Bot',
        tsMs: now,
        durationMs: 0,
        nodeCount: 0,
      },
      {
        id: 'b-2',
        outcome: 'blocked',
        rejectReason: 'crawler_blocked',
        httpStatus: 404,
        profileName: 'MainProf',
        clientIp: '8.8.4.4',
        clientName: 'MicroMessenger',
        os: 'Unknown',
        device: 'Bot',
        deviceType: 'Bot',
        tsMs: now - 1000,
        durationMs: 0,
        nodeCount: 0,
      },
      {
        id: 'p-1',
        outcome: 'allowed',
        httpStatus: 200,
        profileName: 'MainProf',
        clientIp: '9.9.9.9',
        clientName: 'ClashMeta',
        os: 'Windows',
        device: 'PC',
        deviceType: 'Desktop',
        tsMs: now - 2000,
        durationMs: 12,
        nodeCount: 10,
        sourceCount: 2,
        successCount: 1,
        failCount: 1,
      },
    ];
    for (let i = 0; i < 55; i++) {
      allEvents.push({
        id: `s-${i}`,
        outcome: 'allowed',
        profileName: `AllowedProf-${i}`,
        clientIp: `1.1.1.${i % 250}`,
        clientName: 'ClashMeta',
        os: 'Windows',
        device: 'PC',
        deviceType: 'Desktop',
        tsMs: now - 3000 - i * 100,
        durationMs: 8,
        nodeCount: 5,
      });
    }

    apiGet.mockImplementation(async (url) => {
      const u = new URL(String(url), 'http://localhost');
      if (u.pathname === '/api/sub-access/summary') {
        return {
          success: true,
          data: {
            range: '24h',
            fromMs: now - 86400000,
            toMs: now,
            overview: {
              totalVisits: 58,
              uniqueVisitors: 20,
              realtimeVisits5m: 5,
              realtimeVisits1h: 58,
              allowedVisits: 56,
              blockedVisits: 2,
              errorVisits: 0,
              blockRate: 3.4,
              avgDurationMs: 10,
              topCountryCode: 'CN',
              topCountry: 'China',
              topCountryVisits: 40,
            },
            timeseries: [],
            breakdowns: {
              countries: [],
              cities: [],
              clients: [],
              browsers: [],
              browserTypes: [],
              oses: [],
              devices: [],
              deviceTypes: [],
              referers: [],
              languages: [],
              timezones: [],
              rejectReasons: [
                { key: 'crawler_blocked', label: 'crawler_blocked', count: 2, visitors: 2 },
                { key: 'rate_limited', label: 'rate_limited', count: 1, visitors: 1 },
              ],
              profiles: [],
            },
          },
        };
      }
      if (u.pathname === '/api/sub-access/geo') {
        return { success: true, data: { countries: [], cities: [] } };
      }
      if (u.pathname === '/api/sub-access/records') {
        const outcome = u.searchParams.get('outcome') || '';
        const rejectReason = u.searchParams.get('rejectReason') || '';
        const page = Number(u.searchParams.get('page') || 1);
        const pageSize = Number(u.searchParams.get('pageSize') || 50);
        const filtered = allEvents.filter((ev) => {
          if (outcome && ev.outcome !== outcome) return false;
          if (rejectReason && ev.rejectReason !== rejectReason) return false;
          return true;
        });
        const start = (page - 1) * pageSize;
        return {
          success: true,
          data: {
            items: filtered.slice(start, start + pageSize),
            total: filtered.length,
            page,
            pageSize,
            totalPages: Math.max(1, Math.ceil(filtered.length / pageSize)),
          },
        };
      }
      return { success: true, data: {} };
    });

    const wrapper = mount(DashboardAnalyticsPanel, {
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          RouterLink: { template: '<a><slot /></a>' },
        },
      },
    });
    await flushPromises();

    const reasonsBar = wrapper.get('[data-testid="analytics-reject-reasons-bar"]');
    expect(reasonsBar.text()).toContain('爬虫/内置浏览器拦截');
    expect(reasonsBar.text()).toContain('严格限频拦截 (429)');
    expect(wrapper.text()).toContain('部分失败');
    expect(wrapper.text()).toContain('源 2 / 成功 1');

    // Pagination shown because 58 > pageSize(50)
    expect(wrapper.text()).toContain('共 58 项');
    expect(wrapper.text()).toContain('/ 2');

    expect(wrapper.find('[data-testid="analytics-events-total-badge"]').exists()).toBe(false);
    expect(wrapper.get('[data-testid="analytics-events-subtitle"]').text()).toContain('共 58 条');

    // Click specific rejection reason chip -> only 2 crawler_blocked rows remain
    const crawlerChip = reasonsBar.findAll('button').find((b) => b.text().includes('爬虫/内置浏览器拦截'));
    expect(crawlerChip).toBeTruthy();
    await crawlerChip.trigger('click');
    await flushPromises();
    expect(wrapper.findAll('[data-testid="analytics-event-reject-reason"]')).toHaveLength(2);
    expect(wrapper.get('[data-testid="analytics-events-subtitle"]').text()).toContain('共 2 条');

    // Click clear reason filter -> unfiltered list is restored
    const clearBtn = reasonsBar.findAll('button').find((b) => b.text().includes('取消原因筛选'));
    expect(clearBtn).toBeTruthy();
    await clearBtn.trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="analytics-events-subtitle"]').text()).toContain('共 58 条');
    expect(wrapper.text()).toContain('共 58 项');

    // Toggle reason chip on and back off -> unfiltered list is restored
    await crawlerChip.trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="analytics-events-subtitle"]').text()).toContain('共 2 条');

    await crawlerChip.trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="analytics-events-subtitle"]').text()).toContain('共 58 条');
    wrapper.unmount();
  });
});

describe('LogModal blocked status support', () => {
  beforeEach(() => {
    appQueryClient.clear();
    apiGet.mockReset();
    apiDel.mockReset();
    confirmActionMock.mockReset();
    showToastMock.mockReset();
  });

  it('displays reject badge and filters allowed vs blocked logs', async () => {
    const events = [
      {
        id: 'ok-1',
        profileName: 'ProfOne',
        tsMs: Date.now(),
        outcome: 'allowed',
        clientIp: '1.1.1.1',
        clientName: 'Clash',
        userAgent: 'Clash',
      },
      {
        id: 'blk-1',
        profileName: 'ProfOne',
        tsMs: Date.now() - 1000,
        outcome: 'blocked',
        rejectReason: 'share_denied:expired',
        httpStatus: 404,
        clientIp: '2.2.2.2',
        clientName: 'Clash',
        userAgent: 'Clash',
      },
    ];
    apiGet.mockImplementation(async (url) => {
      const u = new URL(String(url), 'http://localhost');
      const outcome = u.searchParams.get('outcome') || '';
      const filtered = outcome ? events.filter((ev) => ev.outcome === outcome) : events;
      return {
        data: {
          items: filtered,
          total: filtered.length,
          page: 1,
          pageSize: 20,
          totalPages: 1,
        },
      };
    });

    const wrapper = mount(LogModal, {
      props: { show: false, filterProfileName: 'ProfOne' },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Teleport: true,
          RouterLink: { template: '<a><slot /></a>' },
        },
      },
    });

    await wrapper.setProps({ show: true });
    await flushPromises();

    expect(wrapper.get('[data-testid="log-modal-reject-badge"]').text()).toBe('分享链接已到期');

    const statusSelect = wrapper
      .findAllComponents(Select)
      .find((s) => s.find('[data-testid="logs-status-filter"]').exists());
    await statusSelect.vm.$emit('update:modelValue', 'blocked');
    await flushPromises();
    expect(wrapper.text()).toContain('2.2.2.2');
    expect(wrapper.text()).not.toContain('1.1.1.1');

    await statusSelect.vm.$emit('update:modelValue', 'allowed');
    await flushPromises();
    expect(wrapper.text()).toContain('1.1.1.1');
    expect(wrapper.text()).not.toContain('2.2.2.2');
  });
});
