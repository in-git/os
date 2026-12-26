import test from 'node:test';
import assert from 'node:assert/strict';
import { clampWindowRect, getSnapRect, computeCascadePosition, TASKBAR_HEIGHT } from './window';

test('clampWindowRect keeps windows inside usable viewport above taskbar', () => {
  const clamped = clampWindowRect({ x: -100, y: 900, width: 1800, height: 1000 }, 1440, 900, 480, 320);
  assert.equal(clamped.x, 0);
  assert.equal(clamped.y, 0);
  assert.equal(clamped.width, 1440);
  assert.equal(clamped.height, 900 - TASKBAR_HEIGHT);
});

test('getSnapRect computes maximized, left, and right regions', () => {
  assert.deepEqual(getSnapRect('maximized', 1440, 900), {
    x: 0,
    y: 0,
    width: 1440,
    height: 852,
  });
  assert.deepEqual(getSnapRect('left', 1440, 900), {
    x: 0,
    y: 0,
    width: 720,
    height: 852,
  });
  assert.deepEqual(getSnapRect('right', 1440, 900), {
    x: 720,
    y: 0,
    width: 720,
    height: 852,
  });
});

test('computeCascadePosition offsets repeated windows safely', () => {
  const a = computeCascadePosition(0, 960, 620, 1440, 900);
  const b = computeCascadePosition(1, 960, 620, 1440, 900);
  assert.equal(b.x - a.x, 28);
  assert.equal(b.y - a.y, 28);
});
