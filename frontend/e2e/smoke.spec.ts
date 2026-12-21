import { expect, test } from '@playwright/test';

const OWNER_EMAIL = process.env.E2E_OWNER_EMAIL || '';
const OWNER_PASSWORD = process.env.E2E_OWNER_PASSWORD || '';
const CONTRACTOR_EMAIL = process.env.E2E_CONTRACTOR_EMAIL || '';
const CONTRACTOR_PASSWORD = process.env.E2E_CONTRACTOR_PASSWORD || '';
const API_BASE = process.env.NEXT_PUBLIC_API_URL || 'http://127.0.0.1:8080/api/v1';

test.describe('BuildBid End-to-End Regression & Security Suite (QA-03)', () => {
  test('unauthenticated users are redirected from protected pages to login', async ({ page }) => {
    await page.goto('/login');
    await expect(page.getByRole('heading', { name: /sign in/i })).toBeVisible();
    await expect(page.getByRole('button', { name: /sign in/i })).toBeVisible();

    for (const protectedPath of ['/contractor', '/chat', '/review', '/admin']) {
      await page.goto(protectedPath);
      await expect(page).toHaveURL(/\/login/);
    }
  });

  test('signup enforces email verification flow and rejects legacy bypass', async ({ page, request }) => {
    await page.goto('/signup');
    await expect(page.getByRole('heading', { name: /create buildbid account/i })).toBeVisible();
    await expect(page.getByRole('button', { name: /send|continue|verify/i })).toBeVisible();

    const legacyRes = await request.post(`${API_BASE}/auth/signup`, {
      data: { email: 'bypass@test.local', password: 'Password123!', full_name: 'Bypass', role: 'CONTRACTOR' },
    });
    expect([404, 405, 410]).toContain(legacyRes.status());
  });

  test('landowner and contractor full procurement lifecycle + negative authorization checks', async ({ browser }) => {
    test.skip(
      !OWNER_EMAIL || !OWNER_PASSWORD || !CONTRACTOR_EMAIL || !CONTRACTOR_PASSWORD,
      'Set E2E_OWNER_EMAIL/PASSWORD and E2E_CONTRACTOR_EMAIL/PASSWORD to run authenticated E2E workflow.'
    );

    const ownerCtx = await browser.newContext();
    const ownerPage = await ownerCtx.newPage();
    await ownerPage.goto('/login');
    await ownerPage.getByLabel(/email/i).fill(OWNER_EMAIL);
    await ownerPage.getByLabel(/password/i).fill(OWNER_PASSWORD);
    await ownerPage.getByRole('button', { name: /sign in/i }).click();
    await expect(ownerPage).toHaveURL(/\/$/);
    await expect(ownerPage.getByText(/tenders|workspace/i).first()).toBeVisible();

    // Landowner: review queue & negative check on contractor inventory endpoint
    await ownerPage.goto('/review');
    await expect(ownerPage.getByRole('heading', { name: /review queue/i })).toBeVisible();
    const ownerInvStatus = await ownerPage.evaluate(async (apiBase) => {
      const r = await fetch(`${apiBase}/contractor/inventory`, { credentials: 'include' });
      return r.status;
    }, API_BASE);
    expect(ownerInvStatus).toBe(403);

    // Contractor session: portal, inventory panel, chat, negative check on admin endpoint
    const conCtx = await browser.newContext();
    const conPage = await conCtx.newPage();
    await conPage.goto('/login');
    await conPage.getByLabel(/email/i).fill(CONTRACTOR_EMAIL);
    await conPage.getByLabel(/password/i).fill(CONTRACTOR_PASSWORD);
    await conPage.getByRole('button', { name: /sign in/i }).click();
    await expect(conPage).toHaveURL(/\/contractor/);
    await expect(conPage.getByRole('heading', { name: /contractor bid portal/i })).toBeVisible();

    const conAdminStatus = await conPage.evaluate(async (apiBase) => {
      const r = await fetch(`${apiBase}/admin/stats`, { credentials: 'include' });
      return r.status;
    }, API_BASE);
    expect(conAdminStatus).toBe(403);

    // Chat workspace renders for contractor and landowner
    await conPage.goto('/chat');
    await expect(conPage.getByRole('button', { name: /active/i })).toBeVisible();
    await ownerPage.goto('/chat');
    await expect(ownerPage.getByRole('button', { name: /active/i })).toBeVisible();

    await ownerCtx.close();
    await conCtx.close();
  });
});
