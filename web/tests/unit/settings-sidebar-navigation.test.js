import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { reactive, ref } from 'vue';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import SettingsView from '@/views/SettingsView.vue';
import SettingsSidebar from '@/components/settings/SettingsSidebar.vue';
import { createI18n } from '@/i18n/index.js';
import { resolveSettingsTab, SETTINGS_ACTIVE_TAB_STORAGE_KEY } from '@/utils/dashboard-deeplink.js';

const route = reactive({ query: {}, path: '/panel/settings' });
const replaceSpy = vi.fn((target) => {
  if (target?.query) {
    route.query = { ...target.query };
  }
  return Promise.resolve();
});

vi.mock('vue-router', async () => {
  const actual = await vi.importActual('vue-router');
  return {
    ...actual,
    useRoute: () => route,
    useRouter: () => ({ push: vi.fn(), replace: replaceSpy }),
  };
});

vi.mock('@/components/settings/sections/BasicSettings.vue', () => ({
  __esModule: true,
  default: { name: 'BasicSettings', render: () => null },
}));
vi.mock('@/components/settings/sections/HomeSettings.vue', () => ({
  __esModule: true,
  default: { name: 'HomeSettings', render: () => null },
}));
vi.mock('@/components/settings/sections/GlobalSettings.vue', () => ({
  __esModule: true,
  default: { name: 'GlobalSettings', render: () => null },
}));
vi.mock('@/components/settings/sections/TransformSettings.vue', () => ({
  __esModule: true,
  default: { name: 'TransformSettings', render: () => null },
}));
vi.mock('@/components/settings/sections/ServiceSettings.vue', () => ({
  __esModule: true,
  default: { name: 'ServiceSettings', render: () => null },
}));
vi.mock('@/components/settings/sections/CustomPagesSettings.vue', () => ({
  __esModule: true,
  default: { name: 'CustomPagesSettings', render: () => null },
}));
vi.mock('@/components/settings/sections/CloudBackupSettings.vue', () => ({
  __esModule: true,
  default: { name: 'CloudBackupSettings', render: () => null },
}));
vi.mock('@/components/settings/sections/SystemSettings.vue', () => ({
  __esModule: true,
  default: { name: 'SystemSettings', render: () => null },
}));

vi.mock('@/composables/useSettingsLogic.js', () => ({
  useSettingsLogic: () => ({
    settings: { myToken: 'stable-token', profileToken: 'share-token' },
    disguiseConfig: {},
    isLoading: ref(false),
    isSaving: ref(false),
    hasWhitespace: ref(false),
    loadSettings: vi.fn(),
    handleSave: vi.fn(),
    handleReset: vi.fn(),
    exportBackup: vi.fn(),
    importBackup: vi.fn(),
  }),
}));

const mountedWrappers = [];

function mountSettingsView() {
  const wrapper = mount(SettingsView, {
    global: {
      plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      stubs: {
        BasicSettings: true,
        HomeSettings: true,
        GlobalSettings: true,
        TransformSettings: true,
        ServiceSettings: true,
        CustomPagesSettings: true,
        SystemSettings: true,
        CloudBackupSettings: true,
      },
    },
  });
  mountedWrappers.push(wrapper);
  return wrapper;
}

