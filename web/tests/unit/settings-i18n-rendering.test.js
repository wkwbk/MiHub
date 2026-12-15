import { nextTick } from 'vue';
import { describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import BasicSettings from '@/components/settings/sections/BasicSettings.vue';
import ClientSettings from '@/components/settings/sections/ClientSettings.vue';
import TransformCard from '@/components/settings/sections/ServiceSettings/TransformCard.vue';
import RuleTemplateModal from '@/components/modals/RuleTemplateModal.vue';
import NotificationChannelsCard from '@/components/settings/sections/ServiceSettings/NotificationChannelsCard.vue';
import TelegramBotCard from '@/components/settings/sections/ServiceSettings/TelegramBotCard.vue';
import AgentDnsProvidersCard from '@/components/settings/sections/ServiceSettings/AgentDnsProvidersCard.vue';
import SystemSettings from '@/components/settings/sections/SystemSettings.vue';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { createI18n } from '@/i18n/index.js';

vi.mock('@/lib/http.js', () => ({
  request: vi.fn(async () => ({ success: true })),
  api: {
    get: vi.fn(async (url) => {
      if (url === '/api/clients') {
        return {
          success: true,
          data: {
            enabled: true,
            items: [
              {
                id: 'clash-verge',
                name: 'Clash Verge',
                icon: '🌐',
                description: 'Desktop client',
                platforms: ['windows'],
                url: 'https://example.com',
                repo: 'example/client',
              },
            ],
          },
        };
      }
      return { success: true, data: [] };
    }),
    post: vi.fn(async () => ({ success: true, data: [] })),
    del: vi.fn(async () => ({ success: true, data: [] })),
  },
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: vi.fn() }),
}));

const englishMountOptions = () => ({
  global: {
    plugins: [createPinia(), createI18n({ initialLocale: 'en-US' })],
    stubs: {
      Teleport: true,
    },
  },
});

const expectNoChineseOrKeys = (text) => {
  expect(text).not.toMatch(/[\u4e00-\u9fff]/);
  expect(text).not.toContain('settings.');
};

