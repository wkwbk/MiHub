import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { createI18n } from '@/i18n/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import WebdavBackupSettings from '@/components/settings/sections/WebdavBackupSettings.vue';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: vi.fn() }),
}));

const mountedWrappers = [];

afterEach(() => {
  while (mountedWrappers.length > 0) {
    mountedWrappers.pop()?.unmount();
  }
  document.body.innerHTML = '';
  vi.restoreAllMocks();
});

describe('SettingHelpTip component & WebDAV decluttered layout', () => {
  it('hides explanation text by default and opens popover content on click for info and warning tones', async () => {
    const infoWrapper = mount(SettingHelpTip, {
      attachTo: document.body,
      props: {
        content: 'Detailed explanation text',
        tone: 'info',
        testId: 'help-tip-info',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'en-US' })],
      },
    });
    mountedWrappers.push(infoWrapper);

    expect(document.body.textContent).not.toContain('Detailed explanation text');

    await infoWrapper.get('[data-testid="help-tip-info"]').trigger('click');
    await flushPromises();
    await nextTick();

    expect(document.body.textContent).toContain('Detailed explanation text');

    const warningWrapper = mount(SettingHelpTip, {
      attachTo: document.body,
      props: {
        tone: 'warning',
        testId: 'help-tip-warning',
      },
      slots: {
        default: '<span>Security warning slot content</span>',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'en-US' })],
      },
    });
    mountedWrappers.push(warningWrapper);

    await warningWrapper.get('[data-testid="help-tip-warning"]').trigger('click');
    await flushPromises();
    await nextTick();

    const popovers = document.body.querySelectorAll('[data-slot="popover-content"]');
    const lastPopover = popovers[popovers.length - 1];
    expect(lastPopover?.textContent).toContain('Security warning slot content');
    expect(lastPopover?.className).toContain('popover-surface-warning');
    expect(lastPopover?.className).not.toContain('bg-status-warning-bg');
  });

  it('closes open popover automatically on window or container scroll and cleans up listeners', async () => {
    const addSpy = vi.spyOn(window, 'addEventListener');
    const removeSpy = vi.spyOn(window, 'removeEventListener');

    const scrollContainer = document.createElement('div');
    document.body.appendChild(scrollContainer);

    const wrapper = mount(SettingHelpTip, {
      attachTo: scrollContainer,
      props: {
        content: 'Scroll dismiss content',
        tone: 'warning',
        testId: 'help-tip-scroll',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'en-US' })],
      },
    });
    mountedWrappers.push(wrapper);

    await wrapper.get('[data-testid="help-tip-scroll"]').trigger('click');
    await flushPromises();
    await nextTick();

    expect(document.body.textContent).toContain('Scroll dismiss content');
    expect(addSpy).toHaveBeenCalledWith(
      'scroll',
      expect.any(Function),
      expect.objectContaining({ capture: true, passive: true }),
    );

    // Inner/ancestor scrollable element scroll events do not bubble, so capture phase must dismiss it.
    scrollContainer.dispatchEvent(new Event('scroll', { bubbles: false }));
    await flushPromises();
    await nextTick();

    expect(document.body.textContent).not.toContain('Scroll dismiss content');
    expect(removeSpy).toHaveBeenCalledWith('scroll', expect.any(Function), { capture: true });

    // Re-open and verify window scroll also dismisses it.
    await wrapper.get('[data-testid="help-tip-scroll"]').trigger('click');
    await flushPromises();
    await nextTick();

    expect(document.body.textContent).toContain('Scroll dismiss content');

    window.dispatchEvent(new Event('scroll'));
    await flushPromises();
    await nextTick();

    expect(document.body.textContent).not.toContain('Scroll dismiss content');

    // Re-open and verify unmount cleans up the scroll listener.
    await wrapper.get('[data-testid="help-tip-scroll"]').trigger('click');
    await flushPromises();
    await nextTick();

    const removeCallsBeforeUnmount = removeSpy.mock.calls.filter(([type]) => type === 'scroll').length;
    wrapper.unmount();
    const removeCallsAfterUnmount = removeSpy.mock.calls.filter(([type]) => type === 'scroll').length;
    expect(removeCallsAfterUnmount).toBeGreaterThan(removeCallsBeforeUnmount);
  });

  it('keeps WebdavBackupSettings free of permanent warning callout blocks while exposing controls and help tips', async () => {
    const queryClient = new QueryClient({
      defaultOptions: {
        queries: { retry: false },
        mutations: { retry: false },
      },
    });
    const wrapper = mount(WebdavBackupSettings, {
      attachTo: document.body,
      props: {
        settings: {
          cronSecret: 'cron-123',
          webdavBackup: {
            ...DEFAULT_SETTINGS.webdavBackup,
            enabled: true,
          },
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' }), [VueQueryPlugin, { queryClient }]],
        stubs: {
          Select: true,
        },
      },
    });
    mountedWrappers.push(wrapper);
    await flushPromises();

    expect(wrapper.find('.callout-warning').exists()).toBe(false);
    expect(wrapper.text()).toContain('同步备份系统设置');
    expect(wrapper.text()).toContain('同步备份 Agent Hub 状态');
    expect(wrapper.text()).not.toContain('安全提示：备份文件可能包含');

    const tipButtons = wrapper.findAll('button[aria-label="查看说明"]');
    expect(tipButtons.length).toBeGreaterThanOrEqual(5);

    await tipButtons[1].trigger('click');
    await flushPromises();
    await nextTick();

    expect(document.body.textContent).toContain('安全提示：备份文件可能包含');
  });
});
