import assert from 'node:assert/strict';
import test from 'node:test';
import { createPrivacy } from '../static/privacy.js';

function moneyNode() {
  const attributes = new Map();
  return { textContent: '', attributes, setAttribute(name, value) { attributes.set(name, value); } };
}

test('money text is masked and the preference survives a reload', () => {
  const prefs = new Map();
  const storage = { getItem: key => prefs.get(key), setItem: (key, value) => prefs.set(key, value) };
  const first = moneyNode();
  const privacy = createPrivacy(storage, () => [first]);
  privacy.display(first, '$1,234.56');
  assert.equal(first.textContent, '$1,234.56');

  privacy.set(true);
  assert.equal(first.textContent, '•••••');
  assert.deepEqual([...first.attributes], [['data-money', '']]);
  assert.deepEqual([...prefs.values()], ['true']);

  const second = moneyNode();
  const reloaded = createPrivacy(storage, () => [second]);
  reloaded.display(second, '$9.00');
  assert.equal(second.textContent, '•••••');
  reloaded.set(false);
  assert.equal(second.textContent, '$9.00');
});

test('privacy still works when local storage is unavailable', () => {
  const node = moneyNode();
  const unavailable = () => { throw new Error('storage disabled'); };
  const privacy = createPrivacy({ getItem: unavailable, setItem: unavailable }, () => [node]);
  privacy.set(true);
  privacy.display(node, '$7.00');
  assert.equal(node.textContent, '•••••');
});
