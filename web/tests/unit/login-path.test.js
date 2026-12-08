import { describe, expect, it } from 'vitest';
import { resolveSafeLoginRedirect } from '@/utils/login-path.js';
import {
  getPathRootSegment,
  isReservedPanelPath,
  isReservedPathRoot,
  isReservedSubPath,
} from '@/core/domain/reserved-paths.js';

describe('shared reserved path validation', () => {
  it('extracts normalized first path segment', () => {
    expect(getPathRootSegment('/Explore/extra')).toBe('explore');
    expect(getPathRootSegment('  ///Panel/settings ')).toBe('panel');
    expect(getPathRootSegment('')).toBe('');
  });

  it('rejects system reserved roots and validates panel/sub paths', () => {
    expect(isReservedPathRoot('/api/v1')).toBe(true);
    expect(isReservedPathRoot('cron')).toBe(true);
    expect(isReservedPathRoot('/panel')).toBe(true);
    expect(isReservedPathRoot('/sub')).toBe(true);
    expect(isReservedPathRoot('/_desktop')).toBe(true);
    expect(isReservedPathRoot('/explore')).toBe(false);
    expect(isReservedPathRoot('/dashboard')).toBe(false);
    expect(isReservedPathRoot('/secret-panel')).toBe(false);
    expect(isReservedPathRoot('admin-gate')).toBe(false);

    expect(isReservedPanelPath('')).toBe(false);
    expect(isReservedPanelPath('/panel')).toBe(false);
    expect(isReservedPanelPath('/panel/sub')).toBe(true);
    expect(isReservedSubPath('sub')).toBe(false);
    expect(isReservedSubPath('/panel')).toBe(true);
  });
});

describe('resolveSafeLoginRedirect', () => {
  it('allows safe internal relative paths', () => {
    expect(resolveSafeLoginRedirect('/panel/settings')).toBe('/panel/settings');
    expect(resolveSafeLoginRedirect(' /panel/nodes?tab=1 ')).toBe('/panel/nodes?tab=1');
    expect(resolveSafeLoginRedirect(['/panel/subscriptions', '/other'])).toBe('/panel/subscriptions');
  });

  it('rejects external, protocol-relative, and login paths', () => {
    expect(resolveSafeLoginRedirect('https://evil.com')).toBe('/panel/dashboard');
    expect(resolveSafeLoginRedirect('//evil.com')).toBe('/panel/dashboard');
    expect(resolveSafeLoginRedirect('/panel')).toBe('/panel/dashboard');
    expect(resolveSafeLoginRedirect('/secret-gate', '/secret-gate/dashboard')).toBe('/secret-gate/dashboard');
    expect(resolveSafeLoginRedirect('/secret-login', '/panel/dashboard', ['/secret-login'])).toBe('/panel/dashboard');
    expect(resolveSafeLoginRedirect(undefined)).toBe('/panel/dashboard');
  });
});
