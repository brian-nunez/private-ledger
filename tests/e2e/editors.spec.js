import { readFile } from 'node:fs/promises';
import { expect } from '@playwright/test';
import { test, commit, fixture } from './vault.js';

const button = (page, name) => page.getByRole('button', { name, exact: true });
const feedback = page => page.getByRole('region', { name: 'Data' }).locator('.editor-status');
const formFor = (page, label) => page.locator('form').filter({ has: button(page, label) });

async function navigate(page, name) {
  const link = page.getByRole('link', { name, exact: true });
  await link.click();
  await expect(link).toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('region', { name, exact: true })).toBeVisible();
}

async function submit(page, label, values = {}, invalid = false) {
  const form = formFor(page, label);
  for (const [name, value] of Object.entries(values)) {
    const field = form.locator('[name="' + name + '"]');
    if (await field.evaluate(node => node.tagName === 'SELECT')) await field.selectOption(value);
    else await field.fill(value);
  }
  const original = await form.elementHandle();
  await button(page, label).click();
  if (invalid) {
    await expect(feedback(page)).toContainText(/invalid/i);
    await expect(button(page, label)).toBeEnabled();
    return;
  }
  await expect(feedback(page)).toHaveText(/^Saved/);
  await page.waitForFunction(node => !node.isConnected, original, { timeout: 5000 });
}

async function viewYear(page, value) {
  const year = page.getByLabel('Income year');
  await year.fill(value);
  const original = await year.elementHandle();
  await button(page, 'View year').click();
  await page.waitForFunction(node => !node.isConnected, original, { timeout: 5000 });
  await expect(year).toHaveValue(value);
}

async function downloadBundle(page) {
  await button(page, 'Vault Operations').click();
  const pending = page.waitForEvent('download', { timeout: 10000 });
  await page.getByRole('link', { name: 'Download export' }).click();
  const download = await pending;
  return JSON.parse(await readFile(await download.path(), 'utf8'));
}

test('account creation, invalid rate recovery and monthly rate boundaries', async ({ page, vault }) => {
  await navigate(page, 'Data');
  await button(page, 'Account Rates').click();
  await expect(page.getByText(/Create or import an account/)).toBeVisible();
  await button(page, 'Accounts Registry').click();
  await submit(page, 'Create account', {
    institution: 'Test Bank', name: 'Reserve', mask: '1234', reason: 'Open account',
  });
  await expect(page.getByRole('row', { name: /Reserve/ })).toContainText('$0.00');
  await button(page, 'Account Rates').click();
  const account = formFor(page, 'Save rate override').locator('select[name=id]');
  const id = await account.inputValue();
  vault.expectError('accounts/' + id + '/rates', 400);
  await submit(page, 'Save rate override', {
    year: '2027', month: '11', rate: 'oops', contribution: '125.50', operation: 'forward', reason: 'Winter rate',
  }, true);
  await submit(page, 'Save rate override', { rate: '4.25' });
  const forward = await downloadBundle(page);
  expect(forward.account_rate_schedules).toEqual([11, 12].map(month => ({
    account_id: id, year: 2027, month, rate_pct: '4.25', monthly_contrib: '125.50',
  })));
  await button(page, 'Account Rates').click();
  await submit(page, 'Save rate override', {
    year: '2027', month: '12', rate: '3.50', contribution: '80.00', reason: 'December change',
  });
  page = await vault.recreate({ newSession: true });
  await navigate(page, 'Data');
  await button(page, 'Accounts Registry').click();
  await expect(page.getByRole('row', { name: /Reserve/ })).toBeVisible();
  const bundle = await downloadBundle(page);
  expect(bundle.account_rate_schedules).toEqual([
    { account_id: id, year: 2027, month: 11, rate_pct: '4.25', monthly_contrib: '125.50' },
    { account_id: id, year: 2027, month: 12, rate_pct: '3.50', monthly_contrib: '80.00' },
  ]);
});

