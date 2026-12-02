import test from 'node:test';
import assert from 'node:assert/strict';
import { pageFindings, paginationFindings } from './preflight.mjs';

test('reports evidence locations without retaining contact values or snippets', () => {
  const evidence = pageFindings('第三方资料 QQ: 1000000321。付费专享。', 2);
  assert.deepEqual(evidence, [{ code: 'contact', page: 2 }, { code: 'distribution_restriction', page: 2 }]);
  assert.doesNotMatch(JSON.stringify(evidence), /1000000321|第三方资料/);
});

test('a three-page scan that announces four pages never appears complete', () => {
  assert.deepEqual(paginationFindings(['第 1 页 共 4 页', '第 2 页 共 4 页', '第 3 页 共 4 页']), [
    { code: 'missing_pages', expected: 4 },
  ]);
});

test('accepts a combined scan of two numbered sheets and refuses ambiguous numbering', () => {
  assert.deepEqual(paginationFindings(['第1页 共3页\n第2页 共3页', '第3页 共3页']), []);
  assert.deepEqual(paginationFindings(['第 1 页 共 3 页', '第 2 页 共 4 页']), [{ code: 'pagination_unclear' }]);
  assert.deepEqual(paginationFindings(['没有页码']), [{ code: 'pagination_unclear' }]);
});

test('separates actual sensitive fields from blank exam labels', () => {
  assert.deepEqual(pageFindings('专业：____  学号：___  姓名：____', 1), []);
  assert.deepEqual(pageFindings('学号：123456789012', 1), [{ code: 'personal_data', page: 1 }]);
});

test('an unreadable footer is not evidence that a scan is missing pages', () => {
  assert.deepEqual(paginationFindings(['第 1 页 共 3 页', '', '第 3 页 共 3 页']), [{ code: 'pagination_unclear' }]);
});
