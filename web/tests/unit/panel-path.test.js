import { afterEach, describe, expect, it } from 'vitest';
import {
  APP_CONFIG_SCRIPT_ID,
  buildPanelPath,
  DEFAULT_PANEL_BASE_PATH,
  extractPanelSubPath,
  getPanelBasePath,
  getPanelDashboardPath,
  getPanelLoginPath,
  isCustomPanelBasePath,
  isWithinPanelBasePath,
  normalizePanelBasePath,
  PANEL_ADMIN_SUB_ROUTES,
  readBootstrappedAppConfig,
  resolvePostRestoreReloadUrl,
  setPanelBasePath,
} from '@/utils/panel-path.js';
import { isReservedPanelPath, isReservedSubPath } from '@/core/domain/reserved-paths.js';
import { MAIN_NAV_DEFINITIONS } from '@/constants/navigation.js';
import router, { buildPanelRoutes, syncRouterPanelBasePath } from '@/router/index.js';

describe('panel-path helpers & router contract', () => {
  afterEach(() => {
    setPanelBasePath(DEFAULT_PANEL_BASE_PATH);
    syncRouterPanelBasePath(DEFAULT_PANEL_BASE_PATH);
    document.body.innerHTML = '';
  });

  it('normalizes panel base paths and detects custom stealth prefixes', () => {
    expect(normalizePanelBasePath('')).toBe('/panel');
    expect(normalizePanelBasePath(null)).toBe('/panel');
    expect(normalizePanelBasePath('/panel/')).toBe('/panel');
    expect(normalizePanelBasePath('PANEL')).toBe('/panel');
    expect(normalizePanelBasePath('/m-8f3a2c/')).toBe('/m-8f3a2c');
    expect(normalizePanelBasePath('m-8f3a2c')).toBe('/m-8f3a2c');

    expect(isCustomPanelBasePath('')).toBe(false);
    expect(isCustomPanelBasePath('/panel')).toBe(false);
    expect(isCustomPanelBasePath('/m-8f3a2c')).toBe(true);
  });

  it('builds panel subpaths, dashboard path, and login entry accurately', () => {
    expect(buildPanelPath('', '/panel')).toBe('/panel');
    expect(buildPanelPath('nodes', '/panel')).toBe('/panel/nodes');
    expect(buildPanelPath('/settings/', '/m-ops')).toBe('/m-ops/settings');
    expect(getPanelLoginPath()).toBe('/panel');
    expect(getPanelLoginPath('/m-ops')).toBe('/m-ops');
    expect(getPanelDashboardPath()).toBe('/panel/dashboard');
    expect(getPanelDashboardPath('/m-ops')).toBe('/m-ops/dashboard');
  });

  it('matches panel boundaries and extracts subpaths safely', () => {
    expect(isWithinPanelBasePath('/panel', '/panel')).toBe(true);
    expect(isWithinPanelBasePath('/panel/nodes?tab=1#top', '/panel')).toBe(true);
    expect(isWithinPanelBasePath('/panel-other', '/panel')).toBe(false);
    expect(isWithinPanelBasePath('/m-ops/settings/', '/m-ops')).toBe(true);

    expect(extractPanelSubPath('/panel', '/panel')).toBe('');
    expect(extractPanelSubPath('/panel/logs?tab=errors', '/panel')).toBe('/logs');
    expect(extractPanelSubPath('/m-ops/hosts', '/m-ops')).toBe('/hosts');
    expect(extractPanelSubPath('/explore', '/panel')).toBe('');
  });

  it('reads and validates #__MIHUB_APP_CONFIG__ bootstrap JSON', () => {
    expect(readBootstrappedAppConfig()).toBeNull();

    const script = document.createElement('script');
    script.id = APP_CONFIG_SCRIPT_ID;
    script.type = 'application/json';
    script.textContent = JSON.stringify({ hasCustomPanelPath: true, panelBasePath: '/m-gate/' });
    document.body.appendChild(script);
    expect(readBootstrappedAppConfig()).toEqual({ hasCustomPanelPath: true, panelBasePath: '/m-gate' });

    script.textContent = JSON.stringify({ hasCustomPanelPath: true });
    expect(readBootstrappedAppConfig()).toEqual({ hasCustomPanelPath: true });

    script.textContent = '{not-valid-json';
    expect(readBootstrappedAppConfig()).toBeNull();
  });

  it('validates reserved panel paths and subscription subpaths consistently', () => {
    expect(isReservedPanelPath('')).toBe(false);
    expect(isReservedPanelPath('/panel')).toBe(false);
    expect(isReservedPanelPath('panel')).toBe(false);
    expect(isReservedPanelPath('/')).toBe(true);
    expect(isReservedPanelPath('/panel/sub')).toBe(true);
    for (const blocked of ['/api', '/cron', '/sub', '/assets', '/icons', '/_desktop']) {
      expect(isReservedPanelPath(blocked)).toBe(true);
    }
    expect(isReservedPanelPath('/m-8f3a2c')).toBe(false);
    expect(isReservedPanelPath('/explore')).toBe(false);

    expect(isReservedSubPath('sub')).toBe(false);
    expect(isReservedSubPath('/panel')).toBe(true);
    expect(isReservedSubPath('/api')).toBe(true);
    expect(isReservedSubPath('/cron')).toBe(true);
    expect(isReservedSubPath('myfeed')).toBe(false);
  });

  it('dynamically updates router paths when setPanelBasePath changes', () => {
    expect(getPanelBasePath()).toBe('/panel');
    expect(router.resolve('/panel').name).toBe('PanelLogin');
    expect(router.resolve('/panel/dashboard').name).toBe('Dashboard');
    expect(router.resolve('/panel/subscriptions').name).toBe('SubscriptionHub');
    expect(router.resolve('/panel/login').name).toBe('Entrance');

    setPanelBasePath('/m-secret');
    expect(getPanelBasePath()).toBe('/m-secret');
    expect(router.resolve('/m-secret').name).toBe('PanelLogin');
    expect(router.resolve('/m-secret/dashboard').name).toBe('Dashboard');
    expect(router.resolve('/m-secret/settings').name).toBe('Settings');
    expect(router.resolve('/m-secret/login').name).toBe('Entrance');
    expect(router.resolve('/panel/settings').name).toBe('Entrance');

    syncRouterPanelBasePath('/panel');
    expect(router.resolve('/panel/settings').name).toBe('Settings');
    expect(router.resolve('/m-secret/settings').name).toBe('Entrance');
  });

  it('keeps PANEL_ADMIN_SUB_ROUTES synchronized with router and main navigation definitions', () => {
    const authPaths = buildPanelRoutes('/panel')
      .filter((r) => r.meta?.requiresAuth)
      .map((r) => extractPanelSubPath(r.path, '/panel'));
    expect(new Set(authPaths)).toEqual(new Set(PANEL_ADMIN_SUB_ROUTES));

    for (const nav of MAIN_NAV_DEFINITIONS) {
      expect(PANEL_ADMIN_SUB_ROUTES).toContain(nav.subPath);
    }
  });

  it('resolves post-restore target URL preserving admin subroute, query, and hash', () => {
    expect(
      resolvePostRestoreReloadUrl(
        '/m-restored',
        { pathname: '/panel/settings', search: '?tab=backup', hash: '#r2' },
        '/panel',
      ),
    ).toBe('/m-restored/settings?tab=backup#r2');

    expect(resolvePostRestoreReloadUrl('/panel', { pathname: '/m-old/settings', search: '', hash: '' }, '/m-old')).toBe(
      '/panel/settings',
    );

    expect(
      resolvePostRestoreReloadUrl('/m-restored', { pathname: '/unknown-path', search: '?a=1', hash: '' }, '/panel'),
    ).toBe('/m-restored/dashboard?a=1');

    expect(resolvePostRestoreReloadUrl('', { pathname: '/panel/settings' }, '/panel')).toBeNull();
    expect(resolvePostRestoreReloadUrl(undefined, { pathname: '/panel/settings' }, '/panel')).toBeNull();
  });
});
