import { describe, expect, it } from 'vitest';
import { resolveSafeLoginRedirect } from '@/utils/login-path.js';
import { getPathRootSegment, isReservedPanelPath, isReservedPathRoot, isReservedSubPath } from '@/core/domain/reserved-paths.js';

describe('shared reserved path validation', () => {
  it('extracts normalized first path segment', () => {
    expect(getPathRootSegment('/Login/extra')).toBe('login');
    expect(getPathRootSegment('  ///Dashboard/settings ')).toBe('dashboard');
    expect(getPathRootSegment('')).toBe('');
  });

  it('rejects system reserved roots and validates panel/sub paths', () => {
    expect(isReservedPathRoot('login')).toBe(true);
    expect(isReservedPathRoot('/api/v1')).toBe(true);
    expect(isReservedPathRoot('/dashboard')).toBe(true);
    expect(isReservedPathRoot('/panel')).toBe(true);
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
    expect(resolveSafeLoginRedirect(['/panel/groups', '/other'])).toBe('/panel/groups');
  });

  it('rejects external, protocol-relative, and login paths', () => {
    expect(resolveSafeLoginRedirect('https://evil.com')).toBe('/panel');
    expect(resolveSafeLoginRedirect('//evil.com')).toBe('/panel');
    expect(resolveSafeLoginRedirect('/login')).toBe('/panel');
    expect(resolveSafeLoginRedirect('/panel/login')).toBe('/panel');
    expect(resolveSafeLoginRedirect('/secret-gate/login', '/secret-gate')).toBe('/secret-gate');
    expect(resolveSafeLoginRedirect('/secret-login', '/panel', ['/secret-login'])).toBe('/panel');
    expect(resolveSafeLoginRedirect(undefined)).toBe('/panel');
  });
});