describe('Settings navigation persistence & responsive sidebar UX', () => {
  beforeEach(() => {
    replaceSpy.mockClear();
    route.query = {};
    route.path = '/panel/settings';
    sessionStorage.clear();
    setActivePinia(createPinia());
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop().unmount();
    }
    sessionStorage.clear();
  });

  describe('resolveSettingsTab', () => {
    it('normalises valid tab ids and rejects unknown values', () => {
      expect(resolveSettingsTab('transform')).toBe('transform');
      expect(resolveSettingsTab('service')).toBe('service');
      expect(resolveSettingsTab('  SYSTEM ')).toBe('system');
      expect(resolveSettingsTab('custom-page')).toBe('custom-page');
      expect(resolveSettingsTab('customPage')).toBe('custom-page');
      expect(resolveSettingsTab('unknown')).toBeNull();
      expect(resolveSettingsTab('')).toBeNull();
      expect(resolveSettingsTab(null)).toBeNull();
    });
  });

  describe('SettingsView tab persistence across refresh and navigation', () => {
    it('restores activeTab from URL ?tab= query on refresh instead of resetting to basic', () => {
      route.query = { tab: 'service' };
      const wrapper = mountSettingsView();

      expect(wrapper.vm.activeTab).toBe('service');
      expect(sessionStorage.getItem(SETTINGS_ACTIVE_TAB_STORAGE_KEY)).toBe('service');
    });

    it('updates URL query via router.replace and sessionStorage when switching tabs', async () => {
      const wrapper = mountSettingsView();
      expect(wrapper.vm.activeTab).toBe('basic');

      const serviceBtn = wrapper.find('[data-desktop-tab="service"]');
      await serviceBtn.trigger('mousedown', { button: 0, ctrlKey: false });

      expect(wrapper.vm.activeTab).toBe('service');
      expect(replaceSpy).toHaveBeenCalledWith({ query: { tab: 'service' } });
      expect(sessionStorage.getItem(SETTINGS_ACTIVE_TAB_STORAGE_KEY)).toBe('service');

      // Switching back to basic cleans up ?tab from the URL
      const basicBtn = wrapper.find('[data-desktop-tab="basic"]');
      await basicBtn.trigger('mousedown', { button: 0, ctrlKey: false });

      expect(wrapper.vm.activeTab).toBe('basic');
      expect(replaceSpy).toHaveBeenLastCalledWith({ query: {} });
      expect(sessionStorage.getItem(SETTINGS_ACTIVE_TAB_STORAGE_KEY)).toBe('basic');
    });

    it('restores last visited tab from sessionStorage when re-entering /panel/settings without query', () => {
      sessionStorage.setItem(SETTINGS_ACTIVE_TAB_STORAGE_KEY, 'system');
      const wrapper = mountSettingsView();

      expect(wrapper.vm.activeTab).toBe('system');
      expect(replaceSpy).toHaveBeenCalledWith({ query: { tab: 'system' } });
    });

    it('clears stale ?focus query param when user manually switches to another tab', async () => {
      Element.prototype.scrollIntoView = vi.fn();
      route.query = { focus: 'mytoken' };
      const wrapper = mountSettingsView();
      expect(wrapper.vm.activeTab).toBe('basic');

      await wrapper.find('[data-desktop-tab="global"]').trigger('mousedown', { button: 0, ctrlKey: false });

      expect(wrapper.vm.activeTab).toBe('global');
      expect(replaceSpy).toHaveBeenCalledWith({ query: { tab: 'global' } });
    });

    it('reacts to browser history changes on route.query.tab', async () => {
      route.query = { tab: 'service' };
      const wrapper = mountSettingsView();
      expect(wrapper.vm.activeTab).toBe('service');

      route.query = { tab: 'custom-page' };
      await wrapper.vm.$nextTick();
      expect(wrapper.vm.activeTab).toBe('custom-page');

      route.query = {};
      await wrapper.vm.$nextTick();
      expect(wrapper.vm.activeTab).toBe('basic');
    });
  });

  describe('SettingsSidebar unified horizontal ergonomics', () => {
    it('uses a single-row horizontal scrollable underline tablist across viewports', () => {
      const wrapper = mount(SettingsSidebar, {
        props: { activeTab: 'basic' },
        global: {
          plugins: [createI18n({ initialLocale: 'zh-CN' })],
        },
      });

      const tablist = wrapper.find('[data-testid="settings-tablist"]');
      expect(tablist.exists()).toBe(true);
      expect(tablist.classes()).toContain('overflow-x-auto');
      expect(tablist.classes()).not.toContain('grid-cols-2');

      const tabButtons = tablist.findAll('[role="tab"]');
      expect(tabButtons).toHaveLength(7);
      tabButtons.forEach((btn) => {
        expect(btn.classes()).toContain('whitespace-nowrap');
        expect(btn.classes()).toContain('shrink-0');
      });
    });

    it('opens the mobile quick-switcher menu, selects a tab, and closes on Escape', async () => {
      const wrapper = mount(SettingsSidebar, {
        attachTo: document.body,
        props: { activeTab: 'basic' },
        global: {
          plugins: [createI18n({ initialLocale: 'zh-CN' })],
        },
      });

      expect(document.body.querySelector('[data-testid="settings-mobile-menu"]')).toBeNull();

      const trigger = wrapper.find('[data-testid="settings-mobile-menu-trigger"]');
      await trigger.trigger('click');
      await flushPromises();

      const menu = document.body.querySelector('[data-testid="settings-mobile-menu"]');
      expect(menu).not.toBeNull();
      expect(menu.textContent).toContain('站点展示');
      expect(menu.textContent).toContain('分流规则、转换参数与 DNS');
      expect(menu.textContent).toContain('短链、通知、Cloudflare 与定时');

      // Press Escape closes menu
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
      await flushPromises();
      expect(document.body.querySelector('[data-testid="settings-mobile-menu"]')).toBeNull();

      // Re-open and pick a section
      await trigger.trigger('click');
      await flushPromises();
      const reopenMenu = document.body.querySelector('[data-testid="settings-mobile-menu"]');
      const buttons = Array.from(reopenMenu.querySelectorAll('button'));
      const serviceItem = buttons.find((b) => (b.textContent || '').includes('服务集成'));
      serviceItem.click();
      await flushPromises();

      expect(wrapper.emitted('update:activeTab')?.[0]).toEqual(['service']);
      expect(document.body.querySelector('[data-testid="settings-mobile-menu"]')).toBeNull();
      wrapper.unmount();
      document.body.innerHTML = '';
    });

    it('supports keyboard ArrowRight / End navigation on horizontal tabs', async () => {
      const wrapper = mount(SettingsSidebar, {
        attachTo: document.body,
        props: { activeTab: 'basic' },
        global: {
          plugins: [createI18n({ initialLocale: 'en-US' })],
        },
      });
      mountedWrappers.push(wrapper);

      // English copy check (no Chinese or raw keys)
      expect(wrapper.text()).toContain('Basic');
      expect(wrapper.text()).not.toMatch(/[\u4e00-\u9fff]/);
      expect(wrapper.text()).not.toContain('settings.');

      const basicTab = wrapper.find('[data-desktop-tab="basic"]');
      expect(basicTab.attributes('title')).toContain('Tokens, language & access control');
      basicTab.element.focus();
      await basicTab.trigger('focusin');
      await basicTab.trigger('keydown', { key: 'ArrowRight' });
      await flushPromises();
      await wrapper.vm.$nextTick();
      expect(wrapper.emitted('update:activeTab')?.[0]).toEqual(['home']);

      await basicTab.trigger('keydown', { key: 'End' });
      await flushPromises();
      await wrapper.vm.$nextTick();
      expect(wrapper.emitted('update:activeTab')?.[1]).toEqual(['system']);
    });

    it('renders the save action inline in the unified topbar header instead of a floating footer', async () => {
      const wrapper = mountSettingsView();
      const topbar = wrapper.find('[data-testid="settings-topbar"]');
      const footer = wrapper.find('[data-testid="settings-footer"]');
      expect(topbar.exists()).toBe(true);
      expect(footer.exists()).toBe(true);
      expect(topbar.element.contains(footer.element)).toBe(true);
      wrapper.unmount();
    });
  });
});
