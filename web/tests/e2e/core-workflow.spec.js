import { expect, test } from '@playwright/test';

let E2E_SUB_URL = 'http://127.0.0.1:18080/sub';
const E2E_MANUAL_NODE =
  'vless://99999999-9999-9999-9999-999999999999@manual.e2e.example:443?encryption=none&security=tls&sni=manual.e2e.example#Manual-HK-Edge';

async function loginAsAdmin(page) {
  await page.goto('/panel');
  await page.locator('input[type="password"]').fill('e2e-admin-password');
  await page.locator('button[type="submit"]').click();
  await page.waitForURL('**/panel/dashboard');
  await expect(page.getByRole('button', { name: '批量导入' })).toBeVisible();
}

async function submitBulkImportAndWaitSave(page, content) {
  await page.getByRole('button', { name: '批量导入' }).click();
  const modal = page.getByRole('dialog');
  await expect(modal).toBeVisible();
  await modal.locator('textarea').fill(content);

  const lines = content
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);
  const expectsSubs = lines.some((line) => /^https?:\/\//i.test(line));
  const expectsNodes = lines.some((line) => !/^https?:\/\//i.test(line));

  const waits = [];
  if (expectsNodes) {
    waits.push(
      page.waitForResponse((res) => res.url().includes('/api/nodes/batch') && res.request().method() === 'POST'),
    );
  }
  if (expectsSubs) {
    waits.push(
      page.waitForResponse(
        (res) => res.url().includes('/api/subscriptions/batch') && res.request().method() === 'POST',
      ),
    );
  }

  const responsesPromise = Promise.all(waits);
  await modal.getByRole('button', { name: '确认' }).click();

  const responses = await responsesPromise;
  for (const res of responses) {
    expect(res.status()).toBe(201);
  }
  await expect(modal).toBeHidden();
}

test.describe('MiHub Core E2E Workflows', () => {
  test.beforeEach(async ({ page, request }) => {
    const res = await request.post('/__e2e__/reset');
    expect(res.ok()).toBe(true);
    const resetData = await res.json();
    if (resetData?.upstreamUrl) {
      E2E_SUB_URL = resetData.upstreamUrl;
    }
    await page.route('https://api.github.com/**', (route) =>
      route.fulfill({ status: 200, contentType: 'application/json', body: '{}' }),
    );
  });

  test('1. blocks unauthenticated /panel/dashboard access, authenticates admin at /panel, and supports logout', async ({
    page,
  }) => {
    const blockedRes = await page.goto('/panel/dashboard');
    expect(blockedRes?.status()).toBe(404);

    await page.goto('/panel');

    // Invalid password displays error alert and stays on login entry
    await page.locator('input[type="password"]').fill('wrong-password');
    await page.locator('button[type="submit"]').click();
    await expect(page.getByRole('alert')).toBeVisible();
    await expect(page).toHaveURL(/\/panel$/);

    // Valid password logs in and renders Dashboard
    await page.locator('input[type="password"]').fill('e2e-admin-password');
    await page.locator('button[type="submit"]').click();
    await page.waitForURL('**/panel/dashboard');
    await expect(page.getByRole('button', { name: '批量导入' })).toBeVisible();

    // Logout clears session and blocks /panel/dashboard again
    const [logoutRes] = await Promise.all([
      page.waitForResponse((r) => r.url().includes('/api/logout') && r.request().method() === 'POST'),
      page.getByRole('button', { name: '退出登录' }).click(),
    ]);
    expect(logoutRes.status()).toBe(200);
    const afterLogoutRes = await page.goto('/panel/dashboard');
    expect(afterLogoutRes?.status()).toBe(404);
  });

  test('2. imports subscriptions and manual nodes via unified ImportModal and persists across reload', async ({
    page,
  }) => {
    await loginAsAdmin(page);

    await submitBulkImportAndWaitSave(page, `${E2E_SUB_URL}\n${E2E_MANUAL_NODE}`);

    // Verify imported subscription in /panel/sources?tab=airports
    await page.goto('/panel/sources?tab=airports');
    await expect(page.locator('body')).toContainText(E2E_SUB_URL);

    // Verify imported manual node in /panel/sources?tab=nodes and after full page reload
    await page.goto('/panel/sources?tab=nodes');
    await expect(page.locator('body')).toContainText('Manual-HK-Edge');

    await page.reload();
    await expect(page.locator('body')).toContainText('Manual-HK-Edge');
  });

  test('3. applies exclude/filter rules on subscription and previews processed nodes', async ({ page }) => {
    await loginAsAdmin(page);

    // Import test subscription and wait for the post-import node-count refresh to settle,
    // so it cannot race with the edit below.
    const nodeCountDone = page.waitForResponse(
      (res) => res.url().includes('/api/node-count') && res.request().method() === 'POST',
    );
    await submitBulkImportAndWaitSave(page, E2E_SUB_URL);
    await nodeCountDone;

    // Edit subscription to exclude keyword '官网'
    await page.goto('/panel/sources?tab=airports');
    await page.getByRole('button', { name: '编辑' }).first().click();
    const editModal = page.getByRole('dialog');
    await expect(editModal).toBeVisible();

    await editModal.getByRole('button', { name: /包含\/排除节点/ }).click();
    await editModal.getByRole('button', { name: '官网', exact: true }).click();
    const [patchRes] = await Promise.all([
      page.waitForResponse((res) => res.url().includes('/api/subscriptions/') && res.request().method() === 'PATCH'),
      editModal.getByRole('button', { name: '确认' }).click(),
    ]);
    expect(patchRes.status()).toBe(200);
    // Pinpoint where the rule could get lost: the request payload vs. the persisted record.
    expect(String(patchRes.request().postDataJSON()?.exclude ?? '')).toContain('官网');
    expect(JSON.stringify(await patchRes.json())).toContain('官网');
    await expect(editModal).toBeHidden();

    // Open NodePreviewModal via MoreActionsMenu and verify filtered node preview
    await page.getByRole('button', { name: '更多操作' }).first().click();
    const [previewRes] = await Promise.all([
      page.waitForResponse((res) => res.url().includes('/api/subscription-nodes') && res.request().method() === 'POST'),
      page.getByTestId('subscription-menu-preview').click(),
    ]);
    expect(previewRes.status()).toBe(200);

    const previewModal = page.getByRole('dialog');
    await expect(previewModal).toBeVisible();
    await expect(previewModal).toContainText('HK-VIP-01');
    await expect(previewModal).toContainText('US-Pro-01');
    await expect(previewModal).toContainText('SG-Speed-01');
    await expect(previewModal).not.toContainText('JP-Trial-官网');
  });

  test('4. creates a profile and bound user, opens UserSubscriptionLinkModal, and serves valid Clash & Sing-Box outputs', async ({
    page,
    request,
  }) => {
    await loginAsAdmin(page);

    // Import subscription + manual node and wait for the post-import node-count refresh to settle,
    // so it cannot race with the edit below.
    const nodeCountDone = page.waitForResponse(
      (res) => res.url().includes('/api/node-count') && res.request().method() === 'POST',
    );
    await submitBulkImportAndWaitSave(page, `${E2E_SUB_URL}\n${E2E_MANUAL_NODE}`);
    await nodeCountDone;

    // Configure exclude rule '官网' on imported subscription
    await page.goto('/panel/sources?tab=airports');
    await page.getByRole('button', { name: '编辑' }).first().click();
    const editModal = page.getByRole('dialog');
    await editModal.getByRole('button', { name: /包含\/排除节点/ }).click();
    await editModal.getByRole('button', { name: '官网', exact: true }).click();
    const [patchRes] = await Promise.all([
      page.waitForResponse((res) => res.url().includes('/api/subscriptions/') && res.request().method() === 'PATCH'),
      editModal.getByRole('button', { name: '确认' }).click(),
    ]);
    expect(patchRes.status()).toBe(200);
    // Pinpoint where the rule could get lost: the request payload vs. the persisted record.
    expect(String(patchRes.request().postDataJSON()?.exclude ?? '')).toContain('官网');
    expect(JSON.stringify(await patchRes.json())).toContain('官网');
    await expect(editModal).toBeHidden();

    // Create a new Profile on /panel/subscriptions?tab=profiles
    await page.goto('/panel/subscriptions?tab=profiles');
    await page.getByRole('button', { name: '新增' }).click();

    const profileModal = page.getByRole('dialog', { name: /新增方案/ });
    await expect(profileModal).toBeVisible();
    await profileModal.locator('#profile-name').fill('E2E主力订阅');

    // Switch to resources tab, then select subscriptions and manual nodes from single-layer accordion cards
    await profileModal.getByTestId('profile-tab-resources').click();
    const subsCard = profileModal.getByTestId('profile-source-card-subscriptions');
    const subsSelectAll = subsCard.getByRole('button', { name: '全选', exact: true });
    if (!(await subsSelectAll.isVisible())) {
      await subsCard.getByTestId('profile-source-toggle-subscriptions').click();
    }
    await subsSelectAll.click();

    const nodesCard = profileModal.getByTestId('profile-source-card-nodes');
    const nodesSelectAll = nodesCard.getByRole('button', { name: '全选', exact: true });
    if (!(await nodesSelectAll.isVisible())) {
      await nodesCard.getByTestId('profile-source-toggle-nodes').click();
    }
    await nodesSelectAll.click();
    const [createProfileRes] = await Promise.all([
      page.waitForResponse((res) => res.url().includes('/api/profiles') && res.request().method() === 'POST'),
      profileModal.getByRole('button', { name: '确认' }).click(),
    ]);
    expect(createProfileRes.status()).toBe(201);
    await expect(profileModal).toBeHidden();
    await expect(page.locator('body')).toContainText('E2E主力订阅');

    // Create a user bound to 'E2E主力订阅' on /panel/subscriptions?tab=users
    await page.goto('/panel/subscriptions?tab=users');
    await page.getByTestId('members-view-create-btn').click();
    const memberModal = page.getByRole('dialog');
    await expect(memberModal).toBeVisible();
    await memberModal.getByTestId('member-dialog-plan-select').click();
    await page.getByRole('option', { name: 'E2E主力订阅' }).click();
    await memberModal.getByTestId('member-dialog-email-input').fill('e2e-user@example.com');
    const [createMemberRes] = await Promise.all([
      page.waitForResponse((res) => res.url().includes('/api/members') && res.request().method() === 'POST'),
      memberModal.getByTestId('member-dialog-submit-btn').click(),
    ]);
    expect(createMemberRes.status()).toBe(201);
    const createdMemberBody = await createMemberRes.json();
    const userToken = createdMemberBody?.data?.subscription?.token;
    expect(userToken).toBeTruthy();
    await expect(memberModal).toBeHidden();

    // Verify UserSubscriptionLinkModal shows Clash & Sing-Box links
    await page.getByTestId('member-copy-primary-link').first().click();
    const linkModal = page.getByTestId('user-subscription-link-dialog');
    await expect(linkModal).toBeVisible();
    await expect(linkModal).toContainText('Clash');
    await expect(linkModal).toContainText('Sing-Box');

    // Verify real subscription endpoints generated for the user token
    const clashResponse = await request.get(`/sub/${userToken}?clash`, {
      headers: { 'User-Agent': 'clash-verge/v1.7.0' },
    });
    expect(clashResponse.status()).toBe(200);
    const clashBody = await clashResponse.text();
    expect(clashBody).toContain('proxies:');
    expect(clashBody).toContain('HK-VIP-01');
    expect(clashBody).toContain('Manual-HK-Edge');
    expect(clashBody).not.toContain('JP-Trial-官网');

    const singboxResponse = await request.get(`/sub/${userToken}?singbox`, {
      headers: { 'User-Agent': 'sing-box/1.10.0' },
    });
    expect(singboxResponse.status()).toBe(200);
    const singboxJson = await singboxResponse.json();
    const outboundTagsText = (singboxJson.outbounds || []).map((item) => item.tag).join('\n');
    expect(outboundTagsText).toContain('HK-VIP-01');
    expect(outboundTagsText).toContain('Manual-HK-Edge');
    expect(outboundTagsText).not.toContain('JP-Trial-官网');
  });

  test('5. / public page batches release checks into 1 POST and serves WebP icons with cache headers & 404 on missing .png', async ({
    page,
    request,
  }) => {
    const batchRequests = [];
    const legacyReleaseRequests = [];
    await page.route('**/api/releases/batch', async (route) => {
      const payload = route.request().postDataJSON();
      batchRequests.push(payload);
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          github: {
            'SagerNet/sing-box': { tag_name: 'v1.11.4', published_at: '2026-01-01T00:00:00Z' },
          },
          appstore: {
            'us:932747118': { tag_name: '2.2.59', published_at: '2026-01-02T00:00:00Z' },
          },
        }),
      });
    });
    await page.route('**/api/github/release*', async (route) => {
      legacyReleaseRequests.push(route.request().url());
      await route.continue();
    });

    await page.goto('/');
    await expect(page.getByText('v1.11.4').first()).toBeVisible({ timeout: 10_000 });
    await expect(page.getByText('2.2.59').first()).toBeVisible();

    expect(batchRequests).toHaveLength(1);
    expect(legacyReleaseRequests).toHaveLength(0);
    const repos = batchRequests[0]?.repos || [];
    expect(repos.filter((r) => r === 'SagerNet/sing-box')).toHaveLength(1);

    // Verify WebP icon + Cache-Control header directly against Go backend, and 404 for removed .png fallback
    const webpRes = await request.get('/icons/clients/surge.webp');
    expect(webpRes.status()).toBe(200);
    expect(webpRes.headers()['content-type']).toBe('image/webp');
    expect(webpRes.headers()['cache-control']).toContain('public, max-age=604800');

    const missingPngRes = await request.get('/icons/clients/surge.png');
    expect(missingPngRes.status()).toBe(404);
  });
});
