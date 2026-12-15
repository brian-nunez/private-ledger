import assert from 'node:assert/strict';
import test from 'node:test';
import { historyPoints, relativeWidths } from '../static/chart-geometry.js';

test('empty and zero chart series produce no invalid widths', () => {
  assert.deepEqual(relativeWidths([]), []);
  assert.deepEqual(relativeWidths([undefined, 0, 0]), [0, 0, 0]);
  assert.deepEqual(relativeWidths([0, -20, 10]), [0, 100, 50]);
});

test('history scales negative, flat, single and long series within a fixed plot', () => {
  assert.deepEqual(historyPoints([]), []);
  assert.deepEqual(historyPoints([0]), [{ x: 300, y: 90 }]);
  assert.deepEqual(historyPoints([-1, -1]).map(p => p.y), [90, 90]);
  const points = historyPoints(Array.from({ length: 101 }, (_, i) => i - 50));
  assert.deepEqual(points[0], { x: 0, y: 170 });
  assert.deepEqual(points[50], { x: 300, y: 90 });
  assert.deepEqual(points[100], { x: 600, y: 10 });
});
