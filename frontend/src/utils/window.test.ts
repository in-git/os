import test from 'node:test';
import assert from 'node:assert/strict';
import {
  clampWindowRect,
  getSnapRect,
  computeCascadePosition,
  getStoredWindowSize,
  readWindowSizes,
  saveWindowSize,
  TASKBAR_HEIGHT,
} from './window';

const store = new Map<string, string>();
(globalThis as unknown as { localStorage: Storage }).localStorage = {
  getItem: (key: string) => store.get(key) ?? null,
  setItem: (key: string, value: string) => { store.set(key, value); },
  removeItem: (key: string) => { store.delete(key); },
  clear: () => store.clear(),
  key: (index: number) => [...store.keys()][index] ?? null,
  get length() { return store.size; },
};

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

test('window sizes are saved and restored per app', () => {
  store.clear();
  const def = { defaultWidth: 820, defaultHeight: 520, minWidth: 520, minHeight: 320 };
  assert.deepEqual(getStoredWindowSize('terminal', def, 1440, 900), { width: 820, height: 520 });
  saveWindowSize('terminal', { width: 900, height: 480 });
  assert.deepEqual(readWindowSizes(), { terminal: { width: 900, height: 480 } });
  assert.deepEqual(getStoredWindowSize('terminal', def, 1440, 900), { width: 900, height: 480 });
  assert.deepEqual(getStoredWindowSize('settings', def, 1440, 900), { width: 820, height: 520 });
});

test('stored window sizes are clamped and invalid data is ignored', () => {
  store.clear();
  const def = { defaultWidth: 820, defaultHeight: 520, minWidth: 520, minHeight: 320 };
  saveWindowSize('terminal', { width: 3000, height: 2000 });
  assert.deepEqual(getStoredWindowSize('terminal', def, 1440, 900), {
    width: 1440,
    height: 900 - TASKBAR_HEIGHT,
  });
  saveWindowSize('terminal', { width: 100, height: 100 });
  assert.deepEqual(getStoredWindowSize('terminal', def, 1440, 900), { width: 520, height: 320 });
  store.set('os.window.sizes', 'invalid');
  assert.deepEqual(readWindowSizes(), {});
});
