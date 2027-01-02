import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { pathToFileURL } from 'node:url';
import { resolve } from 'node:path';

// Run with Node.js 22.13+. Pass --bench [source root] to time a checkout.
const [, , mode, root = '.'] = process.argv;
if (!mode || mode === '--bench') {
  for (const lang of ['ar', 'en']) {
    execFileSync(process.execPath, [process.argv[1], lang, root, mode || 'test'], { stdio: 'inherit' });
  }
  process.exit(0);
}

globalThis.location = { href: 'https://example.invalid/?lang=' + mode };
globalThis.document = { documentElement: {}, addEventListener() {} };
const { fmtAgo } = await import(pathToFileURL(resolve(root, 'web/assets/js/ui.js')));
const now = Date.UTC(2026, 0, 2);
if (process.argv[4] === '--bench') {
  const values = Array.from({ length: 1000 }, (_, i) => new Date(now - i * 60000).toISOString());
  const samples = [];
  let length = 0;
  for (let run = 0; run < 12; run++) {
    const start = performance.now();
    for (const date of values) length += fmtAgo(date).length;
    if (run) samples.push(performance.now() - start);
  }
  console.log(mode, '1000 labels, median ms', samples.sort((a, b) => a - b)[5].toFixed(3), 'checksum', length);
  process.exit(0);
}

Date.now = () => now;
const Original = Intl.RelativeTimeFormat;
let created = 0;
Intl.RelativeTimeFormat = class extends Original {
  constructor(...args) { super(...args); created++; }
};
for (const invalid of [null, '', 'invalid', '1970-01-01']) assert.equal(fmtAgo(invalid), '—');
const at = seconds => new Date(now - seconds * 1000).toISOString();
if (mode === 'ar') {
  assert.equal(fmtAgo(at(44)), 'الآن');
  assert.equal(fmtAgo(at(-44)), 'خلال ثوانٍ');
  assert.equal(created, 0);
  const reference = new Original('ar');
  for (const sign of [-1, 1]) {
    for (const [seconds, unit, divisor] of [
      [45, 'minute', 60], [90, 'minute', 60], [3599, 'minute', 60],
      [3600, 'hour', 3600], [86399, 'hour', 3600],
      [86400, 'day', 86400], [864000, 'day', 86400],
    ]) {
      assert.equal(fmtAgo(at(seconds * sign)), reference.format(Math.round(-sign * seconds / divisor), unit));
    }
  }
  const date = at(60);
  Date.now = () => now + 60000;
  assert.equal(fmtAgo(date), reference.format(-2, 'minute'));
} else {
  assert.equal(fmtAgo(at(44)), 'just now');
  assert.equal(fmtAgo(at(60)), '1 min ago');
  assert.equal(fmtAgo(at(-7200)), 'in 2 h');
  assert.equal(fmtAgo(at(86400)), '1 day ago');
}
assert.equal(created, mode === 'ar' ? 1 : 0);
