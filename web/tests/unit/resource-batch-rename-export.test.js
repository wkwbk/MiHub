import { describe, expect, it } from 'vitest';
import { resolveScopedResources } from '@/composables/common/batch-rename-core.js';
import {
  buildResourceBatchRenamePlan,
  extractResourceRenameUpdates,
} from '@/composables/common/resource-batch-rename.js';
import {
  buildMembersExportPayload,
  buildProfilesExportPayload,
  buildResourceExportFilename,
  buildSubscriptionsExportPayload,
} from '@/composables/common/resource-export.js';

describe('resource batch rename', () => {
  const sampleItems = [
    { id: '1', name: '🇭🇰 机场 A', tags: ['主力'], enabled: true },
    { id: '2', name: '🇺🇸 机场 B', tags: ['备用'], enabled: false },
    { id: '3', name: '机场 C', tags: [], enabled: true },
  ];

  it('resolves selected, filtered, and all scopes with optional onlyEnabled', () => {
    expect(
      resolveScopedResources(sampleItems, {
        scope: 'selected',
        selectedIds: new Set(['1', '2']),
      }).map((i) => i.id),
    ).toEqual(['1', '2']);

    expect(
      resolveScopedResources(sampleItems, {
        scope: 'selected',
        selectedIds: new Set(['1', '2']),
        onlyEnabled: true,
      }).map((i) => i.id),
    ).toEqual(['1']);

    expect(
      resolveScopedResources(sampleItems, {
        scope: 'filtered',
        filteredItems: [sampleItems[2]],
      }).map((i) => i.id),
    ).toEqual(['3']);
  });

  it('supports rules mode with find/replace, prefix/suffix, and stripEmoji', () => {
    const plan = buildResourceBatchRenamePlan(sampleItems, {
      mode: 'rules',
      rules: {
        find: '机场',
        replace: '订阅',
        prefix: '[VIP] ',
        suffix: ' 2026',
        stripEmoji: true,
      },
    });
    expect(plan.error).toBeNull();
    expect(plan.changedCount).toBe(3);
    expect(plan.items.map((i) => i.newName)).toEqual(['[VIP] 订阅 A 2026', '[VIP] 订阅 B 2026', '[VIP] 订阅 C 2026']);
    expect(extractResourceRenameUpdates(plan)).toEqual([
      { id: '1', name: '[VIP] 订阅 A 2026' },
      { id: '2', name: '[VIP] 订阅 B 2026' },
      { id: '3', name: '[VIP] 订阅 C 2026' },
    ]);
  });

  it('blocks unsafe regex patterns', () => {
    const plan = buildResourceBatchRenamePlan(sampleItems, {
      mode: 'rules',
      rules: {
        find: '(a+)+$',
        replace: 'x',
        useRegex: true,
      },
    });
    expect(plan.error).toBe('UNSAFE_REGEX');
    expect(plan.changedCount).toBe(0);
  });

  it('supports template mode with {name}, {tag}, and padded {index}', () => {
    const plan = buildResourceBatchRenamePlan(sampleItems, {
      mode: 'template',
      template: {
        template: '[{tag}] {name}-{index:2}',
        indexStart: 1,
      },
    });
    expect(plan.changedCount).toBe(3);
    expect(plan.items.map((i) => i.newName)).toEqual(['[主力] 🇭🇰 机场 A-01', '[备用] 🇺🇸 机场 B-02', '机场 C-03']);
  });

  it('supports lines mode and reports line count mismatch', () => {
    const plan = buildResourceBatchRenamePlan(sampleItems, {
      mode: 'lines',
      linesText: '新名称1\n\n新名称3\n多余行',
    });
    expect(plan.lineCountMismatch).toEqual({ expected: 3, actual: 4 });
    expect(plan.items.map((i) => i.newName)).toEqual(['新名称1', '🇺🇸 机场 B', '新名称3']);
    expect(plan.changedCount).toBe(2);
  });
});

