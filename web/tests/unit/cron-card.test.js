import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import { createI18n, setLocale } from '@/i18n/index.js';
import CronCard from '@/components/settings/sections/ServiceSettings/CronCard.vue';
import { resetOverlayStack } from '@/components/ui/overlay-stack.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';

const showToast = vi.fn();

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast }),
}));

const mountedWrappers = [];

function mountCronCard(overrides = {}, mountOptions = {}) {
  const settings = {
    ...DEFAULT_SETTINGS,
    cronSecret: '',
    hasCronSecret: false,
    hasEnvCronSecret: false,
    clearCronSecret: false,
    ...overrides,
  };

  const wrapper = mount(CronCard, {
    ...mountOptions,
    props: {
      settings,
      'onUpdate:settings': (next) => {
        wrapper.setProps({ settings: next });
      },
    },
    global: {
      plugins: [createI18n({ initialLocale: 'zh-CN' })],
    },
  });

  mountedWrappers.push(wrapper);
  return wrapper;
}

describe('CronCard', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setLocale('zh-CN');
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop().unmount();
    }
    resetOverlayStack();
    document.body.innerHTML = '';
  });

  it('moves built-in scheduler notice into header help tip and collapses external trigger endpoints by default when unconfigured', async () => {
    const wrapper = mountCronCard({}, { attachTo: document.body });

    expect(wrapper.find('[data-testid="cron-builtin-notice"]').exists()).toBe(false);
    expect(wrapper.find('#cron-secret-input').exists()).toBe(false);
    expect(wrapper.find('.callout-warning').exists()).toBe(false);

    const helpBtn = wrapper.find('button[aria-label="查看说明"]');
    expect(helpBtn.exists()).toBe(true);
    await helpBtn.trigger('click');
    await flushPromises();
    await nextTick();

    const popover = document.body.querySelector('[data-slot="popover-content"]');
    expect(popover).not.toBeNull();
    expect(popover.textContent).toContain('自部署版本已内置定时调度器');
    expect(popover.textContent).toContain('每 6 小时更新启用自动更新的订阅');

    const toggle = wrapper.find('[data-testid="cron-external-toggle"]');
    expect(toggle.exists()).toBe(true);
    await toggle.trigger('click');
    await nextTick();

    expect(wrapper.find('#cron-secret-input').exists()).toBe(true);
    expect(wrapper.find('[data-testid="cron-empty-hint"]').text()).toContain('请先配置 Cron Secret');
    expect(wrapper.find('[data-testid="cron-secret-status"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="cron-secret-clear-btn"]').exists()).toBe(false);
  });

  it('keeps showing freshly saved secret in current session after backend redacts cronSecret', async () => {
    const wrapper = mountCronCard();

    await wrapper.find('[data-testid="cron-external-toggle"]').trigger('click');
    await nextTick();

    const input = wrapper.find('#cron-secret-input');
    await input.setValue('my-secret-123');
    await nextTick();

    expect(wrapper.find('[data-testid="cron-empty-hint"]').exists()).toBe(false);
    expect(wrapper.find('input[aria-label*="订阅更新与通知"]').element.value).toContain(
      '/cron/subscriptions?secret=my-secret-123',
    );

    // Simulate backend save response: cronSecret redacted to '', hasCronSecret becomes true
    await wrapper.setProps({
      settings: {
        ...wrapper.props('settings'),
        cronSecret: '',
        hasCronSecret: true,
        clearCronSecret: false,
      },
    });
    await nextTick();

    expect(wrapper.find('[data-testid="cron-empty-hint"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="cron-secret-status"]').text()).toContain('已配置');
    expect(wrapper.find('[data-testid="cron-secret-clear-btn"]').text()).toContain('清除');
    expect(wrapper.find('[data-testid="cron-redacted-hint"]').exists()).toBe(false);
    expect(wrapper.find('input[aria-label*="订阅更新与通知"]').element.value).toContain(
      '/cron/subscriptions?secret=my-secret-123',
    );
  });

  it('shows saved state and placeholder task links when mounted with redacted hasCronSecret', () => {
    const wrapper = mountCronCard({
      cronSecret: '',
      hasCronSecret: true,
    });

    expect(wrapper.find('#cron-secret-input').exists()).toBe(true);
    expect(wrapper.find('[data-testid="cron-empty-hint"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="cron-secret-status"]').text()).toContain('已配置');
    expect(wrapper.find('[data-testid="cron-redacted-hint"]').exists()).toBe(true);
    expect(wrapper.find('#cron-secret-input').attributes('placeholder')).toContain('已配置密钥');
    expect(wrapper.find('input[aria-label*="订阅更新与通知"]').element.value).toContain(
      '/cron/subscriptions?secret=<YOUR_CRON_SECRET>',
    );
  });

  it('shows env configured state and placeholder links when hasEnvCronSecret is true', () => {
    const wrapper = mountCronCard({
      cronSecret: '',
      hasCronSecret: false,
      hasEnvCronSecret: true,
    });

    expect(wrapper.find('#cron-secret-input').exists()).toBe(true);
    expect(wrapper.find('[data-testid="cron-empty-hint"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="cron-secret-status"]').text()).toContain('已通过环境变量配置');
    expect(wrapper.find('[data-testid="cron-secret-clear-btn"]').exists()).toBe(false);
    expect(wrapper.find('input[aria-label*="订阅更新与通知"]').element.value).toContain(
      '/cron/subscriptions?secret=<YOUR_CRON_SECRET>',
    );
  });

  it('toggles clearCronSecret and undo clear cleanly', async () => {
    const wrapper = mountCronCard({
      cronSecret: '',
      hasCronSecret: true,
    });

    const clearBtn = wrapper.find('[data-testid="cron-secret-clear-btn"]');
    await clearBtn.trigger('click');
    await nextTick();

    expect(wrapper.props('settings').clearCronSecret).toBe(true);
    expect(clearBtn.text()).toContain('撤销清除');
    expect(wrapper.find('[data-testid="cron-empty-hint"]').exists()).toBe(true);

    await clearBtn.trigger('click');
    await nextTick();

    expect(wrapper.props('settings').clearCronSecret).toBe(false);
    expect(clearBtn.text()).toContain('清除');
    expect(wrapper.find('[data-testid="cron-empty-hint"]').exists()).toBe(false);
  });
});
