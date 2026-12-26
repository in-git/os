import test from 'node:test';
import assert from 'node:assert/strict';
import {
  formatBytes,
  validateEntryName,
  validateOctalMode,
  sortEntries,
  detectLanguage,
} from './file';
import type { FileEntry } from '../api/types';

function makeEntry(partial: Partial<FileEntry> & { name: string }): FileEntry {
  return {
    path: `/${partial.name}`,
    type: 'file',
    size: 0,
    modifiedAt: '2026-12-01T10:00:00.000Z',
    createdAt: '2026-12-01T10:00:00.000Z',
    mode: '644',
    owner: 'dev',
    group: 'dev',
    ext: '',
    ...partial,
  };
}

test('formatBytes scales units cleanly', () => {
  assert.equal(formatBytes(0), '0 B');
  assert.equal(formatBytes(512), '512 B');
  assert.equal(formatBytes(1536), '1.5 KB');
  assert.equal(formatBytes(1024 * 1024 * 12), '12 MB');
});

test('validateEntryName rejects empty, slashes, and reserved dots', () => {
  assert.ok(validateEntryName(''));
  assert.ok(validateEntryName('..'));
  assert.ok(validateEntryName('a/b'));
  assert.ok(validateEntryName('a\\b'));
  assert.equal(validateEntryName('server.ts'), null);
});

test('validateOctalMode enforces 3-4 octal digits', () => {
  assert.equal(validateOctalMode('755'), null);
  assert.equal(validateOctalMode('0644'), null);
  assert.ok(validateOctalMode('888'));
  assert.ok(validateOctalMode('64'));
});

test('sortEntries keeps directories above files', () => {
  const list = [
    makeEntry({ name: 'zeta.ts', type: 'file', size: 100 }),
    makeEntry({ name: 'alpha', type: 'directory' }),
    makeEntry({ name: 'beta.ts', type: 'file', size: 300 }),
  ];
  const byName = sortEntries(list, 'name', 'asc');
  assert.deepEqual(
    byName.map((x) => x.name),
    ['alpha', 'beta.ts', 'zeta.ts']
  );

  const bySizeDesc = sortEntries(list, 'size', 'desc');
  assert.deepEqual(
    bySizeDesc.map((x) => x.name),
    ['alpha', 'beta.ts', 'zeta.ts']
  );
});

test('detectLanguage resolves common source extensions', () => {
  assert.equal(detectLanguage('index.tsx'), 'typescript');
  assert.equal(detectLanguage('app.py'), 'python');
  assert.equal(detectLanguage('config.yaml'), 'yaml');
  assert.equal(detectLanguage('default.conf'), 'plain');
});
