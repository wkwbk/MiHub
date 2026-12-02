import { describe, expect, it } from 'vitest';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';

describe('Transform config settings', () => {
  it('defaults templateConfig to empty for built-in smart routing', () => {
    expect(DEFAULT_SETTINGS.transformMode).toBe('smart');
    expect(DEFAULT_SETTINGS.smartPreset).toBe('balanced');
    expect(DEFAULT_SETTINGS.enableRelay).toBe(false);
    expect('clashRuleLevel' in DEFAULT_SETTINGS).toBe(false);
    expect(DEFAULT_SETTINGS.templateConfig).toBe('');
  });
});
