import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createMemoryHistory, createRouter } from 'vue-router';
import { defineComponent, h } from 'vue';
import { mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { useRouteLoading } from '@/composables/useRouteLoading.js';
import RouteProgressBar from '@/components/ui/RouteProgressBar.vue';
import NavBar from '@/components/layout/NavBar.vue';
import { createI18n } from '@/i18n/index.js';

const SimplePage = (label) =>
  defineComponent({
    render: () => h('div', { class: 'page' }, label),
  });

describe('useRouteLoading', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    setActivePinia(createPinia());
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('tracks async route loading after 150ms default delay and completes smoothly', async () => {
    let resolveAsyncRoute;
    const asyncRoutePromise = new Promise((resolve) => {
      resolveAsyncRoute = resolve;
    });

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/a', component: SimplePage('A') },
        { path: '/b', component: () => asyncRoutePromise },
      ],
    });

    const state = useRouteLoading(router, {
      finishDelayMs: 180,
    });

    // Initial navigation should not trigger loading bar
    await router.push('/a');
    await router.isReady();
    expect(state.isNavigating.value).toBe(false);

    // Same-path query change should not trigger loading bar
    await router.push('/a?tab=1');
    expect(state.isNavigating.value).toBe(false);

    // Navigating to slow async route records pendingPath immediately and keeps bar hidden before 150ms
    const navPromise = router.push('/b');
    await vi.advanceTimersByTimeAsync(100);
    expect(state.pendingPath.value).toBe('/b');
    expect(state.isNavigating.value).toBe(false);

    // Exceeding default 150ms threshold shows top bar and advances progress
    await vi.advanceTimersByTimeAsync(50);
    expect(state.isNavigating.value).toBe(true);
    expect(state.progress.value).toBeGreaterThan(0);

    await vi.advanceTimersByTimeAsync(120);
    expect(state.progress.value).toBeGreaterThan(18);

    // Resolving the async route completes progress to 100
    resolveAsyncRoute(SimplePage('B'));
    await navPromise;
    expect(state.pendingPath.value).toBe(null);
    expect(state.progress.value).toBe(100);
    expect(state.isFadingOut.value).toBe(false);

    // After finish delay, bar begins fading out while staying mounted
    await vi.advanceTimersByTimeAsync(180);
    expect(state.isFadingOut.value).toBe(true);
    expect(state.isNavigating.value).toBe(true);

    // After fade out completes, navigating state resets
    await vi.advanceTimersByTimeAsync(150);
    expect(state.isNavigating.value).toBe(false);
    expect(state.isFadingOut.value).toBe(false);
    expect(state.progress.value).toBe(0);

    state.cleanup();
  });

  it('does not reset progress when repeatedly clicking the same in-flight route', async () => {
    let resolveAsyncRoute;
    const asyncRoutePromise = new Promise((resolve) => {
      resolveAsyncRoute = resolve;
    });

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/a', component: SimplePage('A') },
        { path: '/b', component: () => asyncRoutePromise },
      ],
    });

    const state = useRouteLoading(router, {
      showDelayMs: 0,
      finishDelayMs: 180,
    });

    await router.push('/a');
    await router.isReady();

    const firstNav = router.push('/b').catch(() => {});
    await vi.advanceTimersByTimeAsync(250);
    const progressBeforeDuplicateClick = state.progress.value;
    expect(progressBeforeDuplicateClick).toBeGreaterThan(18);

    // Clicking the same target again while in-flight must not reset progress back to 18%
    const secondNav = router.push('/b');
    await vi.advanceTimersByTimeAsync(0);
    expect(state.progress.value).toBeGreaterThanOrEqual(progressBeforeDuplicateClick);

    resolveAsyncRoute(SimplePage('B'));
    await Promise.allSettled([firstNav, secondNav]);
    expect(state.progress.value).toBe(100);
    expect(state.pendingPath.value).toBe(null);

    state.cleanup();
  });

  it('skips showing progress bar for fast routes under 150ms', async () => {
    let resolveFastAsync;
    const fastAsyncPromise = new Promise((resolve) => {
      resolveFastAsync = resolve;
    });

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/a', component: SimplePage('A') },
        { path: '/b', component: () => fastAsyncPromise },
      ],
    });

    const state = useRouteLoading(router);

    await router.push('/a');
    await router.isReady();

    const navPromise = router.push('/b');
    await vi.advanceTimersByTimeAsync(100);
    resolveFastAsync(SimplePage('B'));
    await navPromise;

    expect(state.isNavigating.value).toBe(false);
    expect(state.progress.value).toBe(0);

    await vi.advanceTimersByTimeAsync(200);
    expect(state.isNavigating.value).toBe(false);

    state.cleanup();
  });

  it('renders only the top RouteProgressBar without a fullscreen blur overlay', () => {
    const wrapper = mount(RouteProgressBar, {
      props: {
        isNavigating: true,
        progress: 65,
      },
    });

    const bar = wrapper.find('[style*="width: 65%"]');
    expect(bar.exists()).toBe(true);
    expect(wrapper.find('[role="status"]').exists()).toBe(false);
  });

  it('highlights the pending route optimistically in NavBar before navigation resolves', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/panel/dashboard', component: SimplePage('Dashboard') },
        { path: '/panel/hosts', component: SimplePage('Hosts') },
      ],
    });
    await router.push('/panel/dashboard');
    await router.isReady();

    const wrapper = mount(NavBar, {
      props: {
        isLoggedIn: true,
        pendingPath: '/panel/hosts',
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' }), router],
        stubs: {
          BrandLogo: true,
          NavActionGroup: true,
        },
      },
    });

    const hostsLinks = wrapper.findAll('a[href="/panel/hosts"]');
    expect(hostsLinks.length).toBeGreaterThan(0);
    expect(hostsLinks[0].classes()).toContain('bezel-pill-active');

    const dashboardLinks = wrapper.findAll('a[href="/panel/dashboard"]');
    expect(dashboardLinks[0].classes()).not.toContain('bezel-pill-active');

    await wrapper.setProps({ pendingPath: null });
    expect(wrapper.findAll('a[href="/panel/dashboard"]')[0].classes()).toContain('bezel-pill-active');
    expect(wrapper.findAll('a[href="/panel/hosts"]')[0].classes()).not.toContain('bezel-pill-active');

    wrapper.unmount();
  });
});
