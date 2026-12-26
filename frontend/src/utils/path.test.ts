import test from 'node:test';
import assert from 'node:assert/strict';
import {
  normalizePath,
  joinPath,
  getParentPath,
  getBaseName,
  getExtName,
  getBreadcrumbs,
} from './path';

test('normalizePath collapses slashes and dot segments', () => {
  assert.equal(normalizePath('/home//dev/./projects/../scripts/'), '/home/dev/scripts');
  assert.equal(normalizePath('../../etc'), '/etc');
  assert.equal(normalizePath(''), '/');
  assert.equal(normalizePath('/'), '/');
});

test('joinPath combines base and relative or absolute segments', () => {
  assert.equal(joinPath('/home/dev', 'projects'), '/home/dev/projects');
  assert.equal(joinPath('/', 'etc'), '/etc');
  assert.equal(joinPath('/home/dev', '/var/log'), '/var/log');
});

test('getParentPath and getBaseName handle root and nested paths', () => {
  assert.equal(getParentPath('/home/dev/app.ts'), '/home/dev');
  assert.equal(getParentPath('/etc'), '/');
  assert.equal(getParentPath('/'), '/');
  assert.equal(getBaseName('/home/dev/app.ts'), 'app.ts');
  assert.equal(getBaseName('/'), '/');
});

test('getExtName ignores leading dotfiles', () => {
  assert.equal(getExtName('.gitignore'), '');
  assert.equal(getExtName('server.TS'), '.ts');
  assert.equal(getExtName('/home/dev/archive.tar.gz'), '.gz');
});

test('getBreadcrumbs emits ordered root-to-target segments', () => {
  assert.deepEqual(getBreadcrumbs('/home/dev/projects'), [
    { label: '/', path: '/' },
    { label: 'home', path: '/home' },
    { label: 'dev', path: '/home/dev' },
    { label: 'projects', path: '/home/dev/projects' },
  ]);
  assert.deepEqual(getBreadcrumbs('/'), [{ label: '/', path: '/' }]);
});
