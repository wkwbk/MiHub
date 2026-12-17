import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createMemoryHistory, createRouter } from 'vue-router';
import { ref } from 'vue';
import NavBar from '@/components/layout/NavBar.vue';
import DesktopSidebar from '@/components/layout/DesktopSidebar.vue';
import WorkspaceTabsTopBar from '@/components/layout/WorkspaceTabsTopBar.vue';
import SettingsSidebar from '@/components/settings/SettingsSidebar.vue';
import LogsCenterView from '@/views/LogsCenterView.vue';
import router from '@/router/index.js';
import { createI18n } from '@/i18n/index.js';

vi.mock('@/lib/system-logs-api.js', () => ({
  fetchSystemLogs: vi.fn().mockResolvedValue({ entries: [], total: 0, hasMore: false }),
  clearSystemLogs: vi.fn().mockResolvedValue({ success: true }),
  updateSystemLogSettings: vi.fn().mockResolvedValue({}),
  downloadSystemLogFile: vi.fn(),
  fetchErrorReports: vi.fn().mockResolvedValue([]),
  clearErrorReports: vi.fn().mockResolvedValue({ success: true }),
  fetchAuditLogs: vi.fn().mockResolvedValue({ entries: [], total: 0, hasMore: false }),
  clearAuditLogs: vi.fn().mockResolvedValue({ success: true }),
  downloadDiagnosticsBundle: vi.fn(),
}));

async function createNavRouter(initialPath = '/panel/subscriptions?tab=profiles') {
  const testRouter = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: { render: () => null } },
      { path: '/panel/dashboard', component: { render: () => null } },
      { path: '/panel/subscriptions', component: { render: () => null } },
      { path: '/panel/sources', component: { render: () => null } },
      { path: '/panel/hosts', component: { render: () => null } },
      { path: '/panel/settings', component: { render: () => null } },
    ],
  });
  await testRouter.push(initialPath);
  await testRouter.isReady();
  return testRouter;
}

