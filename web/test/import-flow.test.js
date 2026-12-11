import assert from 'node:assert/strict';
import test from 'node:test';
import { createImportFlow, encodeBytes } from '../static/import-flow.js';

test('exact original bytes, including a UTF-8 BOM, survive transport', () => {
  const bytes = Uint8Array.from([0xef, 0xbb, 0xbf, 0x7b, 0x7d]);
  assert.deepEqual(new Uint8Array(Buffer.from(encodeBytes(bytes), 'base64')), bytes);
});

test('blocked preview cannot stage or commit', async () => {
  const calls = [];
  const flow = createImportFlow(async path => {
    calls.push(path);
    return { CanCommit: false };
  });
  await flow.preview({ filename: 'invalid.json', contents_base64: 'AAAA' });
  await assert.rejects(flow.commit(), /Preview a valid import/);
  assert.deepEqual(calls, ['imports/diff']);
});

test('verified preview locks the payload and commit retry keeps the same staged batch', async () => {
  const calls = [];
  let attempts = 0;
  const flow = createImportFlow(async (path, method, input) => {
    calls.push([path, method, input?.contents_base64]);
    if (path.endsWith('/diff')) return { CanCommit: true };
    if (path.endsWith('/stage')) return { Batch: { ID: 'batch', State: 'verified' } };
    attempts += 1;
    if (attempts === 1) throw new Error('temporary failure');
    return { Batch: { ID: 'batch', State: 'committed' }, RecordsApplied: 1 };
  });
  const input = { filename: 'valid.json', contents_base64: 'AAAA' };
  await flow.preview(input);
  input.contents_base64 = 'modified';
  await assert.rejects(flow.commit(), /temporary failure/);
  assert.equal((await flow.commit()).RecordsApplied, 1);
  assert.deepEqual(calls, [
    ['imports/diff', 'POST', 'AAAA'],
    ['imports/stage', 'POST', 'AAAA'],
    ['imports/batch/commit', 'POST', undefined],
    ['imports/batch/commit', 'POST', undefined],
  ]);
});
