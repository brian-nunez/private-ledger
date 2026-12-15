import assert from 'node:assert/strict';
import test from 'node:test';
import { currency, grouped, periodStatus, vaultStatus } from '../static/format.js';

test('group financial values without converting decimal strings to floating point', () => {
  assert.equal(currency('92233720368547758.07'), '$92,233,720,368,547,758.07');
  assert.equal(currency('-92233720368547758.08'), '-$92,233,720,368,547,758.08');
  assert.equal(currency('0.00'), '$0.00');
  assert.equal(currency(null), '—');
  assert.equal(grouped('-1000.0010'), '-1,000.0010');
  assert.equal(grouped(8257), '8,257');
});

test('integrity warnings are visible even when the vault passes hard checks', () => {
  assert.deepEqual(vaultStatus({ Healthy: true, Warnings: null }), ['healthy', 'Vault healthy']);
  assert.deepEqual(vaultStatus({ Healthy: true, Warnings: [{}] }), ['warning', 'Vault · 1 warning']);
  assert.deepEqual(vaultStatus({ Healthy: true, Warnings: Array(79) }), ['warning', 'Vault · 79 warnings']);
  assert.equal(vaultStatus({ Healthy: false, Errors: [{}], Warnings: [{}] })[0], 'unhealthy');
});

test('mark actual months that have no matching actual pay stub for that year', () => {
  const status = periodStatus([
    { PayDate: '2025-01-10', Status: 'actual' },
    { PayDate: '2026-01-10', Status: 'estimated' },
    { PayDate: '2026-02-10', Status: 'actual' },
  ], 2026);
  assert.equal(status({ Status: 'actual', Month: 1 }), 'Actual · no pay stub');
  assert.equal(status({ Status: 'actual', Month: 2 }), 'actual');
  assert.equal(status({ Status: 'projected', Month: 3 }), 'projected');
});