test('paycheck correction and baseline survive restart and income navigation', async ({ page, vault }) => {
  await commit(page, fixture('pay_stubs'));
  await navigate(page, 'Data');
  await submit(page, 'Save paycheck amounts', { gross: '6446.15', net: '4061.90', reason: 'Correct gross and net' });
  await submit(page, 'Save baseline', { year: '2027', salary: '60000.00', bonus: '1200.00', reason: 'Annual plan' });
  await submit(page, 'Apply to projected months', { year: '2027', reason: 'Populate projections' });
  page = await vault.recreate({ newSession: true });
  await navigate(page, 'Income');
  const year = page.getByLabel('Income year');
  await viewYear(page, '2026');
  const paycheck = page.locator('article').filter({ hasText: 'Selected Paycheck' });
  await expect(paycheck).toContainText('$6,446.15');
  await expect(paycheck).toContainText('$4,061.90');
  await expect(page.locator('article').filter({ hasText: 'YTD Actual' })).toContainText('$6,446.15');
  await viewYear(page, '2027');
  const months = page.locator('article').filter({ hasText: 'Monthly Income' }).locator('tbody tr');
  await expect(months).toHaveCount(12);
  const forecast = page.locator('article.forecast');
  await expect(forecast).toContainText('0 months actual + 12 months projected');
  await expect(forecast).toContainText('$60,000.00');
  await expect(page.getByText('No actual income recorded.')).toBeVisible();
  await expect(months.first()).toContainText('$5,000.00');
  await expect(months.last()).toContainText('$1,200.00');
  await page.goBack({ timeout: 5000, waitUntil: 'commit' });
  await expect(page.getByRole('link', { name: 'Overview' })).toHaveAttribute('aria-current', 'page');
  await page.goForward({ timeout: 5000, waitUntil: 'commit' });
  await expect(year).toBeVisible();
});

test('taxonomy and categorization rules affect only matching purchases', async ({ page, vault }) => {
  await commit(page, fixture('statement'));
  await navigate(page, 'Data');
  await button(page, 'Transactions & Taxonomy').click();
  const entries = [
    { kind: 'flow-types', id: 'daily', name: 'Daily spending' },
    { kind: 'buckets', id: 'cafe', name: 'Cafe purchases' },
    { kind: 'merchant-groups', id: 'bakeries', name: 'Bakeries', bucket: 'cafe' },
  ];
  for (const entry of entries) {
    await submit(page, 'Save taxonomy entry', { ...entry, reason: 'Classify coffee' });
    await page.getByRole('searchbox', { name: 'Search taxonomy' }).fill(entry.name);
    await expect(page.getByRole('cell', { name: entry.name, exact: true })).toBeVisible();
  }
  await submit(page, 'Save rule', {
    id: 'coffee', pattern: 'DUNKIN', match: 'prefix', flow: 'daily', bucket: 'cafe', merchant: 'bakeries',
  });
  await expect(page.getByRole('row', { name: /coffee.*DUNKIN/ })).toBeVisible();
  await submit(page, 'Apply rules');
  page = await vault.recreate({ newSession: true });
  const purchase = page.locator('.account-activity').getByRole('row', { name: /DUNKIN/ });
  await expect(purchase).toContainText('Cafe purchases');
  await expect(purchase).toContainText('Daily spending');
  await navigate(page, 'Data');
  const bundle = await downloadBundle(page);
  expect(bundle.transactions).toHaveLength(2);
  expect(bundle.transactions.find(tx => tx.raw_description.startsWith('DUNKIN'))).toMatchObject({
    flow_type_id: 'daily', bucket_id: 'cafe', merchant_group_id: 'bakeries', amount: '-5.67',
  });
  const other = bundle.transactions.find(tx => tx.raw_description.startsWith('WHOLE FOODS'));
  expect(other.amount).toBe('-184.60');
  expect(other.bucket_id).not.toBe('cafe');
});

test('mixed income shows actual and projected months separately', async ({ page, vault }, info) => {
  await commit(page, fixture('pay_stubs'));
  await navigate(page, 'Data');
  await submit(page, 'Save baseline', { year: '2026', salary: '60000.00', reason: 'Monthly plan' });
  await submit(page, 'Apply to projected months', { year: '2026', reason: 'Fill missing months' });
  await navigate(page, 'Income');
  await viewYear(page, '2026');
  const forecast = page.locator('article.forecast');
  await expect(forecast).toContainText('1 month actual + 11 months projected');
  await expect(forecast).toContainText('$61,346.15');
  await expect(page.locator('article').filter({ hasText: 'YTD Actual' })).toContainText('$6,346.15');
  await page.locator('.income-summaries').screenshot({ path: info.outputPath('mixed-year.png') });
});
