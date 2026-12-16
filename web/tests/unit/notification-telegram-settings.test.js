import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import NotificationChannelsCard from '@/components/settings/sections/ServiceSettings/NotificationChannelsCard.vue';
import TelegramBotCard from '@/components/settings/sections/ServiceSettings/TelegramBotCard.vue';

const { mockTestNotificationChannel, mockSetupTelegramPushBot } = vi.hoisted(() => ({
  mockTestNotificationChannel: vi.fn(),
  mockSetupTelegramPushBot: vi.fn(),
}));

vi.mock('@/lib/api.js', () => ({
  testNotificationChannel: (...args) => mockTestNotificationChannel(...args),
  setupTelegramPushBot: (...args) => mockSetupTelegramPushBot(...args),
}));


function mountCard(Component, settings) {
  const pinia = createPinia();
  setActivePinia(pinia);
  const wrapper = mount(Component, {
    props: {
      settings,
      'onUpdate:settings': (next) => wrapper.setProps({ settings: next }),
    },
    global: {
      plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
      stubs: {
        Teleport: true,
      },
    },
  });
  return wrapper;
}

describe('Unified NotificationChannelsCard & TelegramBotCard', () => {
  beforeEach(() => {
    mockTestNotificationChannel.mockReset();
    mockSetupTelegramPushBot.mockReset();
  });

  it('toggles channels, clears/undoes secrets, tests TG & Webhook, and switches panel/agent tabs', async () => {
    mockTestNotificationChannel.mockResolvedValue({ success: true, message: 'OK' });

    const wrapper = mountCard(NotificationChannelsCard, {
      notifications: {
        ...structuredClone(DEFAULT_SETTINGS.notifications),
        telegram: {
          enabled: true,
          botToken: '',
          chatId: '10001',
          hasBotToken: true,
          clearBotToken: false,
        },
        webhook: {
          enabled: false,
          url: 'https://hooks.example.com/alert',
          secret: '',
          hasSecret: true,
          clearSecret: false,
        },
      },
    });
    await flushPromises();

    // Status dots reflect panelEvents=true and agentAlerts=false
    expect(wrapper.find('[data-testid="notify-events-tab-panel"] span.bg-emerald-500').exists()).toBe(true);
    expect(wrapper.find('[data-testid="notify-events-tab-agent"] span.bg-line-strong').exists()).toBe(true);

    // Clear & undo Telegram token
    await wrapper.get('[data-testid="notify-tg-clear-token-btn"]').trigger('click');
    await flushPromises();
    expect(wrapper.props('settings').notifications.telegram.clearBotToken).toBe(true);
    expect(wrapper.get('[data-testid="notify-test-telegram-btn"]').attributes('disabled')).toBeDefined();

    await wrapper.get('[data-testid="notify-tg-clear-token-btn"]').trigger('click');
    await flushPromises();
    expect(wrapper.props('settings').notifications.telegram.clearBotToken).toBe(false);

    // Test Telegram button sends channel='telegram'
    await wrapper.get('[data-testid="notify-test-telegram-btn"]').trigger('click');
    await flushPromises();
    expect(mockTestNotificationChannel).toHaveBeenCalledWith({
      channel: 'telegram',
      botToken: undefined,
      chatId: '10001',
    });

    // Clear Webhook secret and test Webhook -> sends skipSavedSecret=true
    await wrapper.get('[data-testid="notify-channel-webhook-switch"]').trigger('click');
    await wrapper.get('[data-testid="notify-webhook-clear-secret-btn"]').trigger('click');
    await wrapper.get('[data-testid="notify-test-webhook-btn"]').trigger('click');
    await flushPromises();
    expect(mockTestNotificationChannel).toHaveBeenCalledWith({
      channel: 'webhook',
      webhookUrl: 'https://hooks.example.com/alert',
      webhookSecret: undefined,
      skipSavedSecret: true,
    });

    // Switch to Agent alerts tab and enable agentAlerts -> dot turns emerald
    await wrapper.get('[data-testid="notify-events-tab-agent"]').trigger('mousedown', { button: 0, ctrlKey: false });
    await flushPromises();
    await wrapper.get('[data-testid="notify-agent-enable-switch"]').trigger('click');
    await flushPromises();
    expect(wrapper.find('[data-testid="notify-events-tab-agent"] span.bg-emerald-500').exists()).toBe(true);
  });

  it('collapses TelegramBotCard by default, switches shared/dedicated bot mode, quick-fills chatId, and validates secret', async () => {
    mockSetupTelegramPushBot.mockResolvedValue({ success: true, webhook: { ok: true } });

    const wrapper = mountCard(TelegramBotCard, {
      notifications: {
        ...structuredClone(DEFAULT_SETTINGS.notifications),
        telegram: {
          enabled: true,
          botToken: '111:SHARED-TOKEN',
          chatId: '123456789',
          hasBotToken: false,
        },
      },
      telegramPushConfig: {
        enabled: false,
        useSharedBot: true,
        botToken: '',
        webhookSecret: '',
        allowedUserIds: [],
        allowAllUsers: false,
      },
    });
    await flushPromises();

    // Collapsed by default
    expect(wrapper.find('[data-testid="telegram-bot-mode-tabs"]').exists()).toBe(false);

    // Enable interactive Bot
    await wrapper.get('[data-testid="telegram-bot-enable-switch"]').trigger('click');
    await flushPromises();
    expect(wrapper.find('[data-testid="telegram-bot-mode-tabs"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="telegram-bot-shared-ready"]').exists()).toBe(true);

    // Quick-fill default Chat ID into allowlist
    await wrapper.get('[data-testid="telegram-bot-fill-default-chat"]').trigger('click');
    await flushPromises();
    expect(wrapper.props('settings').telegramPushConfig.allowedUserIds).toEqual(['123456789']);
    expect(wrapper.find('[data-testid="telegram-bot-fill-default-chat"]').exists()).toBe(false);

    // Invalid webhook secret warning
    await wrapper.get('#telegram-bot-webhook-secret').setValue('bad secret #');
    await flushPromises();
    expect(wrapper.text()).toContain('当前 Secret 包含 Telegram 不允许的字符');

    await wrapper.get('#telegram-bot-webhook-secret').setValue('valid_secret-123');
    await flushPromises();

    // Sync in shared mode uses shared token
    await wrapper.get('[data-testid="telegram-bot-sync-btn"]').trigger('click');
    await flushPromises();
    expect(mockSetupTelegramPushBot).toHaveBeenCalledWith({
      useSharedBot: true,
      botToken: '111:SHARED-TOKEN',
      webhookSecret: 'valid_secret-123',
      pollingMode: false,
    });

    // Switch to dedicated bot mode -> sync disabled until dedicated token entered
    await wrapper
      .get('[data-testid="telegram-bot-mode-dedicated"]')
      .trigger('mousedown', { button: 0, ctrlKey: false });
    await flushPromises();
    expect(wrapper.props('settings').telegramPushConfig.useSharedBot).toBe(false);
    expect(wrapper.get('[data-testid="telegram-bot-sync-btn"]').attributes('disabled')).toBeDefined();

    await wrapper.get('#telegram-bot-dedicated-token').setValue('222:DEDICATED-TOKEN');
    await flushPromises();
    await wrapper.get('[data-testid="telegram-bot-sync-btn"]').trigger('click');
    await flushPromises();
    expect(mockSetupTelegramPushBot).toHaveBeenLastCalledWith({
      useSharedBot: false,
      botToken: '222:DEDICATED-TOKEN',
      webhookSecret: 'valid_secret-123',
      pollingMode: false,
    });

    // Enable Long Polling mode -> forwards pollingMode: true and renders polling sync message
    mockSetupTelegramPushBot.mockResolvedValueOnce({ success: true, mode: 'polling' });
    await wrapper.get('[data-testid="telegram-polling-mode-switch"]').trigger('click');
    await flushPromises();
    expect(wrapper.props('settings').telegramPushConfig.pollingMode).toBe(true);
    await wrapper.get('[data-testid="telegram-bot-sync-btn"]').trigger('click');
    await flushPromises();
    expect(mockSetupTelegramPushBot).toHaveBeenLastCalledWith({
      useSharedBot: false,
      botToken: '222:DEDICATED-TOKEN',
      webhookSecret: 'valid_secret-123',
      pollingMode: true,
    });
    expect(wrapper.text()).toContain('Long Polling 模式已启用');
  });

  it('configures Agent alert chatId override and tests notification channel via NotificationChannelsCard', async () => {
    mockTestNotificationChannel.mockResolvedValue({ success: true, message: '测试成功，消息已发送。' });

    const wrapper = mountCard(NotificationChannelsCard, {
      notifications: {
        ...structuredClone(DEFAULT_SETTINGS.notifications),
        telegram: { enabled: true, botToken: '123:abc', chatId: '10001', hasBotToken: true },
        agentAlerts: {
          enabled: false,
          telegramChatIdOverride: '',
          events: { workerOffline: true, coreError: true, certExpiring: true, quotaWarning: true, maxIpAlert: true },
        },
      },
    });
    await flushPromises();

    await wrapper.get('[data-testid="notify-events-tab-agent"]').trigger('mousedown', { button: 0, ctrlKey: false });
    await flushPromises();
    await wrapper.get('[data-testid="notify-agent-enable-switch"]').trigger('click');
    await flushPromises();
    await wrapper.get('#agent-alert-chat-override').setValue('-100123456');
    await flushPromises();
    await wrapper.get('[data-testid="notify-test-agent-chat-btn"]').trigger('click');
    await flushPromises();

    expect(wrapper.props('settings').notifications.agentAlerts.enabled).toBe(true);
    expect(wrapper.props('settings').notifications.agentAlerts.telegramChatIdOverride).toBe('-100123456');
    expect(mockTestNotificationChannel).toHaveBeenCalledWith({
      channel: 'telegram',
      botToken: '123:abc',
      chatId: '-100123456',
    });
    expect(wrapper.text()).toContain('测试成功，消息已发送。');
  });
});
