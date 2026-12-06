import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import router, { configureAuthGuard, syncRouterPanelBasePath } from '@/router/index.js';
import { DEFAULT_PANEL_BASE_PATH, setPanelBasePath } from '@/utils/panel-path.js';

describe('router authentication guard', () => {
  beforeEach(async () => {
    setPanelBasePath(DEFAULT_PANEL_BASE_PATH);
    syncRouterPanelBasePath(DEFAULT_PANEL_BASE_PATH);
    configureAuthGuard(() => ({
      state: 'loggedOut',
      loginPath: '/panel/login',
      panelBasePath: '/panel',
    }));
    await router.replace('/');
  });

  afterEach(() => {
    setPanelBasePath(DEFAULT_PANEL_BASE_PATH);
    syncRouterPanelBasePath(DEFAULT_PANEL_BASE_PATH);
    configureAuthGuard(() => ({
      state: 'loading',
      loginPath: '/panel/login',
      panelBasePath: '/panel',
    }));
  });

  it('redirects unauthenticated users from subpages to login with ?redirect', async () => {
    await router.push('/panel/settings');

    expect(router.currentRoute.value.path).toBe('/panel/login');
    expect(router.currentRoute.value.query.redirect).toBe('/panel/settings');
  });

  it('omits redundant ?redirect when navigating unauthenticated to panel root', async () => {
    await router.push('/panel');

    expect(router.currentRoute.value.path).toBe('/panel/login');
    expect(router.currentRoute.value.query.redirect).toBeUndefined();
  });

  it('supports custom panelBasePath and corresponding loginPath', async () => {
    setPanelBasePath('/admin-gate');
    configureAuthGuard(() => ({
      state: 'loggedOut',
      loginPath: '/admin-gate/login',
      panelBasePath: '/admin-gate',
    }));

    await router.push('/admin-gate/nodes');

    expect(router.currentRoute.value.path).toBe('/admin-gate/login');
    expect(router.currentRoute.value.query.redirect).toBe('/admin-gate/nodes');
  });

  it('allows authenticated users to enter protected routes', async () => {
    configureAuthGuard(() => ({
      state: 'loggedIn',
      loginPath: '/panel/login',
      panelBasePath: '/panel',
    }));

    await router.push('/panel');

    expect(router.currentRoute.value.path).toBe('/panel');
  });

  it('does not block public routes while the session is loading', async () => {
    configureAuthGuard(() => ({
      state: 'loading',
      loginPath: '/panel/login',
      panelBasePath: '/panel',
    }));

    await router.push('/explore');

    expect(router.currentRoute.value.path).toBe('/explore');
  });
});
