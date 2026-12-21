import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n, i18n, setLocale } from '@/i18n/index.js';
import TabbedSettingCard from '@/components/settings/TabbedSettingCard.vue';
import CloudBackupSettings from '@/components/settings/sections/CloudBackupSettings.vue';
import CustomPagesSettings from '@/components/settings/sections/CustomPagesSettings.vue';
import PublicResourcesCard from '@/components/settings/sections/PublicResourcesCard.vue';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: vi.fn() }),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: vi.fn().mockResolvedValue(true),
}));

vi.mock('@/lib/api/resources.js', () => ({
  fetchPublicResource: vi.fn((endpoint) => {
    if (endpoint === API_ENDPOINTS.CLIENTS) {
      return Promise.resolve({
        success: true,
        data: {
          enabled: true,
          items: [
            {
              id: 'clash-verge',
              name: 'Clash Verge Rev',
              description: 'Desktop client',
              platforms: ['windows'],
              url: 'https://github.com/clash-verge-rev/clash-verge-rev',
              enabled: true,
            },
          ],
        },
      });
    }
    if (endpoint === API_ENDPOINTS.PUBLIC_CORES) {
      return Promise.resolve({
        success: true,
        data: {
          enabled: false,
          items: [
            {
              id: 'mihomo',
              name: 'Mihomo',
              category: 'multipurpose',
              description: 'Rule-based proxy core',
              url: 'https://github.com/MetaCubeX/mihomo',
              enabled: true,
            },
          ],
        },
      });
    }
    return Promise.resolve({
      success: true,
      data: {
        enabled: true,
        items: [
          {
            id: 'fast',
            name: 'FAST',
            category: 'speedtest',
            description: 'Speed test',
            url: 'https://fast.com',
            enabled: true,
          },
        ],
      },
    });
  }),
  savePublicResource: vi.fn((_endpoint, nextConfig) => Promise.resolve({ success: true, data: nextConfig })),
  initPublicResource: vi.fn(),
}));

vi.mock('@/lib/api/backup.js', () => ({
  testWebdavConnection: vi.fn(),
  runWebdavBackup: vi.fn(),
  runWebdavSqliteBackup: vi.fn(),
  listWebdavBackups: vi.fn(),
  downloadWebdavBackup: vi.fn(),
  restoreWebdavBackup: vi.fn(),
  deleteWebdavBackup: vi.fn(),
  testR2Connection: vi.fn(),
  runR2Backup: vi.fn(),
  runR2SqliteBackup: vi.fn(),
  listR2Backups: vi.fn(),
  downloadR2Backup: vi.fn(),
  restoreR2Backup: vi.fn(),
  deleteR2Backup: vi.fn(),
}));

