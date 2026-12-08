import { describe, expect, it } from 'vitest';
import { inferAirportRootDomain } from '@/core/domain/airport-domain.js';

describe('inferAirportRootDomain', () => {
  it('preserves user domains under eu.org and other community multi-label suffixes', () => {
    expect(inferAirportRootDomain('https://wkwbk.eu.org/LISIR')).toBe('wkwbk.eu.org');
    expect(inferAirportRootDomain('https://sub.wkwbk.eu.org/LISIR')).toBe('wkwbk.eu.org');
    expect(inferAirportRootDomain('https://wkwbk.eu.org./LISIR')).toBe('wkwbk.eu.org');
    expect(inferAirportRootDomain('https://eu.org/')).toBe('');

    expect(inferAirportRootDomain('https://sub.demo.us.kg/sub')).toBe('demo.us.kg');
    expect(inferAirportRootDomain('https://demo.dpdns.org/sub')).toBe('demo.dpdns.org');
  });

  it('infers root domains for standard gTLDs and multi-label ccTLDs', () => {
    expect(inferAirportRootDomain('https://sub.airport.com/sub')).toBe('airport.com');
    expect(inferAirportRootDomain('https://a.b.airport.co.uk/sub')).toBe('airport.co.uk');
  });

  it('returns empty string for hosting platforms, IP addresses, and non-HTTP URLs', () => {
    expect(inferAirportRootDomain('https://demo.pages.dev/sub')).toBe('');
    expect(inferAirportRootDomain('https://demo.workers.dev/sub')).toBe('');
    expect(inferAirportRootDomain('https://raw.githubusercontent.com/user/repo/main/sub')).toBe('');
    expect(inferAirportRootDomain('https://demo.trycloudflare.com/sub')).toBe('');
    expect(inferAirportRootDomain('http://127.0.0.1:8080/sub')).toBe('');
    expect(inferAirportRootDomain('http://[::1]:8080/sub')).toBe('');
    expect(inferAirportRootDomain('vmess://abc')).toBe('');
    expect(inferAirportRootDomain('')).toBe('');
  });
});