describe('Tab click smooth scroll-to-top behavior', () => {
  let scrollSpy;
  let originalScrollY;

  beforeEach(() => {
    setActivePinia(createPinia());
    sessionStorage.clear();
    originalScrollY = window.scrollY;
    scrollSpy = vi.spyOn(window, 'scrollTo').mockImplementation(() => {});
  });

  afterEach(() => {
    Object.defineProperty(window, 'scrollY', { value: originalScrollY, configurable: true });
    scrollSpy.mockRestore();
    sessionStorage.clear();
  });

  it('smooth-scrolls to top when clicking an already-active NavBar tab (desktop and mobile) and preserves sub-tab query', async () => {
    const testRouter = await createNavRouter('/panel/subscriptions?tab=profiles');
    const wrapper = mount(NavBar, {
      props: { isLoggedIn: true },
      global: {
        plugins: [createPinia(), testRouter, createI18n({ initialLocale: 'zh-CN' })],
        stubs: { NavActionGroup: true },
      },
    });

    const activeLinks = wrapper.findAll('a[href^="/panel/subscriptions"]');
    expect(activeLinks.length).toBeGreaterThanOrEqual(2);

    // Desktop top nav active tab click
    const desktopEvent = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 });
    activeLinks[0].element.dispatchEvent(desktopEvent);
    expect(desktopEvent.defaultPrevented).toBe(true);
    expect(scrollSpy).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' });

    scrollSpy.mockClear();

    // Mobile bottom nav active tab click
    const mobileEvent = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 });
    activeLinks[1].element.dispatchEvent(mobileEvent);
    expect(mobileEvent.defaultPrevented).toBe(true);
    expect(scrollSpy).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' });

    scrollSpy.mockClear();

    // Modifier click (Ctrl/Meta) is not intercepted
    const ctrlEvent = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0, ctrlKey: true });
    activeLinks[0].element.dispatchEvent(ctrlEvent);
    expect(ctrlEvent.defaultPrevented).toBe(false);
    expect(scrollSpy).not.toHaveBeenCalled();

    expect(testRouter.currentRoute.value.fullPath).toBe('/panel/subscriptions?tab=profiles');
    wrapper.unmount();
  });

  it('smooth-scrolls desktop container to top when clicking an already-active DesktopSidebar tab', async () => {
    const testRouter = await createNavRouter('/panel/dashboard?tab=analytics');
    const container = document.createElement('div');
    container.setAttribute('data-desktop-scroll-container', 'true');
    const containerScrollTo = vi.fn();
    container.scrollTo = containerScrollTo;
    document.body.appendChild(container);

    try {
      const wrapper = mount(DesktopSidebar, {
        global: {
          plugins: [createPinia(), testRouter, createI18n({ initialLocale: 'zh-CN' })],
        },
      });

      const activeLink = wrapper.find('a[href="/panel/dashboard"]');
      expect(activeLink.exists()).toBe(true);

      const clickEvent = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 });
      activeLink.element.dispatchEvent(clickEvent);
      expect(clickEvent.defaultPrevented).toBe(true);
      expect(containerScrollTo).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' });

      wrapper.unmount();
    } finally {
      container.remove();
    }
  });

  it('WorkspaceTabsTopBar smooth-scrolls when clicking the already-active tab without double-scrolling on tab switch', async () => {
    const activeTab = ref('users');
    const onTabChange = vi.fn((val) => {
      activeTab.value = String(val);
    });

    const wrapper = mount(
      {
        components: { WorkspaceTabsTopBar },
        setup() {
          return {
            activeTab,
            onTabChange,
            setTabsWrapperRef: () => {},
            tabs: [
              { id: 'users', label: 'Users' },
              { id: 'profiles', label: 'Profiles' },
            ],
          };
        },
        template: `
          <WorkspaceTabsTopBar
            :active-tab="activeTab"
            :tabs="tabs"
            test-id-prefix="sub"
            nav-label="Tabs"
            :set-tabs-wrapper-ref="setTabsWrapperRef"
            :can-scroll-left="false"
            :can-scroll-right="false"
            :on-tab-change="onTabChange"
          />
        `,
      },
      {
        global: {
          plugins: [createI18n({ initialLocale: 'zh-CN' })],
        },
      },
    );

    // Clicking the active tab triggers smooth scroll-to-top
    const usersTab = wrapper.get('[data-testid="sub-tab-users"]');
    await usersTab.trigger('mousedown', { button: 0, ctrlKey: false });
    await usersTab.trigger('click');
    expect(scrollSpy).toHaveBeenCalledTimes(1);
    expect(scrollSpy).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' });

    scrollSpy.mockClear();

    // Switching from an inactive tab triggers onTabChange, not active-tab click scroll
    const profilesTab = wrapper.get('[data-testid="sub-tab-profiles"]');
    await profilesTab.trigger('mousedown', { button: 0, ctrlKey: false });
    await profilesTab.trigger('click');
    expect(onTabChange).toHaveBeenCalledWith('profiles');
    expect(scrollSpy).not.toHaveBeenCalled();

    wrapper.unmount();
  });

  it('SettingsSidebar smooth-scrolls when clicking the already-active tab without double-scrolling on switch', async () => {
    const activeTab = ref('basic');
    const updateSpy = vi.fn((next) => {
      activeTab.value = next;
    });

    const wrapper = mount(
      {
        components: { SettingsSidebar },
        setup() {
          return { activeTab, updateSpy };
        },
        template: '<SettingsSidebar :active-tab="activeTab" @update:active-tab="updateSpy" />',
      },
      {
        global: {
          plugins: [createI18n({ initialLocale: 'zh-CN' })],
        },
      },
    );

    const basicTab = wrapper.get('[data-desktop-tab="basic"]');
    await basicTab.trigger('mousedown', { button: 0, ctrlKey: false });
    await basicTab.trigger('click');
    expect(scrollSpy).toHaveBeenCalledTimes(1);
    expect(scrollSpy).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' });

    scrollSpy.mockClear();

    const globalTab = wrapper.get('[data-desktop-tab="global"]');
    await globalTab.trigger('mousedown', { button: 0, ctrlKey: false });
    await globalTab.trigger('click');
    expect(updateSpy).toHaveBeenCalledWith('global');
    expect(scrollSpy).not.toHaveBeenCalled();

    wrapper.unmount();
  });

  it('LogsCenterView smooth-scrolls on active tab click and on tab switch when scrolled past threshold', async () => {
    const wrapper = mount(LogsCenterView, {
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          SystemLogsPanel: true,
          WorkerLogsPanel: true,
          AccessLogsPanel: true,
          AuditLogsPanel: true,
          ErrorReportsPanel: true,
        },
      },
    });
    await flushPromises();

    // Clicking active 'system' tab scrolls smoothly even if scrollY < threshold
    Object.defineProperty(window, 'scrollY', { value: 40, configurable: true });
    await wrapper.get('[data-testid="logs-tab-system"]').trigger('click');
    expect(scrollSpy).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' });

    scrollSpy.mockClear();

    // Switching to another tab when scrolled past threshold (> 120) also smooth-scrolls
    Object.defineProperty(window, 'scrollY', { value: 300, configurable: true });
    await wrapper.get('[data-testid="logs-tab-audit"]').trigger('click');
    expect(scrollSpy).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' });

    wrapper.unmount();
  });

  it('router scrollBehavior skips instant scroll reset on same-path query changes', () => {
    const scrollBehavior = router.options.scrollBehavior;
    expect(typeof scrollBehavior).toBe('function');

    const saved = { left: 0, top: 240 };
    expect(scrollBehavior({ path: '/panel/dashboard' }, { path: '/panel/sources', matched: [{}] }, saved)).toEqual(
      saved,
    );

    expect(
      scrollBehavior(
        { path: '/panel/dashboard', query: { tab: 'analytics' } },
        { path: '/panel/dashboard', query: {}, matched: [{}] },
        null,
      ),
    ).toBe(false);

    expect(
      scrollBehavior(
        { path: '/panel/sources', query: {} },
        { path: '/panel/dashboard', query: {}, matched: [{}] },
        null,
      ),
    ).toEqual({ top: 0 });
  });
});
