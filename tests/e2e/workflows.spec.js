import { readFile } from 'node:fs/promises';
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
  await expect(panel(page, 'Net Worth History').locator('.history-readout')).toContainText('$58,400.00');
  const payroll = JSON.parse(await readFile(fixture('pay_stubs'), 'utf8'));
  payroll.payload.records[0].source = 'Example Corporation · Long Payroll Department Name · Biweekly Paycheck';
  await commit(page, upload('pay.json', JSON.stringify(payroll)));
  await navigate(page, 'Income');
  await page.getByLabel('Income year').fill('2026');
  await click(page, 'View year');
  const paycheck = panel(page, 'Selected Paycheck');
  await expect(paycheck).toContainText('$6,346.15');
  await expect(paycheck).toContainText('$3,961.90');
  await expect(panel(page, 'YTD Actual')).toContainText('$6,346.15');
  await expect(panel(page, 'YTD Actual')).toContainText('$3,961.90');
  await expect(panel(page, 'Year outlook')).toContainText('No projected months');
  await expect(panel(page, 'Est. Full Year')).toHaveCount(0);
  await expect(panel(page, 'Monthly Income').locator('tbody tr')).toHaveCount(1);
  await expect(panel(page, 'Monthly Income')).toContainText('$6,346.15');
  await expect(panel(page, 'Social Security Wage Cap')).toContainText('No wage cap configured');
  await expect(panel(page, 'Monthly Income')).not.toContainText('no pay stub');
  let cents = 5840000n;
  for (let i = 0; i < 12; i++) cents += (cents * 34000n + 6000000n) / 12000000n + 80000n;
  const projections = panel(page, 'Projected Net Worth').locator('.bar-row');
  await expect(projections).toHaveCount(10);
  await expect(projections.first()).toContainText('$' + (cents / 100n).toLocaleString('en-US') + '.' + String(cents % 100n).padStart(2, '0'));
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 900 });
    expect(await paycheck.evaluate(node => node.scrollWidth <= node.clientWidth)).toBe(true);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.screenshot({ path: info.outputPath('income-' + width + '.png'), fullPage: true });
  }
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
  await expect(page.locator('.verification')).toContainText('Replay matched');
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
  await expect(page.locator('.verification')).toContainText('Integrity check passed');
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

test('large transaction histories stay bounded and retain privacy across pages', async ({ page, vault }, info) => {
  const csv = upload('volume.csv', 'Date,Desc,Amt\n' +
    Array.from({ length: 8257 }, (_, i) => '2026-10-01,Purchase ' + i + ',-1234.56').join('\n'));
  const profile = upload('mapping.json', JSON.stringify({
    account: { institution: 'Local', name: 'Daily', account_group: 'cash', tax_bucket: 'taxable' },
    date_layout: 'YYYY-MM-DD', columns: { date: 'Date', description: 'Desc', amount: 'Amt' },
  }));
  await commit(page, csv, profile);
  const activity = page.locator('.account-activity');
  const rows = activity.locator('tbody tr');
  await expect(rows).toHaveCount(50);
  await expect(activity).toContainText('1–50 of 8,257');
  await expect(activity).toContainText('-$1,234.56');
  await activity.scrollIntoViewIfNeeded();
  await activity.locator('.page-controls').scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath('transactions.png') });
  await page.locator('#privacy').click();
  await click(page, 'Next');
  await expect(activity).toContainText('51–100 of 8,257');
  await expect(activity).not.toContainText('$');
  await click(page, 'Last');
  await expect(rows).toHaveCount(7);
  await expect(activity).toContainText('8,251–8,257 of 8,257');
  await expect(page.getByRole('button', { name: 'Next', exact: true })).toBeDisabled();
  await click(page, 'Previous');
  await expect(activity).toContainText('8,201–8,250');
  await click(page, 'First');
  await expect(activity).toContainText('1–50 of 8,257');
  await page.locator('.account-card').click();
  await click(page, 'Show all transactions');
  await expect(activity.getByText('Show all transactions')).toHaveCount(0);
  await navigate(page, 'Data');
  await click(page, 'Transactions & Taxonomy');
  const editor = panel(page, 'Transactions');
  await expect(editor.locator('select[name=id] option')).toHaveCount(50);
  await editor.getByRole('button', { name: 'Last' }).click();
  await expect(editor.locator('select[name=id] option')).toHaveCount(7);
});

test('market changes reconcile and repeated descriptions replay consistently', async ({ page, vault }) => {
  const statement = JSON.parse(await readFile(fixture('statement'), 'utf8'));
  Object.assign(statement.payload, {
    opening_balance: '1000.00', closing_balance: '1020.00', market_change_amount: '65.00',
    transactions: Array.from({ length: 9 }, (_, index) => ({
      posted_date: '2026-11-26', description: 'Broker fee', amount: '-' + (index + 1) + '.00',
    })),
  });
  await commit(page, upload('market.json', JSON.stringify(statement)));
  await vault.recreate();
  await expect(page.locator('.account-activity tbody tr')).toHaveCount(9);
  await navigate(page, 'Data');
  await click(page, 'Vault Operations');
  await click(page, 'Integrity Check');
  await expect(page.locator('.verification')).toContainText('Integrity check passed');
  await expect(page.locator('.verification')).toContainText('0 warnings');
  for (let i = 0; i < 3; i++) {
    const response = page.waitForResponse(r => r.url().endsWith('/vault/replay'));
    await click(page, 'Replay Verify');
    expect((await (await response).json()).data.Clean).toBe(true);
    await expect(page.locator('.verification')).toContainText('Replay matched');
  }
});

