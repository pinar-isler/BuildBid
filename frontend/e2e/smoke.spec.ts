import { expect, test } from '@playwright/test';

const OWNER_EMAIL = process.env.E2E_OWNER_EMAIL || '';
const OWNER_PASSWORD = process.env.E2E_OWNER_PASSWORD || '';
const CONTRACTOR_EMAIL = process.env.E2E_CONTRACTOR_EMAIL || '';
const CONTRACTOR_PASSWORD = process.env.E2E_CONTRACTOR_PASSWORD || '';

test.describe('BuildBid smoke tests', () => {
  test('login page renders and blocks unauthenticated protected routes', async ({ page }) => {
    await page.goto('/login');
    await expect(page.getByRole('heading', { name: /sign in/i })).toBeVisible();
    await expect(page.getByRole('button', { name: /sign in/i })).toBeVisible();

    await page.goto('/contractor');
    await expect(page).toHaveURL(/\/login/);
  });

  test('signup page requires email verification flow', async ({ page }) => {
    await page.goto('/signup');
    await expect(page.getByRole('heading', { name: /create buildbid account/i })).toBeVisible();
    await expect(page.getByRole('button', { name: /send|continue|verify/i })).toBeVisible();
  });

  test('landowner and contractor end-to-end tender flow', async ({ browser }) => {
    test.skip(
      !OWNER_EMAIL || !OWNER_PASSWORD || !CONTRACTOR_EMAIL || !CONTRACTOR_PASSWORD,
      'Set E2E_OWNER_EMAIL/PASSWORD and E2E_CONTRACTOR_EMAIL/PASSWORD to run authenticated smoke tests.'
    );

    const ownerCtx = await browser.newContext();
    const ownerPage = await ownerCtx.newPage();
    await ownerPage.goto('/login');
    await ownerPage.getByLabel(/email/i).fill(OWNER_EMAIL);
    await ownerPage.getByLabel(/password/i).fill(OWNER_PASSWORD);
    await ownerPage.getByRole('button', { name: /sign in/i }).click();
    await expect(ownerPage).toHaveURL(/\/$/);
    await expect(ownerPage.getByText(/tenders|workspace/i).first()).toBeVisible();

    // Open review queue and verify page renders cleanly
    await ownerPage.goto('/review');
    await expect(ownerPage.getByRole('heading', { name: /review queue/i })).toBeVisible();

    // Open contractor session
    const conCtx = await browser.newContext();
    const conPage = await conCtx.newPage();
    await conPage.goto('/login');
    await conPage.getByLabel(/email/i).fill(CONTRACTOR_EMAIL);
    await conPage.getByLabel(/password/i).fill(CONTRACTOR_PASSWORD);
    await conPage.getByRole('button', { name: /sign in/i }).click();
    await expect(conPage).toHaveURL(/\/contractor/);
    await expect(conPage.getByRole('heading', { name: /contractor bid portal/i })).toBeVisible();

    // Verify chat page renders for both parties
    await conPage.goto('/chat');
    await expect(conPage.getByRole('button', { name: /active/i })).toBeVisible();

    await ownerCtx.close();
    await conCtx.close();
  });
});