describe('settings page English translations', () => {
  it('renders BasicSettings access control copy in English', async () => {
    const wrapper = mount(BasicSettings, {
      attachTo: document.body,
      props: {
        settings: {
          fileName: '',
          myToken: 'token',
          profileToken: 'profile-token',
          panelBasePath: '/admin-gate',
          enablePublicPage: true,
          enableAccessLog: false,
          accessLogMode: 'light',
          showRemainingTraffic: true,
          autoUpdateInterval: 0,
          defaultLocale: 'en-US',
        },
        disguiseConfig: {
          enabled: true,
          pageType: 'redirect',
          redirectUrl: 'example.com',
        },
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'en-US' })],
      },
    });
    await flushPromises();
    await nextTick();

    expect(wrapper.text()).toContain('Default display language');
    expect(wrapper.text()).toContain('Web Access Control');
    expect(wrapper.text()).toContain('Allow public page without login');
    expect(wrapper.text()).toContain('Allow browsers to open subscription links');
    expect(wrapper.text()).toContain('Response when blocked');
    expect(wrapper.text()).toContain('Redirect target URL');
    expect(wrapper.text()).toContain('English');
    wrapper.unmount();
    document.body.innerHTML = '';
  });

  it('renders ClientSettings management copy in English', async () => {
    const wrapper = mount(ClientSettings, englishMountOptions());
    await flushPromises();

    expect(wrapper.text()).toContain('Client Management');
    expect(wrapper.text()).toContain('Expand');
    expectNoChineseOrKeys(wrapper.text());

    await wrapper.get('[data-testid="resource-collection-toggle"]').trigger('click');
    await flushPromises();

    expect(wrapper.text()).toContain('Collapse');
    expect(wrapper.text()).toContain('Reset defaults');
    expect(wrapper.text()).toContain('Add client');
    expect(wrapper.text()).toContain('Up');
    expect(wrapper.text()).toContain('Down');
    expect(wrapper.text()).toContain('Edit');
    expectNoChineseOrKeys(wrapper.text());
  });

  it('renders service cards in English without leaking keys', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);

    const transform = mount(TransformCard, {
      props: {
        settings: {
          transformMode: 'external',
          templateConfig: '',
          skipCertVerify: false,
          enableUdp: true,
          enableFlagEmoji: true,
          externalBackend: {
            url: 'subapi.cmliussss.net',
            templateUrl: '',
            sort: false,
            tfo: false,
            list: false,
          },
          subconverter: {
            engineMode: 'external',
            defaultBackend: 'api.v1.mk',
            defaultOptions: {
              udp: true,
              emoji: true,
              scv: true,
              tfo: false,
              sort: false,
              list: false,
            },
          },
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'en-US' }), pinia],
        stubs: {
          TransformSelector: true,
          RuleTemplateModal: true,
        },
      },
    });

    expect(transform.text()).toContain('Routing & Conversion Mode');
    expect(transform.text()).toContain('Smart Routing');
    expect(transform.text()).toContain('Rule Template');
    expect(transform.text()).toContain('External Backend');
    expect(transform.text()).toContain('Common Conversion Options');
    expect(transform.text()).toContain('Test backend availability');
    expectNoChineseOrKeys(transform.text());

    await transform.get('[data-testid="mode-btn-smart"]').trigger('mousedown', { button: 0, ctrlKey: false });
    await flushPromises();
    expectNoChineseOrKeys(transform.text());

    await transform.get('[data-testid="mode-btn-template"]').trigger('mousedown', { button: 0, ctrlKey: false });
    await flushPromises();
    expectNoChineseOrKeys(transform.text());

    const channels = mount(NotificationChannelsCard, {
      props: {
        settings: {
          notifications: DEFAULT_SETTINGS.notifications,
        },
      },
      ...englishMountOptions(),
    });

    expect(channels.text()).toContain('Notification channels & events');
    expect(channels.text()).toContain('Panel notifications');
    expect(channels.text()).toContain('Agent alerts');
    expectNoChineseOrKeys(channels.text());

    await channels.get('[data-testid="notify-events-tab-agent"]').trigger('mousedown', { button: 0, ctrlKey: false });
    await flushPromises();
    expect(channels.text()).toContain('Server offline');
    expectNoChineseOrKeys(channels.text());

    const tgBot = mount(TelegramBotCard, {
      props: {
        settings: {
          telegramPushConfig: {
            enabled: true,
            useSharedBot: false,
            botToken: '',
            webhookSecret: '',
            allowedUserIds: [],
            allowAllUsers: false,
          },
        },
      },
      ...englishMountOptions(),
    });

    expect(tgBot.text()).toContain('Telegram Interactive Bot');
    expect(tgBot.text()).toContain('Webhook Secret (required)');
    expect(tgBot.text()).toContain('Reuse channel bot');
    expectNoChineseOrKeys(tgBot.text());

    const agentDns = mount(AgentDnsProvidersCard, englishMountOptions());
    await flushPromises();
    expect(agentDns.text()).toContain('DNS Provider Credentials');
    expect(agentDns.text()).toContain('Manage DNS');
    expect(agentDns.text()).toContain('Add DNS Credential');
    expectNoChineseOrKeys(agentDns.text());

    const rules = mount(RuleTemplateModal, {
      props: { show: true },
      global: {
        plugins: [createI18n({ initialLocale: 'en-US' }), pinia],
        stubs: { Teleport: true },
      },
    });
    await flushPromises();

    expect(rules.text()).toContain('Custom rule templates');
    expect(rules.text()).toContain('No custom rule templates yet');
    expectNoChineseOrKeys(rules.text());
  });

  it('renders SystemSettings storage backup and external api copy in English', () => {
    const wrapper = mount(SystemSettings, {
      props: {
        settings: {
          storageType: 'sqlite',
          externalApi: { enabled: true, tokens: [{ name: 'default', token: 'secret' }] },
        },
        exportBackup: vi.fn(),
        importBackup: vi.fn(),
        handleReset: vi.fn(),
      },
      ...englishMountOptions(),
    });

    expect(wrapper.text()).toContain('Change admin password');
    expect(wrapper.text()).toContain('Current password');
    expect(wrapper.text()).toContain('New password');
    expect(wrapper.text()).toContain('Confirm new password');
    expect(wrapper.text()).toContain('Update password');
    expect(wrapper.text()).toContain('External management API');
    expect(wrapper.text()).toContain('Bearer token');
    expect(wrapper.text()).toContain('Generate random token');
    expect(wrapper.text()).toContain('Backup and restore');
    expect(wrapper.text()).toContain('Export full backup');
    expect(wrapper.text()).toContain('Export state');
    expectNoChineseOrKeys(wrapper.text());
  });
});