describe('TabbedSettingCard & unified card-embedded tabs', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    setLocale('zh-CN');
  });

  it('renders inset tabs inside SettingCard, optional status dots, and emits update:modelValue', async () => {
    const wrapper = mount(TabbedSettingCard, {
      props: {
        title: '测试卡片',
        description: '测试描述',
        modelValue: 'a',
        tabsTestId: 'sample-tabs',
        tabs: [
          { value: 'a', label: '选项 A', enabled: true, testId: 'tab-a' },
          { value: 'b', label: '选项 B', enabled: false, testId: 'tab-b' },
          { value: 'c', label: '选项 C', testId: 'tab-c' },
        ],
      },
      slots: {
        default: '<div class="inner-content">内容</div>',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    const list = wrapper.find('[data-testid="sample-tabs"]');
    expect(list.classes()).toContain('grid-cols-3');
    expect(list.classes()).toContain('bg-inset');
    expect(list.classes()).toContain('p-1');
    const tabA = wrapper.find('[data-testid="tab-a"]');
    expect(tabA.classes()).toContain('min-h-8');
    expect(tabA.classes()).toContain('font-medium');
    expect(tabA.classes()).not.toContain('data-[state=active]:font-semibold');
    expect(tabA.classes()).not.toContain('transition-colors');
    expect(tabA.classes()).not.toContain('transition-all');
    expect(wrapper.find('[data-testid="tab-a"] span.bg-emerald-500').exists()).toBe(true);
    expect(wrapper.find('[data-testid="tab-b"] span.bg-line-strong').exists()).toBe(true);
    expect(wrapper.find('[data-testid="tab-c"] span.rounded-full').exists()).toBe(false);

    await wrapper.find('[data-testid="tab-b"]').trigger('mousedown', { button: 0, ctrlKey: false });
    await flushPromises();
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual(['b']);
  });

  it('switches between WebDAV and Cloudflare R2 inside a single CloudBackupSettings card', async () => {
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const settings = {
      webdavBackup: { ...DEFAULT_SETTINGS.webdavBackup, enabled: false },
      r2Backup: { ...DEFAULT_SETTINGS.r2Backup, enabled: true },
    };

    const wrapper = mount(CloudBackupSettings, {
      props: {
        settings,
        'onUpdate:settings': (next) => wrapper.setProps({ settings: next }),
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' }), [VueQueryPlugin, { queryClient }]],
        stubs: {
          Select: true,
        },
      },
    });

    // Only one outer card shell (section.card-shadow)
    expect(wrapper.findAll('section.card-shadow')).toHaveLength(1);
    expect(wrapper.find('[data-testid="cloud-backup-subtab-webdav"] span.bg-line-strong').exists()).toBe(true);
    expect(wrapper.find('[data-testid="cloud-backup-subtab-r2"] span.bg-emerald-500').exists()).toBe(true);

    // Since only R2 is enabled, R2 tab is active automatically on initial mount
    expect(
      wrapper
        .find(`button[aria-label="${i18n.t('settings.remoteBackup.enable', { provider: 'Cloudflare R2' })}"]`)
        .exists(),
    ).toBe(true);

    // Switch to WebDAV tab and verify enable switch updates indicator dot dynamically
    await wrapper
      .find('[data-testid="cloud-backup-subtab-webdav"]')
      .trigger('mousedown', { button: 0, ctrlKey: false });
    await flushPromises();
    const wdSwitch = wrapper.find(
      `button[aria-label="${i18n.t('settings.remoteBackup.enable', { provider: 'WebDAV' })}"]`,
    );
    expect(wdSwitch.exists()).toBe(true);
    await wdSwitch.trigger('click');
    await flushPromises();
    expect(wrapper.props('settings').webdavBackup.enabled).toBe(true);
    expect(wrapper.find('[data-testid="cloud-backup-subtab-webdav"] span.bg-emerald-500').exists()).toBe(true);
    expect(wrapper.findAll('section.card-shadow')).toHaveLength(1);
  });

  it('switches between Public Page and Portal Page inside a single CustomPagesSettings card', async () => {
    const settings = {
      customPage: { ...DEFAULT_SETTINGS.customPage, enabled: false },
      portalCustomPage: { ...DEFAULT_SETTINGS.portalCustomPage, enabled: false },
    };

    const wrapper = mount(CustomPagesSettings, {
      props: {
        settings,
        'onUpdate:settings': (next) => wrapper.setProps({ settings: next }),
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          CustomPagePreviewPane: true,
          Dialog: true,
        },
      },
    });

    expect(wrapper.findAll('section.card-shadow')).toHaveLength(1);
    expect(wrapper.find('[data-testid="custom-page-enable-switch"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="custom-page-subtab-public"] span.bg-line-strong').exists()).toBe(true);

    await wrapper.find('[data-testid="custom-page-enable-switch"]').trigger('click');
    await flushPromises();
    expect(wrapper.props('settings').customPage.enabled).toBe(true);
    expect(wrapper.find('[data-testid="custom-page-subtab-public"] span.bg-emerald-500').exists()).toBe(true);

    await wrapper.find('[data-testid="custom-page-subtab-portal"]').trigger('mousedown', { button: 0, ctrlKey: false });
    await flushPromises();
    expect(wrapper.find('[data-testid="portal-custom-page-enable-switch"]').exists()).toBe(true);
    expect(wrapper.findAll('section.card-shadow')).toHaveLength(1);
  });

  it('merges Clients, Cores, and Websites into a single PublicResourcesCard with status dots and compact list rows', async () => {
    const wrapper = mount(PublicResourcesCard, {
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    await flushPromises();

    expect(wrapper.findAll('section.card-shadow')).toHaveLength(1);
    expect(wrapper.find('[data-testid="public-resources-tab-clients"] span.bg-emerald-500').exists()).toBe(true);
    expect(wrapper.find('[data-testid="public-resources-tab-cores"] span.bg-line-strong').exists()).toBe(true);
    expect(wrapper.find('[data-testid="public-resources-tab-links"] span.bg-emerald-500').exists()).toBe(true);

    expect(wrapper.text()).not.toContain('客户端管理');
    expect(wrapper.text()).toContain('已启用');
    expect(wrapper.text()).toContain('重置默认');
    expect(wrapper.text()).toContain('新增客户端');
    expect(wrapper.text()).toContain('Clash Verge Rev');
    expect(wrapper.findAll('[data-testid="resource-collection-row"]')).toHaveLength(2);

    await wrapper
      .find('[data-testid="public-resources-tab-cores"]')
      .trigger('mousedown', { button: 0, ctrlKey: false });
    await flushPromises();
    expect(wrapper.findAll('section.card-shadow')).toHaveLength(1);
    expect(wrapper.text()).toContain('已禁用');

    await wrapper
      .find('[data-testid="public-resources-tab-links"]')
      .trigger('mousedown', { button: 0, ctrlKey: false });
    await flushPromises();
    expect(wrapper.text()).toContain('FAST');

    wrapper.unmount();
  });
});