describe('resource export', () => {
  const subs = [
    {
      id: 'sub-1',
      name: '主力订阅',
      url: 'https://example.com/sub1',
      enabled: true,
      tags: ['主力', '高速'],
      nodeCount: 42,
      notes: '月付',
    },
    {
      id: 'sub-2',
      name: '备用,订阅',
      url: 'https://example.com/sub2',
      enabled: false,
      tags: [],
      nodeCount: 10,
    },
  ];

  const profiles = [
    {
      id: 'p-1',
      name: '自用组',
      enabled: true,
      target: 'clash',
      transformMode: 'smart',
      tags: ['常用'],
      subscriptions: ['sub-1'],
      manualNodes: ['n-1', 'n-2'],
      selfHostedSource: { enabled: true },
      description: '自用方案',
    },
    {
      id: 'p-2',
      name: '测试组',
      enabled: false,
      tags: [],
      subscriptions: [],
      manualNodes: [],
    },
  ];

  const members = [
    {
      member: { id: 'usr-1', email: 'alice@example.com', kind: 'standard', enable: true },
      subscription: {
        token: 'tok-alice',
        displayName: 'Alice 主力',
        passcode: 'sec99',
        shortLink: 'https://s.example.com/alice',
        tags: ['主力'],
      },
      plan: { planId: 'p-1', planName: '自用组', enabled: true },
      shortLinks: [],
    },
    {
      member: { id: 'usr-2', email: 'bob@example.com', kind: 'temporary', enable: true },
      subscription: {
        token: 'tok-bob',
        displayName: '',
        passcode: '',
        shortLink: '',
        tags: [],
      },
      plan: { planId: 'p-1', planName: '自用组', enabled: true },
      shortLinks: [],
    },
  ];

  it('exports subscriptions in urls, named, csv, and json formats', () => {
    const urls = buildSubscriptionsExportPayload(subs, { format: 'urls' });
    expect(urls.exportedCount).toBe(2);
    expect(urls.content).toBe('https://example.com/sub1\nhttps://example.com/sub2');

    const named = buildSubscriptionsExportPayload(subs, { format: 'named' });
    expect(named.content).toContain('# 主力订阅\nhttps://example.com/sub1');

    const csv = buildSubscriptionsExportPayload(subs, { format: 'csv' });
    expect(csv.extension).toBe('csv');
    expect(csv.content).toContain('"备用,订阅"');

    const json = buildSubscriptionsExportPayload(subs, { format: 'json' });
    const parsed = JSON.parse(json.content);
    expect(parsed).toHaveLength(2);
    expect(parsed[0]).toMatchObject({ name: '主力订阅', url: 'https://example.com/sub1', tags: ['主力', '高速'] });
  });

  it('exports profiles as route plan configs (csv and json) without legacy share URLs', () => {
    const csv = buildProfilesExportPayload(profiles, { format: 'csv' });
    expect(csv.extension).toBe('csv');
    expect(csv.exportedCount).toBe(2);
    expect(csv.content).toContain('id,name,enabled,target,transformMode,tags,subscriptionsCount,manualNodesCount,selfHostedEnabled,description');
    expect(csv.content).toContain('p-1,自用组,true,clash,smart,常用,1,2,true,自用方案');

    const json = buildProfilesExportPayload(profiles, { format: 'json' });
    const parsed = JSON.parse(json.content);
    expect(parsed).toHaveLength(2);
    expect(parsed[0]).toMatchObject({ id: 'p-1', name: '自用组', target: 'clash', transformMode: 'smart' });
    expect(parsed[0].url).toBeUndefined();
    expect(parsed[0].shortLink).toBeUndefined();
  });

  it('exports member subscriptions with v2 URLs, passcodes, and optional shortLink preference', () => {
    const urls = buildMembersExportPayload(members, {
      format: 'urls',
      origin: 'https://mihub.test',
      profileToken: 'custom-sub',
    });
    expect(urls.exportedCount).toBe(2);
    expect(urls.content).toBe(
      'https://mihub.test/custom-sub/tok-alice?key=sec99\nhttps://mihub.test/custom-sub/tok-bob',
    );

    const shortUrls = buildMembersExportPayload(members, {
      format: 'urls',
      origin: 'https://mihub.test',
      profileToken: 'sub',
      preferShortLink: true,
    });
    expect(shortUrls.content).toBe('https://s.example.com/alice\nhttps://mihub.test/sub/tok-bob');

    const named = buildMembersExportPayload(members, {
      format: 'named',
      origin: 'https://mihub.test',
      profileToken: 'sub',
      preferShortLink: true,
    });
    expect(named.content).toContain('# Alice 主力\nhttps://s.example.com/alice');
    expect(named.content).toContain('# bob@example.com\nhttps://mihub.test/sub/tok-bob');

    const json = buildMembersExportPayload(members, {
      format: 'json',
      origin: 'https://mihub.test',
      profileToken: 'sub',
    });
    const parsed = JSON.parse(json.content);
    expect(parsed[0].url).toBe('https://mihub.test/sub/tok-alice?key=sec99');
    expect(parsed[0].shortLink).toBe('https://s.example.com/alice');
  });

  it('builds descriptive export filenames', () => {
    const date = new Date(2026, 10, 29, 10, 30);
    expect(buildResourceExportFilename('subscription', 'csv', date)).toBe('mihub-subscriptions-csv-20261129-1030.csv');
    expect(buildResourceExportFilename('profile', 'json', date)).toBe('mihub-profiles-json-20261129-1030.json');
    expect(buildResourceExportFilename('member', 'urls', date)).toBe('mihub-members-urls-20261129-1030.txt');
  });
});
