import { expect } from '@playwright/test';
import { test, fixture, commit, preview } from './vault.js';

const upload = (name, content) => ({
  name, mimeType: name.endsWith('.csv') ? 'text/csv' : 'application/json', buffer: Buffer.from(content),
});
const panel = (page, name) => page.locator('article').filter({
  has: page.getByRole('heading', { name, exact: true }),
});
const click = (page, name) => page.getByRole('button', { name, exact: true }).click();
const navigate = (page, view) => page.getByRole('link', { name: view, exact: true }).click();

test('empty vault, invalid JSON, CSV mapping, duplicate and restart', async ({ page, vault }, info) => {
  await expect(page.getByText(/No accounts yet/)).toBeVisible();
  vault.expectError('imports/diff', 500);
  const bad = await preview(page, upload('bad.json', '{'));
  await expect(bad.getByRole('status')).toContainText('vault operation failed');
  await expect(bad.getByText('Confirm Import')).toBeDisabled();
  await page.keyboard.press('Escape');

  const csv = upload('sample.csv', 'Date,Desc,Amt\n2026-11-02,Corner cafe,-12.50\n');
  const unmapped = await preview(page, csv);
  await expect(unmapped.getByRole('status')).toContainText('Choose a CSV mapping profile');
  await expect(unmapped.getByText('Confirm Import')).toBeDisabled();
  await page.keyboard.press('Escape');
  const profile = upload('profile.json', JSON.stringify({
    account: { institution: 'Local', name: 'Daily', account_group: 'cash', tax_bucket: 'taxable' },
    date_layout: 'YYYY-MM-DD', columns: { date: 'Date', description: 'Desc', amount: 'Amt' },
  }));
  await commit(page, csv, profile);
  await expect(page.locator('.account-activity')).toContainText('Corner cafe');
  const duplicate = await preview(page, csv, profile);
  await expect(duplicate.getByRole('status')).toContainText('blocking');
  await expect(duplicate.getByText('Confirm Import')).toBeDisabled();
  await page.keyboard.press('Escape');
  await page.locator('#privacy').click();
  await vault.recreate();
  await expect(page.locator('.account-activity tbody tr')).toHaveCount(1);
  await expect(page.locator('.account-activity')).toContainText('Corner cafe');
  await expect(page.locator('#privacy')).toHaveText('Show Amounts');
  await expect(page.locator('[data-money]').first()).toHaveText('•••••');
  expect(await page.locator('[data-money]').allTextContents()).not.toContainEqual(expect.stringContaining('$'));
  await page.screenshot({ path: info.outputPath('private.png'), fullPage: true });
  await page.locator('#privacy').click();
  await expect(page.locator('.account-activity')).toContainText('-$12.50');
});

test('income, historical balances and monthly compounding', async ({ page, vault }, info) => {
  await commit(page, fixture('account_snapshot'));
  await expect(panel(page, 'Net Worth History').locator('.bar-row').last()).toContainText('$58400.00');
  await commit(page, fixture('pay_stubs'));
  await navigate(page, 'Income');
  await page.getByLabel('Income year').fill('2026');
  await click(page, 'View year');
  const paycheck = panel(page, 'Selected Paycheck');
  await expect(paycheck).toContainText('$6346.15');
  await expect(paycheck).toContainText('$3961.90');
  await expect(panel(page, 'YTD Actual')).toContainText('$6346.15');
  await expect(panel(page, 'Est. Full Year')).toContainText('$3961.90');
  await expect(panel(page, 'Monthly Income').locator('tbody tr')).toHaveCount(1);
  await expect(panel(page, 'Monthly Income')).toContainText('$6346.15');
  let cents = 5840000n;
  for (let i = 0; i < 12; i++) cents += (cents * 34000n + 6000000n) / 12000000n + 80000n;
  const projections = panel(page, 'Projected Net Worth').locator('.bar-row');
  await expect(projections).toHaveCount(10);
  await expect(projections.first()).toContainText('$' + (cents / 100n) + '.' + String(cents % 100n).padStart(2, '0'));
  await page.screenshot({ path: info.outputPath('income.png'), fullPage: true });
});

async function edit(page, field, value) {
  const form = page.locator('form').filter({ hasText: 'Save field' });
  await form.getByLabel('Field').selectOption(field);
  await form.getByLabel('New value').fill(value);
  await form.getByLabel('Reason').fill('Correct statement label');
  await click(page, 'Save field');
  await expect(page.getByRole('row').filter({ hasText: value })).toBeVisible();
}

test('edits, override protection, integrity, backup and rollback', async ({ page, vault }) => {
  const id = await commit(page, fixture('statement'));
  const duplicate = await preview(page, fixture('statement'));
  await expect(duplicate.getByRole('status')).toContainText('blocking');
  await expect(duplicate.getByText('Confirm Import')).toBeDisabled();
  await page.keyboard.press('Escape');
  await navigate(page, 'Data');
  const status = page.getByRole('region', { name: 'Data' }).getByRole('status');
  await click(page, 'Vault Operations');
  await click(page, 'Replay Verify');
  await expect(status).toContainText('"Clean":true');
  await click(page, 'Accounts Registry');
  await edit(page, 'name', 'Daily account');
  await click(page, 'Transactions & Taxonomy');
  await expect(panel(page, 'Transactions')).toBeVisible();
  await edit(page, 'display_description', 'Coffee');
  await click(page, 'Reset Override');
  await expect(panel(page, 'Transactions')).toContainText('No manual overrides');
  await edit(page, 'display_description', 'Breakfast');
  await click(page, 'Vault Operations');
  await click(page, 'Integrity Check');
  await expect(status).toContainText('"Healthy":true');
  await page.getByLabel('Backup file path').fill('/data/test.db');
  await click(page, 'Create backup');
  await expect(status).toContainText('Backup created');
  await expect(status).toContainText(vault.backupHash());

  const row = page.getByRole('row').filter({ hasText: id });
  const path = 'imports/' + id + '/rollback';
  vault.expectError(path, 409);
  const prompts = [];
  page.on('dialog', dialog => {
    prompts.push(dialog.message());
    return prompts.length === 2 ? dialog.dismiss() : dialog.accept();
  });
  const conflict = page.waitForResponse(response => response.url().endsWith(path));
  await click(page, 'Rollback');
  expect((await conflict).status()).toBe(409);
  await expect.poll(() => prompts.length).toBe(2);
  expect(prompts[1]).toContain('Force rollback');
  await page.reload();
  await click(page, 'Vault Operations');
  await expect(row).toContainText('committed');
  await click(page, 'Rollback');
  await expect(status).toContainText('Rolled back batch ' + id);
  await expect(row).toContainText('rolled_back');
  expect(prompts).toHaveLength(4);
  await click(page, 'Transactions & Taxonomy');
  await expect(panel(page, 'Transactions')).toContainText('No records to edit');
});