test('long history and account activity fit the screen', async ({ page, vault }, info) => {
  const snapshot = JSON.parse(await readFile(fixture('account_snapshot'), 'utf8'));
  snapshot.payload.as_of_date = '2018-07-31';
  await commit(page, upload('start.json', JSON.stringify(snapshot)));
  const statement = JSON.parse(await readFile(fixture('statement'), 'utf8'));
  statement.payload.transactions[0].description = 'Merchant-' + 'A'.repeat(160);
  await commit(page, upload('checking.json', JSON.stringify(statement)));
  const history = panel(page, 'Net Worth History');
  await click(page, 'All');
  await expect(history.getByRole('button', { name: 'All' })).toHaveAttribute('aria-pressed', 'true');
  const slider = history.getByRole('slider');
  await expect(slider).toHaveAttribute('max', '100');
  expect(await history.evaluate(node => node.offsetHeight)).toBeLessThan(500);
  await slider.press('Home');
  await expect(history).toContainText('2018-07');
  await expect(history).toContainText('$58,400.00');
  await page.locator('#privacy').click();
  await slider.press('End');
  await expect(history).toContainText('2026-11');
  await expect(history).not.toContainText('$');
  await page.locator('#privacy').click();
  await expect(panel(page, 'Annual Contribution Caps')).toHaveCount(0);
  await history.screenshot({ path: info.outputPath('history.png') });
  const activity = page.locator('.account-activity');
  await expect(activity).toContainText('High Yield Checking');
  await expect(activity).toContainText('7710');
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 900 });
    expect(await activity.locator('.table-scroll').evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
    await activity.screenshot({ path: info.outputPath('activity-' + width + '.png') });
  }
});

test('a full actual year shows one set of recorded totals', async ({ page, vault }, info) => {
  const payroll = JSON.parse(await readFile(fixture('pay_stubs'), 'utf8'));
  const stub = payroll.payload.records[0];
  payroll.payload.records = Array.from({ length: 12 }, (_, index) => ({
    ...stub, pay_date: '2025-' + String(index + 1).padStart(2, '0') + '-15',
    external_id: 'month-' + index,
  }));
  await commit(page, upload('payroll.json', JSON.stringify(payroll)));
  await navigate(page, 'Income');
  await page.getByLabel('Income year').fill('2025');
  await click(page, 'View year');
  await expect(panel(page, 'Year outlook')).toContainText('All 12 months are marked actual');
  await expect(panel(page, 'YTD Actual')).toContainText('$76,153.80');
  await expect(panel(page, 'Est. Full Year')).toHaveCount(0);
  await page.locator('.income-summaries').screenshot({ path: info.outputPath('actual-year.png') });
});

test('find batches and taxonomy entries across pages and review vault checks', async ({ page, vault }, info) => {
  const payroll = JSON.parse(await readFile(fixture('pay_stubs'), 'utf8'));
  const api = vault.url + '/api/v1/';
  for (let i = 1; i <= 17; i++) {
    payroll.payload.records[0].pay_date = '2026-11-' + String(i).padStart(2, '0');
    payroll.payload.records[0].external_id = 'pay-' + i;
    const response = await page.request.post(api + 'import', {
      data: { filename: 'pay.json', contents: JSON.stringify(payroll) },
    });
    expect(response.ok()).toBe(true);
    const saved = await page.request.put(api + 'taxonomy/buckets', {
      data: { value: { ID: 'type-' + i, Name: 'Example category ' + i }, reason: 'Fixture' },
    });
    expect(saved.ok()).toBe(true);
  }
  await navigate(page, 'Data');
  await click(page, 'Vault Operations');
  const batches = panel(page, 'Import Batches');
  const rows = batches.locator('tbody tr');
  await expect(rows).toHaveCount(15);
  await batches.getByRole('button', { name: 'Next' }).click();
  await expect(rows).toHaveCount(2);
  const id = await rows.last().locator('td').first().innerText();
  await batches.getByRole('searchbox').fill(id);
  await expect(rows).toHaveCount(1);
  await expect(rows).toContainText(id);
  await expect(rows.getByRole('button', { name: 'Rollback' })).toHaveCount(1);
  await click(page, 'Integrity Check');
  await expect(page.locator('.verification')).toContainText('0 errors');
  await click(page, 'Replay Verify');
  await expect(page.locator('.verification')).toContainText('17 batches replayed');
  await expect(page.locator('.verification')).toContainText('Replay matched');
  await panel(page, 'Vault Operations').screenshot({ path: info.outputPath('verification.png') });
  await click(page, 'Transactions & Taxonomy');
  const taxonomy = panel(page, 'Taxonomy');
  await expect(taxonomy.locator('tbody tr')).toHaveCount(15);
  await taxonomy.getByRole('button', { name: 'Next' }).click();
  await taxonomy.getByRole('searchbox').fill('EXAMPLE CATEGORY 17');
  await expect(taxonomy.locator('tbody tr')).toHaveCount(1);
  await expect(taxonomy).toContainText('type-17');
  await taxonomy.getByRole('searchbox').fill('unknown-category');
  await expect(taxonomy).toContainText('No matches');
  await taxonomy.getByRole('searchbox').clear();
  await expect(taxonomy.locator('tbody tr')).toHaveCount(15);
});
