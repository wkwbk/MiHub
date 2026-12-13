// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { nextTick } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createMemoryHistory, createRouter } from 'vue-router';
import { readFile } from 'node:fs/promises';
import { createI18n } from '@/i18n/index.js';
import NavActionGroup from '@/components/layout/NavActionGroup.vue';
import VersionUpdateNotice from '@/components/layout/VersionUpdateNotice.vue';
import WorkspaceTopBar from '@/components/layout/WorkspaceTopBar.vue';
import { resetOverlayStack } from '@/components/ui/overlay-stack.js';
import { useVersionStore } from '@/stores/useVersionStore.js';

const mountedWrappers = [];

function trackMount(component, options = {}) {
  const wrapper = mount(component, options);
  mountedWrappers.push(wrapper);
  return wrapper;
}

async function flushUi() {
  await flushPromises();
  await nextTick();
  await new Promise((resolve) => setTimeout(resolve, 10));
  await flushPromises();
  await nextTick();
}

describe('VersionUpdateNotice top-right bell popover', () => {
  let pinia;

  beforeEach(() => {
    pinia = createPinia();
    setActivePinia(pinia);
    localStorage.clear();
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop()?.unmount();
    }
    resetOverlayStack();
    document.body.innerHTML = '';
  });

  it('removes page-flow VersionUpdateNotice banners from App.vue and WorkspaceTopBar.vue while preserving fallthrough attrs', async () => {
    const [appSource, workspaceTopBarSource] = await Promise.all([
      readFile('src/App.vue', 'utf8'),
      readFile('src/components/layout/WorkspaceTopBar.vue', 'utf8'),
    ]);

    expect(appSource).not.toContain('VersionUpdateNotice');
    expect(workspaceTopBarSource).not.toContain('VersionUpdateNotice');

    const versionStore = useVersionStore();
    versionStore.latestRelease = {
      tag_name: 'v9.9.9',
      html_url: 'https://github.com/wkwbk/MiHub/releases/tag/v9.9.9',
    };
    versionStore.showUpdateNotice = true;

    const wrapper = trackMount(WorkspaceTopBar, {
      attrs: { 'data-testid': 'settings-topbar' },
      props: { actionsTestId: 'settings-footer' },
      slots: {
        default: '<div data-testid="subtab-nav">Tabs</div>',
        actions: '<button type="button">Save</button>',
      },
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    expect(wrapper.find('header[data-testid="settings-topbar"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="version-update-notice"]').exists()).toBe(false);
    expect(document.body.querySelector('[data-testid="version-update-notice"]')).toBeNull();
  });

  it('shows badge on bell trigger when an update is available and opens popover details on click', async () => {
    const versionStore = useVersionStore();
    versionStore.latestRelease = {
      tag_name: 'v9.9.9',
      html_url: 'https://github.com/wkwbk/MiHub/releases/tag/v9.9.9',
    };
    versionStore.showUpdateNotice = true;

    const wrapper = trackMount(VersionUpdateNotice, {
      attachTo: document.body,
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    const trigger = wrapper.get('[data-testid="version-update-notice-trigger"]');
    expect(wrapper.find('[data-testid="version-update-badge"]').exists()).toBe(true);
    expect(document.body.querySelector('[data-testid="version-update-notice"]')).toBeNull();

    await trigger.trigger('click');
    await flushUi();

    const popover = document.body.querySelector('[data-testid="version-update-notice"]');
    expect(popover).not.toBeNull();
    expect(popover.getAttribute('data-state')).toBe('open');
    expect(popover.textContent).toContain('v9.9.9');
    expect(popover.textContent).toContain(versionStore.currentVersion);
    expect(popover.textContent).toContain('查看更新内容');
    expect(popover.querySelector('a[href="https://github.com/wkwbk/MiHub/releases/tag/v9.9.9"]')).not.toBeNull();
    expect(popover.querySelector('[data-testid="version-update-dismiss"]')).not.toBeNull();
  });

  it('opens changelog modal and closes popover when clicking viewChangelog', async () => {
    const versionStore = useVersionStore();
    versionStore.latestRelease = {
      tag_name: 'v9.9.9',
      html_url: 'https://github.com/wkwbk/MiHub/releases/tag/v9.9.9',
    };
    versionStore.showUpdateNotice = true;

    const wrapper = trackMount(VersionUpdateNotice, {
      attachTo: document.body,
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    await wrapper.get('[data-testid="version-update-notice-trigger"]').trigger('click');
    await flushUi();

    const popover = document.body.querySelector('[data-testid="version-update-notice"]');
    expect(popover).not.toBeNull();
    const changelogBtn = Array.from(popover.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes('查看更新内容'),
    );
    expect(changelogBtn).toBeTruthy();

    changelogBtn.click();
    await flushUi();

    expect(versionStore.showModal).toBe(true);
    expect(document.body.querySelector('[data-testid="version-update-notice"]')).toBeNull();
  });

  it('dismisses badge and closes popover when clicking gotIt', async () => {
    const versionStore = useVersionStore();
    versionStore.latestRelease = {
      tag_name: 'v9.9.9',
      html_url: 'https://github.com/wkwbk/MiHub/releases/tag/v9.9.9',
    };
    versionStore.showUpdateNotice = true;

    const wrapper = trackMount(VersionUpdateNotice, {
      attachTo: document.body,
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    await wrapper.get('[data-testid="version-update-notice-trigger"]').trigger('click');
    await flushUi();

    const dismissBtn = document.body.querySelector('[data-testid="version-update-dismiss"]');
    expect(dismissBtn).not.toBeNull();

    dismissBtn.click();
    await flushUi();

    expect(versionStore.showUpdateNotice).toBe(false);
    expect(wrapper.find('[data-testid="version-update-badge"]').exists()).toBe(false);
    expect(document.body.querySelector('[data-testid="version-update-notice"]')).toBeNull();
  });

  it('hides badge and renders empty state when there is no update', async () => {
    const wrapper = trackMount(VersionUpdateNotice, {
      attachTo: document.body,
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    expect(wrapper.find('[data-testid="version-update-badge"]').exists()).toBe(false);

    await wrapper.get('[data-testid="version-update-notice-trigger"]').trigger('click');
    await flushUi();

    const popover = document.body.querySelector('[data-testid="version-update-notice"]');
    expect(popover).not.toBeNull();
    expect(popover.textContent).toContain('暂无新消息');
    expect(popover.textContent).toContain('当前已是最新版本');
  });

  it('mounts bell trigger in NavActionGroup only when logged in', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/', component: { template: '<div />' } },
        { path: '/panel', component: { template: '<div />' } },
        { path: '/panel/analytics', component: { template: '<div />' } },
        { path: '/panel/logs', component: { template: '<div />' } },
      ],
    });
    await router.push('/');
    await router.isReady();

    const i18n = createI18n({ initialLocale: 'zh-CN' });

    const loggedOutWrapper = trackMount(NavActionGroup, {
      props: { isLoggedIn: false },
      global: {
        plugins: [pinia, router, i18n],
      },
    });
    expect(loggedOutWrapper.find('[data-testid="version-update-notice-trigger"]').exists()).toBe(false);

    const loggedInWrapper = trackMount(NavActionGroup, {
      props: { isLoggedIn: true },
      global: {
        plugins: [pinia, router, i18n],
      },
    });
    expect(loggedInWrapper.find('[data-testid="version-update-notice-trigger"]').exists()).toBe(true);
  });
});
