import assert from 'node:assert/strict';
import test from 'node:test';
import { api } from '../static/api.js';

test('API client returns the same-origin data envelope', async context => {
  context.mock.method(globalThis, 'fetch', async (path, options) => {
    assert.equal(path, '/api/v1/vault/integrity');
    assert.equal(options.headers.Accept, 'application/json');
    return { ok: true, json: async () => ({ ok: true, data: { Healthy: false } }) };
  });
  assert.deepEqual(await api('vault/integrity'), { Healthy: false });
});

test('API client exposes failure messages', async context => {
  context.mock.method(globalThis, 'fetch', async () => ({
    ok: false,
    status: 500,
    json: async () => ({ error: { message: 'vault read failed' } }),
  }));
  await assert.rejects(api('vault/integrity'), /vault read failed/);
});
