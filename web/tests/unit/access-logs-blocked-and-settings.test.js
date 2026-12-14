import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import BasicSettings from '@/components/settings/sections/BasicSettings.vue';
import AccessLogsPanel from '@/components/log-center/AccessLogsPanel.vue';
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

const mountedWrappers = [];

afterEach(() => {
  while (mountedWrappers.length > 0) {
    mountedWrappers.pop()?.unmount();
  }
  document.body.innerHTML = '';
});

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
  it('renders controls when enableAccessLog is enabled, updates valid values, and clamps on blur', async () => {
    const settings = {
      fileName: 'MiHub',
      myToken: '',
      profileToken: 'sub',
      panelBasePath: '',
      enablePublicPage: true,
      enableAccessLog: true,
      accessLogPersistenceMode: 'light',
      recordBlockedSubAccess: true,
      accessLogMaxEntries: 200,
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
    mountedWrappers.push(wrapper);
    await wrapper.vm.$nextTick();

    expect(wrapper.find('[data-testid="record-blocked-sub-access-switch"]').exists()).toBe(true);

    const maxEntriesInput = wrapper.get('[data-testid="access-log-max-entries-input"]');
    await maxEntriesInput.setValue('500');
    await flushPromises();
    expect(settings.accessLogMaxEntries).toBe(500);

    await maxEntriesInput.setValue('10');
    await maxEntriesInput.trigger('blur');
    await flushPromises();
    expect(settings.accessLogMaxEntries).toBe(50);

    await maxEntriesInput.setValue('99999');
    await maxEntriesInput.trigger('blur');
    await flushPromises();
    expect(settings.accessLogMaxEntries).toBe(10000);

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

describe('AccessLogsPanel blocked visualization & pagination', () => {
  beforeEach(() => {
    appQueryClient.clear();
    apiGet.mockReset();
    apiDel.mockReset();
    confirmActionMock.mockReset();
    showToastMock.mockReset();
  });

  it('shows summary counts, top rejection reason chips, filtering, and paginates >50 rows', async () => {
    const now = Date.now();
    const mockEntries = [
      {
        id: 'b-1',
        status: 'blocked',
        rejectReason: 'crawler_blocked',
        httpStatus: 404,
        profileName: 'MainProf',
        clientIp: '8.8.8.8',
        userAgent: 'TelegramBot',
        timestamp: now,
      },
      {
        id: 'b-2',
        status: 'blocked',
        rejectReason: 'crawler_blocked',
        httpStatus: 404,
        profileName: 'MainProf',
        clientIp: '8.8.4.4',
        userAgent: 'MicroMessenger',
        timestamp: now - 1000,
      },
      {
        id: 'b-3',
        status: 'blocked',
        rejectReason: 'rate_limited',
        httpStatus: 429,
        profileName: 'MainProf',
        clientIp: '9.9.9.9',
        userAgent: 'ClashMeta/1.18',
        timestamp: now - 2000,
      },
    ];
    for (let i = 0; i < 55; i++) {
      mockEntries.push({
        id: `s-${i}`,
        status: 'success',
        profileName: `AllowedProf-${i}`,
        clientIp: `1.1.1.${i % 250}`,
        userAgent: 'ClashMeta/1.18',
        timestamp: now - 3000 - i * 100,
      });
    }

    apiGet.mockResolvedValue({ success: true, data: mockEntries });

    const wrapper = mount(AccessLogsPanel, {
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(wrapper);
    await flushPromises();

    expect(wrapper.get('[data-testid="access-summary-total"]').text()).toContain('58');
    expect(wrapper.get('[data-testid="access-summary-allowed"]').text()).toContain('55');
    expect(wrapper.get('[data-testid="access-summary-blocked"]').text()).toContain('3');

    const reasonsBar = wrapper.get('[data-testid="access-reject-reasons-bar"]');
    expect(reasonsBar.text()).toContain('爬虫/内置浏览器拦截');
    expect(reasonsBar.text()).toContain('严格限频拦截 (429)');

    // Pagination shown because 58 > pageSize(50)
    expect(wrapper.text()).toContain('共 58 项');
    expect(wrapper.text()).toContain('/ 2');

    // Click blocked summary pill -> only 3 blocked rows remain
    await wrapper.get('[data-testid="access-summary-blocked"]').trigger('click');
    await flushPromises();
    expect(wrapper.findAll('[data-testid="access-log-reject-reason"]')).toHaveLength(3);

    // Click specific rejection reason chip -> only 2 crawler_blocked rows remain
    const crawlerChip = reasonsBar.findAll('button').find((b) => b.text().includes('爬虫/内置浏览器拦截'));
    expect(crawlerChip).toBeTruthy();
    await crawlerChip.trigger('click');
    await flushPromises();
    expect(wrapper.findAll('[data-testid="access-log-reject-reason"]')).toHaveLength(2);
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
    apiGet.mockResolvedValue({
      data: [
        {
          id: 'ok-1',
          profileName: 'ProfOne',
          timestamp: Date.now(),
          status: 'success',
          clientIp: '1.1.1.1',
          userAgent: 'Clash',
        },
        {
          id: 'blk-1',
          profileName: 'ProfOne',
          timestamp: Date.now() - 1000,
          status: 'blocked',
          rejectReason: 'share_denied:expired',
          httpStatus: 404,
          clientIp: '2.2.2.2',
          userAgent: 'Clash',
        },
      ],
    });

    const wrapper = mount(LogModal, {
      props: { show: false, filterProfileName: 'ProfOne' },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Teleport: true },
      },
    });
    mountedWrappers.push(wrapper);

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
