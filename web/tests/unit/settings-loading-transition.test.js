import { flushPromises, mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';
import { createI18n } from '@/i18n/index.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';

function createDeferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const basicDeferred = createDeferred();
const homeDeferred = createDeferred();

vi.mock('@/components/settings/sections/BasicSettings.vue', async () => {
  await basicDeferred.promise;
  return {
    default: {
      name: 'BasicSettings',
      template: '<div data-testid="basic-section-content">Basic Content</div>',
    },
  };
});

vi.mock('@/components/settings/sections/HomeSettings.vue', async () => {
  await homeDeferred.promise;
  return {
    default: {
      name: 'HomeSettings',
      template: '<div data-testid="home-section-content">Home Content</div>',
    },
  };
});

import SettingsContent from '@/components/settings/SettingsContent.vue';

function mountSettingsContent(props = {}) {
  return mount(SettingsContent, {
    props: {
      activeTab: 'basic',
      settings: { ...DEFAULT_SETTINGS },
      isLoading: true,
      ...props,
    },
    global: {
      plugins: [createI18n({ initialLocale: 'zh-CN' })],
      stubs: {
        SettingsLayout: {
          template: '<div><slot name="sidebar" /><slot /><slot name="footer" /></div>',
        },
        SettingsSidebar: true,
      },
    },
  });
}

describe('SettingsContent loading transition', () => {
  it('keeps the loading card visible after API loading finishes until the active section chunk resolves', async () => {
    const wrapper = mountSettingsContent({ activeTab: 'basic', isLoading: true });

    // Initial API loading state
    expect(wrapper.find('[data-testid="settings-loading-card"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="basic-section-content"]').exists()).toBe(false);

    // API finishes before BasicSettings async chunk resolves
    await wrapper.setProps({ isLoading: false });

    // Loading card must stay visible (no blank-background gap)
    expect(wrapper.find('[data-testid="settings-loading-card"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="basic-section-content"]').exists()).toBe(false);

    // Resolve the BasicSettings chunk
    basicDeferred.resolve();
    await flushPromises();

    // Atomic swap: loading card disappears and section content is rendered
    expect(wrapper.find('[data-testid="settings-loading-card"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="basic-section-content"]').exists()).toBe(true);
    expect(wrapper.emitted('content-ready')?.[0]).toEqual(['basic']);

    // Switching to an unloaded tab shows loading card without unmounting previously visited tab
    await wrapper.setProps({ activeTab: 'home' });
    expect(wrapper.find('[data-testid="settings-loading-card"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="basic-section-content"]').exists()).toBe(true);

    // Resolve HomeSettings chunk
    homeDeferred.resolve();
    await flushPromises();

    expect(wrapper.find('[data-testid="settings-loading-card"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="home-section-content"]').exists()).toBe(true);
    expect(wrapper.emitted('content-ready')?.[1]).toEqual(['home']);

    wrapper.unmount();
  });

  it('disables the save button and blocks save shortcut when there are no changes', async () => {
    const wrapper = mountSettingsContent({ activeTab: 'basic', isLoading: false, hasChanges: false });
    await flushPromises();

    const saveBtn = wrapper.find('[data-testid="settings-save-button"]');
    expect(saveBtn.attributes('disabled')).toBeDefined();

    await saveBtn.trigger('click');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 's', ctrlKey: true }));
    expect(wrapper.emitted('save')).toBeUndefined();

    // Enabling changes unlocks the save button
    await wrapper.setProps({ hasChanges: true });
    expect(saveBtn.attributes('disabled')).toBeUndefined();

    await saveBtn.trigger('click');
    expect(wrapper.emitted('save')).toHaveLength(1);

    // Reverting changes disables the save button again
    await wrapper.setProps({ hasChanges: false });
    expect(saveBtn.attributes('disabled')).toBeDefined();

    wrapper.unmount();
  });
});
