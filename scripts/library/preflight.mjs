#!/usr/bin/env node
import { createHash } from 'node:crypto';
import { execFile } from 'node:child_process';
import { constants, createWriteStream } from 'node:fs';
import { lstat, mkdtemp, open, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { Transform } from 'node:stream';
import { pipeline } from 'node:stream/promises';
import { promisify } from 'node:util';

const exec = promisify(execFile);
const maxBytes = 100_000_000;
const maxPages = 80;
const run = (file, args) => exec(file, args, { timeout: 10_000, maxBuffer: 1_000_000 });

export function pageFindings(text, page) {
  const result = [];
  const add = (code) => result.push({ code, page });
  if (/(?:Q\s*Q|微信|WeChat|手机号|联系电话)\s*[:：]?\s*[0-9][\d\s-]{4,17}|[\w.+-]+@[\w.-]+\.[a-z]{2,}|(?:^|\D)1[3-9]\d{9}(?:$|\D)/i.test(text)) add('contact');
  if (/(?:学号|考生号|身份证号)\s*[:：]?\s*\d{5,18}X?|(?:身份证号|证件号码)\s*[:：]?\s*\d{17}[0-9X]/i.test(text)) add('personal_data');
  if (/付费专享|仅供付费|禁止转载|严禁外传|禁止外传|仅供内部|会员专享|禁止分发|not for redistribution/i.test(text)) add('distribution_restriction');
  return result;
}

export function paginationFindings(texts) {
  const pairs = texts.flatMap(text => [
    ...text.matchAll(/第\s*(\d{1,3})\s*[页頁]\s*[，,、/／|\-]?\s*[共总]\s*(\d{1,3})\s*[页頁]/g),
    ...text.matchAll(/\bpage\s*(\d{1,3})\s*of\s*(\d{1,3})\b/gi),
  ]).map(m => [Number(m[1]), Number(m[2])]);
  const expected = new Set(pairs.map(p => p[1]));
  const pages = new Set(pairs.map(p => p[0]));
  if (expected.size !== 1) return [{ code: 'pagination_unclear' }];
  const total = [...expected][0];
  if (total < 1 || [...pages].some(page => page < 1 || page > total)) return [{ code: 'pagination_unclear' }];
  if (pages.size === total) return [];
  return total > texts.length
    ? [{ code: 'missing_pages', expected: total }]
    : [{ code: 'pagination_unclear' }];
}

async function detectQR(path) {
  try {
    await run('zbarimg', ['--quiet', '--raw', path]);
    return 'qr_code';
  } catch (error) {
    // zbarimg documents exit 4 for no symbols; timeouts and missing tools are unknown.
    return error.code === 4 && !error.killed ? null : 'qr_unchecked';
  }
}

async function scan(input) {
  const stat = await lstat(input);
  if (!stat.isFile() || stat.size < 1 || stat.size > maxBytes) throw new Error('invalid file');
  const dir = await mkdtemp(join(tmpdir(), 'henukit-private-scan-'));
  try {
    const path = join(dir, 'input.pdf');
    const source = await open(input, constants.O_RDONLY | constants.O_NOFOLLOW);
    const hash = createHash('sha256');
    let size = 0;
    try {
      if (!(await source.stat()).isFile()) throw new Error('invalid file');
      await pipeline(
        source.createReadStream({ autoClose: false }),
        new Transform({
          transform(chunk, _, callback) {
            size += chunk.length;
            if (size > maxBytes) return callback(new Error('file too large'));
            hash.update(chunk);
            return callback(null, chunk);
          },
        }),
        createWriteStream(path, { flags: 'wx', mode: 0o600 }),
      );
    } finally { await source.close(); }
    if (size !== stat.size) throw new Error('file changed during read');
    return await scanPinned(path, dir, { sha256: hash.digest('hex'), byte_size: size, pages: 0, findings: [] });
  } finally { await rm(dir, { recursive: true, force: true }); }
}

async function scanPinned(path, dir, item) {
  const input = await open(path, 'r');
  const magic = Buffer.alloc(5);
  try { await input.read(magic, 0, 5, 0); } finally { await input.close(); }
  const add = (code, page, expected) => {
    if (item.findings.some(r => r.code === code && r.page === page)) return;
    item.findings.push({ code, ...(page ? { page } : {}), ...(expected ? { expected } : {}) });
  };
  if (magic.toString() !== '%PDF-') {
    add('unsupported_format');
    return item;
  }
  let report;
  try { ({ stdout: report } = await run('pdfinfo', [path])); }
  catch { add('parse_failed'); return item; }
  if (/^Encrypted:\s+yes/im.test(report)) { add('encrypted'); return item; }
  const pages = Number(/^Pages:\s+(\d+)/im.exec(report)?.[1]);
  if (!Number.isInteger(pages) || pages < 1 || pages > maxPages) { add('scan_limit'); return item; }
  item.pages = pages;
  const texts = [];
  const imageHashes = new Set();
  let qrAvailable = true;
  for (let page = 1; page <= pages; page++) {
    const range = ['-f', String(page), '-l', String(page)];
    const base = join(dir, 'page');
    let text = '';
    try { text = (await run('pdftotext', [...range, '-layout', path, '-'])).stdout; }
    catch { add('text_unchecked', page); }
    let ocr = '';
    try {
      await run('pdftoppm', [...range, '-singlefile', '-scale-to', '2000', '-png', path, base]);
      const picture = base + '.png';
      const imageKey = createHash('sha256').update(await readFile(picture)).digest('hex');
      if (imageHashes.has(imageKey)) add('duplicate_page', page);
      imageHashes.add(imageKey);
      if (qrAvailable) {
        const found = await detectQR(picture);
        if (found === 'qr_unchecked') { qrAvailable = false; add(found); }
        else if (found) add(found, page);
      }
      try { ocr = (await run('tesseract', [picture, 'stdout', '-l', 'chi_sim+eng', '--psm', '11'])).stdout; }
      catch { add('ocr_unchecked', page); }
      if (ocr.replace(/[^\p{L}\p{N}]/gu, '').length < 12) add('ocr_unclear', page);
    } catch { add('image_unchecked', page); }
    texts.push(text + '\n' + ocr);
    for (const hit of pageFindings(text + '\n' + ocr, page)) add(hit.code, page);
  }
  for (const hit of paginationFindings(texts)) add(hit.code, undefined, hit.expected);
  return item;
}

async function main(argv) {
  if (!argv.length || argv.length > 50) throw new Error('expected 1-50 files');
  // Utilities use argv (no shell), short per-process timeouts and bounded output.
  // Stdout contains codes, counts and digests only; never source text or tool stderr.
  const files = new Map();
  for (const arg of argv) {
    const scanned = await scan(resolve(arg));
    files.set(scanned.sha256, scanned);
  }
  process.stdout.write(JSON.stringify({ schema_version: 1, files: [...files.values()] }) + '\n');
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  main(process.argv.slice(2)).catch(() => {
    process.stderr.write('预审失败。请确认传入 1–50 份本地普通文件，每份不超过 100 MB。\n');
    process.exitCode = 1;
  });
}
