import assert from 'node:assert/strict';
import test from 'node:test';
import { relativeWidths } from '../static/chart-geometry.js';

test('empty and zero chart series produce no invalid widths', () => {
  assert.deepEqual(relativeWidths([]), []);
  assert.deepEqual(relativeWidths([undefined, 0, 0]), [0, 0, 0]);
  assert.deepEqual(relativeWidths([0, -20, 10]), [0, 100, 50]);
});
