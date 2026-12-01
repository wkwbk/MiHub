import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import path from 'node:path';

const read = (file) => readFileSync(path.resolve(process.cwd(), file), 'utf8');

describe('03e7c6e feature wiring regressions', () => {
  it('Dashboard applies detected names through single-record patch and remembers the root domain', () => {
    const source = read('src/components/dashboard/Dashboard.vue');
    expect(source).toContain('dataStore.patchSubscription(subscriptionId, { name: target })');
    expect(source).toContain('rememberDomainName(domain, target)');
    expect(source).toContain('@applyDetectedName="handleApplyDetectedName"');
  });

  it('SubscriptionGroupsView also remembers the root domain when applying detected names', () => {
    const source = read('src/views/SubscriptionGroupsView.vue');
    expect(source).toContain('dataStore.patchSubscription(subscriptionId, { name: target })');
    expect(source).toContain('rememberDomainName(domain, target)');
    expect(source).toContain('@applyDetectedName="handleApplyDetectedName"');
  });

  it('Card gives toast feedback on detect name and avoids overwriting custom names', () => {
    const source = read('src/components/subscriptions/Card.vue');
    expect(source).toContain("t('subscriptions.detectNameNotFound'");
    expect(source).toContain("t('subscriptions.detectNameFailed')");
    expect(source).toContain("t('subscriptions.detectNameFound'");
    expect(source).toContain('if (!currentName)');
  });
});
