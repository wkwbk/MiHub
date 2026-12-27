import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createMemoryHistory, createRouter } from 'vue-router';
import AnalyticsBreakdownCard from '@/components/analytics/AnalyticsBreakdownCard.vue';
import DashboardAnalyticsPanel from '@/components/analytics/DashboardAnalyticsPanel.vue';
import NavActionGroup from '@/components/layout/NavActionGroup.vue';
import { createI18n } from '@/i18n/index.js';
import { appQueryClient } from '@/lib/query-client.js';
import { buildPanelRoutes } from '@/router/index.js';
import { countryCodeToFlag, getCountryDisplayName } from '@/utils/country-flag.js';
import { buildWorldGeoJson } from '@/utils/world-map.js';
import DashboardView from '@/views/DashboardView.vue';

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

vi.mock('@/components/modals/ImportModal.vue', () => ({
  default: { name: 'ImportModal', template: '<div />' },
}));
vi.mock('@/components/modals/ProfileModal.vue', () => ({
  default: { name: 'ProfileModal', template: '<div />' },
}));
vi.mock('@/components/modals/LogModal.vue', () => ({
  default: { name: 'LogModal', template: '<div />' },
}));
vi.mock('@/components/modals/QRCodeModal.vue', () => ({
  default: { name: 'QRCodeModal', template: '<div />' },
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

afterEach(() => {
  sessionStorage.clear();
});

describe('world-map helpers', () => {
  it('builds GeoJSON features keyed by ISO alpha-2 country codes, excludes AQ, and splits antimeridian jumps', () => {
    const geo = buildWorldGeoJson();
    const names = new Set(geo.features.map((f) => f.properties?.name));
    expect(names.has('CN')).toBe(true);
    expect(names.has('US')).toBe(true);
    expect(names.has('JP')).toBe(true);
    expect(names.has('RU')).toBe(true);
    expect(names.has('FJ')).toBe(true);
    expect(names.has('AQ')).toBe(false);
    for (const feat of geo.features) {
      const polys = feat.geometry?.type === 'Polygon' ? [feat.geometry.coordinates] : feat.geometry?.coordinates || [];
      for (const poly of polys) {
        for (const ring of poly) {
          for (let i = 1; i < ring.length; i++) {
            expect(Math.abs(ring[i][0] - ring[i - 1][0])).toBeLessThanOrEqual(180);
          }
        }
      }
    }
    expect(countryCodeToFlag('CN')).toBe('🇨🇳');
    expect(getCountryDisplayName('US', 'United States', 'en-US')).toContain('United States');
  });
});

describe('AnalyticsBreakdownCard', () => {
  it('switches dimension tabs and renders ranked bars', async () => {
    const wrapper = mount(AnalyticsBreakdownCard, {
      props: {
        title: '地理与时区',
        tabs: [
          {
            key: 'countries',
            label: '国家',
            kind: 'country',
            items: [{ key: 'CN', label: 'China', count: 12, visitors: 5 }],
          },
          {
            key: 'timezones',
            label: '时区',
            items: [{ key: 'Asia/Shanghai', label: 'Asia/Shanghai', count: 8, visitors: 4 }],
          },
        ],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    expect(wrapper.text()).toContain('🇨🇳');
    expect(wrapper.text()).toContain('12');
    expect(wrapper.get('[data-testid="breakdown-item-count"]').text()).toBe('1 项');
    expect(wrapper.find('[data-testid="breakdown-expand-btn"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="breakdown-more-btn"]').exists()).toBe(false);

    await wrapper.get('[data-testid="breakdown-tab-timezones"]').trigger('mousedown', { button: 0, ctrlKey: false });
    await flushPromises();
    expect(wrapper.text()).toContain('Asia/Shanghai');
    expect(wrapper.text()).toContain('8');
    expect(wrapper.get('[data-testid="breakdown-item-count"]').text()).toBe('1 项');
  });

  it('truncates card list to Top 6 and shows all items inside the expand modal', async () => {
    const items = Array.from({ length: 8 }, (_, idx) => ({
      key: `client-${idx + 1}`,
      label: `Client-${idx + 1}`,
      count: 20 - idx,
      visitors: 10 - idx,
    }));
    const wrapper = mount(AnalyticsBreakdownCard, {
      props: {
        title: '设备与客户端',
        tabs: [{ key: 'clients', label: '代理客户端', items }],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    expect(wrapper.text()).toContain('Client-1');
    expect(wrapper.text()).toContain('Client-6');
    expect(wrapper.text()).not.toContain('Client-8');
    expect(wrapper.find('[data-testid="breakdown-more-btn"]').exists()).toBe(false);
    expect(wrapper.get('[data-testid="breakdown-expand-btn"]').text()).toContain('全部 8 项');

    await wrapper.get('[data-testid="breakdown-expand-btn"]').trigger('click');
    await flushPromises();

    const modalList = document.body.querySelector('[data-testid="breakdown-modal-list"]');
    expect(modalList).not.toBeNull();
    expect(modalList?.textContent).toContain('Client-8');
  });
});

describe('DashboardAnalyticsPanel', () => {
  let pinia;

  beforeEach(() => {
    sessionStorage.clear();
    pinia = createPinia();
    setActivePinia(pinia);
    appQueryClient.clear();
    apiGet.mockReset();
    apiDel.mockReset();
    confirmActionMock.mockReset();
    showToastMock.mockReset();

    apiGet.mockImplementation(async (url) => {
      if (String(url).startsWith('/api/sub-access/summary')) {
        return {
          success: true,
          data: {
            range: '24h',
            fromMs: Date.now() - 86400000,
            toMs: Date.now(),
            overview: {
              totalVisits: 42,
              uniqueVisitors: 15,
              realtimeVisits5m: 4,
              realtimeVisits1h: 12,
              allowedVisits: 38,
              blockedVisits: 4,
              errorVisits: 0,
              blockRate: 9.5,
              avgDurationMs: 28,
              topCountryCode: 'CN',
              topCountry: 'China',
              topCountryVisits: 30,
            },
            timeseries: [
              { tsMs: Date.now() - 3600000, totalVisits: 10, allowedVisits: 9, blockedVisits: 1, uniqueVisitors: 5 },
              { tsMs: Date.now(), totalVisits: 32, allowedVisits: 29, blockedVisits: 3, uniqueVisitors: 10 },
            ],
            breakdowns: {
              countries: [{ key: 'CN', label: 'China', count: 30, visitors: 10 }],
              cities: [{ key: 'Shanghai', label: 'Shanghai', extra: 'CN', count: 18, visitors: 7 }],
              clients: [{ key: 'Clash Verge', label: 'Clash Verge', extra: 'proxy', count: 25, visitors: 9 }],
              browsers: [{ key: 'Chrome', label: 'Chrome', extra: 'Desktop Browser', count: 8, visitors: 4 }],
              browserTypes: [{ key: 'Proxy Client', label: 'Proxy Client', count: 34, visitors: 11 }],
              oses: [{ key: 'Windows', label: 'Windows', count: 20, visitors: 8 }],
              devices: [{ key: 'Windows PC', label: 'Windows PC', extra: 'Desktop', count: 20, visitors: 8 }],
              deviceTypes: [{ key: 'Desktop', label: 'Desktop', count: 28, visitors: 10 }],
              referers: [{ key: 't.me', label: 't.me', count: 6, visitors: 3 }],
              languages: [{ key: 'zh-CN', label: 'zh-CN', count: 8, visitors: 4 }],
              timezones: [{ key: 'Asia/Shanghai', label: 'Asia/Shanghai', count: 30, visitors: 10 }],
              rejectReasons: [{ key: 'crawler_blocked', label: 'crawler_blocked', count: 4, visitors: 2 }],
              profiles: [{ key: 'prof-1', label: 'MainSub', count: 42, visitors: 15 }],
            },
          },
        };
      }
      if (String(url).startsWith('/api/sub-access/geo')) {
        return {
          success: true,
          data: {
            countries: [{ code: 'CN', name: 'China', visits: 30, visitors: 10, blocked: 2 }],
            cities: [
              {
                city: 'Shanghai',
                countryCode: 'CN',
                country: 'China',
                lat: 31.23,
                lon: 121.47,
                visits: 18,
                visitors: 7,
              },
            ],
          },
        };
      }
      if (String(url).startsWith('/api/sub-access/records')) {
        return {
          success: true,
          data: {
            items: [
              {
                id: 'ev-100',
                tsMs: Date.now(),
                profileId: 'prof-1',
                profileName: 'MainSub',
                accessType: 'portal',
                outcome: 'allowed',
                httpStatus: 200,
                visitorHash: 'abc',
                clientIp: '1.2.3.4',
                countryCode: 'CN',
                country: 'China',
                city: 'Shanghai',
                timezone: 'Asia/Shanghai',
                clientKind: 'browser',
                clientName: 'Chrome',
                browser: 'Chrome',
                browserType: 'Desktop Browser',
                os: 'Windows',
                device: 'Windows PC',
                deviceType: 'Desktop',
                refererHost: 't.me',
                language: 'zh-CN',
                durationMs: 22,
                nodeCount: 18,
              },
            ],
            total: 1,
            page: 1,
            pageSize: 50,
            totalPages: 1,
          },
        };
      }
      return { success: true, data: {} };
    });
  });

  async function createTestRouter(initialPath = '/panel/dashboard?tab=analytics') {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: buildPanelRoutes('/panel'),
    });
    await router.push(initialPath);
    await router.isReady();
    return router;
  }

  it('renders KPIs, breakdowns, recent visits, and updates range filters', async () => {
    const router = await createTestRouter('/panel/dashboard?tab=analytics');
    const wrapper = mount(DashboardAnalyticsPanel, {
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    await flushPromises();

    expect(wrapper.get('[data-testid="kpi-realtime"]').text()).toBe('4');
    expect(wrapper.get('[data-testid="kpi-total"]').text()).toBe('42');
    expect(wrapper.get('[data-testid="kpi-visitors"]').text()).toBe('15');
    expect(wrapper.get('[data-testid="kpi-blocked"]').text()).toBe('4');
    expect(wrapper.get('[data-testid="kpi-top-country"]').text()).toContain('🇨🇳');
    expect(wrapper.text()).toContain('MainSub');
    expect(wrapper.text()).toContain('Shanghai');
    expect(wrapper.text()).toContain('Asia/Shanghai');
    expect(wrapper.text()).toContain('t.me');
    expect(wrapper.text()).toContain('zh-CN');

    await wrapper.get('[data-testid="analytics-range-7d"]').trigger('click');
    await flushPromises();
    expect(apiGet.mock.calls.some(([url]) => String(url).includes('range=7d'))).toBe(true);

    // Search input debounces and queries /api/sub-access/records with q=
    await wrapper.get('[data-testid="analytics-events-search"]').setValue('Shanghai');
    await vi.waitFor(() => {
      expect(
        apiGet.mock.calls.some(
          ([url]) => String(url).startsWith('/api/sub-access/records') && String(url).includes('q=Shanghai'),
        ),
      ).toBe(true);
    });

    // Clear analytics calls DELETE /api/sub-access
    apiDel.mockResolvedValue({ success: true });
    confirmActionMock.mockResolvedValue(true);
    await wrapper.get('[data-testid="analytics-clear-btn"]').trigger('click');
    await flushPromises();
    expect(apiDel).toHaveBeenCalledWith('/api/sub-access');
  });

  it('renders overview tab on DashboardView by default without fetching analytics, and lazy-loads analytics on tab switch', async () => {
    const router = await createTestRouter('/panel/dashboard');
    const wrapper = mount(DashboardView, {
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          StatCards: true,
          RightPanel: true,
          ImportModal: true,
          ProfileModal: true,
          LogModal: true,
          QRCodeModal: true,
        },
      },
    });
    await flushPromises();

    expect(wrapper.get('[data-testid="dashboard-tab-overview"]').attributes('data-state')).toBe('active');
    expect(wrapper.find('[data-testid="kpi-realtime"]').exists()).toBe(false);
    expect(apiGet.mock.calls.some(([url]) => String(url).startsWith('/api/sub-access'))).toBe(false);

    await wrapper.get('[data-testid="dashboard-tab-analytics"]').trigger('mousedown', { button: 0 });
    await vi.waitFor(() => {
      expect(apiGet.mock.calls.some(([url]) => String(url).startsWith('/api/sub-access/summary'))).toBe(true);
    });
    await flushPromises();

    expect(router.currentRoute.value.query.tab).toBe('analytics');
    expect(wrapper.get('[data-testid="kpi-realtime"]').text()).toBe('4');

    await wrapper.get('[data-testid="dashboard-tab-overview"]').trigger('mousedown', { button: 0 });
    await flushPromises();
    expect(router.currentRoute.value.query.tab).toBeUndefined();
    expect(wrapper.find('[data-testid="kpi-realtime"]').exists()).toBe(false);
  });

  it('opens analytics tab with profileId when visiting /panel/dashboard?tab=analytics&profileId=prof-1', async () => {
    const router = await createTestRouter('/panel/dashboard?tab=analytics&profileId=prof-1');
    const wrapper = mount(DashboardView, {
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          StatCards: true,
          RightPanel: true,
          ImportModal: true,
          ProfileModal: true,
          LogModal: true,
          QRCodeModal: true,
        },
      },
    });
    await vi.waitFor(() => {
      expect(
        apiGet.mock.calls.some(
          ([url]) => String(url).startsWith('/api/sub-access/summary') && String(url).includes('profileId=prof-1'),
        ),
      ).toBe(true);
    });
    await flushPromises();
    expect(wrapper.get('[data-testid="dashboard-tab-analytics"]').attributes('data-state')).toBe('active');
  });

  it('sets hasWorkspaceSubnav on the Dashboard route', () => {
    const panelRoutes = buildPanelRoutes('/panel');
    const dashboardRoute = panelRoutes.find((r) => r.name === 'Dashboard');
    expect(dashboardRoute?.meta?.hasWorkspaceSubnav).toBe(true);
  });

  it('does not render standalone analytics or logs buttons in NavActionGroup even when logged in', async () => {
    const router = await createTestRouter('/panel/dashboard');
    const wrapper = mount(NavActionGroup, {
      props: { isLoggedIn: true },
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    expect(wrapper.find('[data-testid="nav-analytics-btn"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="nav-logs-btn"]').exists()).toBe(false);
  });
});
