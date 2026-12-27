import { describe, expect, it } from 'vitest';
import { extractNodeRegion } from '@/core/node/geo-utils.js';

describe('extractNodeRegion word-boundary matching', () => {
  it('continues scanning when an earlier substring fails word-boundary check', () => {
    expect(extractNodeRegion('user US 01')).toBe('美国');
    expect(extractNodeRegion('kristi KR 02')).toBe('韩国');
    expect(extractNodeRegion('user-only-node')).toBe('其他');
  });
});
