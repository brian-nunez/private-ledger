import test from 'node:test';
import assert from 'node:assert/strict';
import { describeCheck, issueLabel } from '../static/verification.js';

test('integrity distinguishes warnings, failures and missing results', () => {
  const warning = { Code: 'statement_post_import_drift', EntityType: 'statement', EntityID: 'id_1', Message: 'sensitive' };
  const report = describeCheck({ Healthy: true, ChecksRun: ['balance'], Errors: null, Warnings: [warning] });
  assert.equal(report.title, 'Integrity check passed with warnings');
  assert.deepEqual(report.summary, ['1 check', '0 errors', '1 warning']);
  assert.equal(issueLabel(warning), 'statement · id_1 · statement post import drift');
  assert.equal(describeCheck({ Healthy: false, Errors: [warning] }).title, 'Integrity check failed');
  assert.throws(() => describeCheck({}), /unavailable/);
});

test('replay reports expected edits separately from failures without exposing financial values', () => {
  const drift = { Kind: 'transaction', Field: 'amount_cents', Reason: 'manual_override', Key: 'tx_1', LiveValue: 'sensitive' };
  const result = describeCheck({ Clean: true, BatchesReplayed: 1, ExpectedDrift: [drift] });
  assert.equal(result.title, 'Replay matched');
  assert.equal(result.summary[2], '1 expected change');
  assert.equal(issueLabel(drift), 'transaction · tx_1 · amount cents · manual override');
  const failure = { BatchID: 'b_2', Filename: 'sensitive' };
  const mismatch = describeCheck({ Clean: false, BatchesReplayed: 432, Divergences: [drift], BatchErrors: [failure] });
  assert.equal(mismatch.title, 'Replay needs review');
  assert.deepEqual(mismatch.summary, ['432 batches replayed', '1 batch error', '0 expected changes', '1 unexplained difference']);
  assert.equal(issueLabel(failure), 'Batch b_2 could not be replayed');
});
