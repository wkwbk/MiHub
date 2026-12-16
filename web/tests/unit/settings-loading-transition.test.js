import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { reactive, ref } from 'vue';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createI18n } from '@/i18n/index.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import SettingsView from '@/views/SettingsView.vue';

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
const route = reactive({ query: {}, path: '/panel/settings' });

const logicState = {
  settings: ref({ ...DEFAULT_SETTINGS }),
  disguiseConfig: ref({ pageType: 'default', redirectUrl: '' }),
  isLoading: ref(true),
  isSaving: ref(false),
  hasWhitespace: ref(false),
  hasChanges: ref(false),
  loadSettings: vi.fn(),
  handleSave: vi.fn(),
  handleReset: vi.fn(),
  exportBackup: vi.fn(),
};

vi.mock('vue-router', async () => {
  const actual = await vi.importActual('vue-router');
  return {
    ...actual,
    useRoute: () => route,
    useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
  };
});

vi.mock('@/composables/useSettingsLogic.js', () => ({
  useSettingsLogic: () => logicState,
}));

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

function mountSettingsView({ tab = 'basic', isLoading = true, hasChanges = false } = {}) {
  route.query = tab === 'basic' ? {} : { tab };
  logicState.isLoading.value = isLoading;
  logicState.isSaving.value = false;
  logicState.hasWhitespace.value = false;
  logicState.hasChanges.value = hasChanges;

  return mount(SettingsView, {
    global: {
      plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      stubs: {
        WorkspaceTopBar: {
          template: '<div><slot /><slot name="actions" /></div>',
        },
        SettingsSidebar: true,
      },
    },
  });
}

describe('SettingsView loading transition', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    route.query = {};
    logicState.handleSave.mockClear();
    logicState.loadSettings.mockClear();
  });

  it('keeps the loading card visible after API loading finishes until the active section chunk resolves', async () => {
    const wrapper = mountSettingsView({ tab: 'basic', isLoading: true });

    expect(wrapper.find('[data-testid="settings-loading-card"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="basic-section-content"]').exists()).toBe(false);

    logicState.isLoading.value = false;
    await flushPromises();

    expect(wrapper.find('[data-testid="settings-loading-card"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="basic-section-content"]').exists()).toBe(false);

    basicDeferred.resolve();
    await flushPromises();

    expect(wrapper.find('[data-testid="settings-loading-card"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="basic-section-content"]').exists()).toBe(true);

    route.query = { tab: 'home' };
    await flushPromises();
    expect(wrapper.find('[data-testid="settings-loading-card"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="basic-section-content"]').exists()).toBe(true);

    homeDeferred.resolve();
    await flushPromises();

    expect(wrapper.find('[data-testid="settings-loading-card"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="home-section-content"]').exists()).toBe(true);

    wrapper.unmount();
  });

  it('disables the save button and blocks save shortcut when there are no changes', async () => {
    const wrapper = mountSettingsView({ tab: 'basic', isLoading: false, hasChanges: false });
    await flushPromises();

    const saveBtn = wrapper.find('[data-testid="settings-save-button"]');
    expect(saveBtn.attributes('disabled')).toBeDefined();

    await saveBtn.trigger('click');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 's', ctrlKey: true }));
    expect(logicState.handleSave).not.toHaveBeenCalled();

    logicState.hasChanges.value = true;
    await flushPromises();
    expect(saveBtn.attributes('disabled')).toBeUndefined();

    await saveBtn.trigger('click');
    expect(logicState.handleSave).toHaveBeenCalledTimes(1);

    logicState.hasChanges.value = false;
    await flushPromises();
    expect(saveBtn.attributes('disabled')).toBeDefined();

    wrapper.unmount();
  });
});
