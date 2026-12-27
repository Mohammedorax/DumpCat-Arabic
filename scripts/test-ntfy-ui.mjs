// Run with Playwright and Chromium installed. All HTTP requests are intercepted.
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
const { chromium } = createRequire(import.meta.url)('playwright');
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
try {
  const page = await browser.newPage({ viewport: { width: 1050, height: 830 } });
  page.setDefaultTimeout(4000);
  const errors = [];
  page.on('pageerror', e => errors.push(e.message));
  let saved, test, pairs = 0;
  const topic = 'oraxbak-' + 'a'.repeat(32);
  const mask = '__SECRET_UNCHANGED__';
  const types = [{ type: 'ntfy', label: 'ntfy', description: 'هاتف', fields: [
    { key: 'topic', type: 'password', secret: true },
    ...['backup_failed', 'backup_success', 'daily_ar'].map((key, i) => ({
      key, label: key, type: 'select', default: i ? '0' : '5',
      options: Array.from({length: 6}, (_, n) => ({ value: String(n), label: String(n) }))
    }))
  ] }, { type: 'email', label: 'Email', fields: [] }];
  await page.route('**/*', async route => {
    const req = route.request(), url = new URL(req.url()), path = url.pathname;
    if (url.origin !== 'http://localhost') { errors.push('unexpected network'); return route.abort(); }
    if (path === '/') return route.fulfill({contentType: 'text/html', body:
      '<link rel="stylesheet" href="/assets/app.css"><main></main><div id="toasts"></div><script type="module">import {render} from "/assets/js/pages/notifications.js";render({el:document.querySelector("main")})</script>'});
    if (path.startsWith('/assets/') && /\.(css|js)$/.test(path)) {
      return route.fulfill({contentType: path.endsWith('.css') ? 'text/css' : 'text/javascript', body: await readFile('web' + path)});
    }
    if (path === '/api/notify-types') return route.fulfill({json: types});
    if (path === '/api/notifications' && req.method() === 'GET') return route.fulfill({json: saved ? [saved] : []});
    if (path === '/api/notifications/ntfy-pair') {
      pairs++;
      return route.fulfill({json:{topic, qr:'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII='}});
    }
    if (path === '/api/notifications/test') {
      test = req.postDataJSON();
      return route.fulfill({json: {ok:true}});
    }
    if (path === '/api/notifications' || path === '/api/notifications/7') {
      saved = req.postDataJSON();
      assert.equal(saved.config.topic, saved.id ? mask : topic);
      saved.id = 7;
      saved.config.topic = mask;
      return route.fulfill({json:saved});
    }
    return route.abort();
  });
  await page.goto('http://localhost/');
  const el = s => page.locator(s);
  await el('#add').click();
  await el('#ntfy-qr img').waitFor();
  assert.equal(pairs, 1);
  assert.equal(await el('html').getAttribute('dir'), 'rtl');
  assert.equal(await el('[name=backup_failed]').inputValue(), '5');
  await page.locator("form > details").evaluateAll(groups => groups.forEach(group => group.open = true));
  await el('[name=backup_failed]').selectOption('0');
  await el('[name=backup_success]').selectOption('2');
  await el('[name=daily_ar]').selectOption('3');
  await el('#test').click();
  await el('#test:enabled').waitFor();
  assert.equal(test.config.topic, topic);
  assert.equal(test.config.backup_failed, '0');
  assert.equal(test.config.backup_success, '2');
  await el('#save').click();
  await el('[data-edit="7"]').click();
  assert.equal(pairs, 1);
  assert.equal(await el('[name=daily_ar]').inputValue(), '3');
  assert.equal(await el('#ntfy-qr img').count(), 0);
  await el('#ntfy-show').click();
  await el('#ntfy-qr img').waitFor();
  assert.equal(pairs, 2);
  await el('#save').click();
  await el('[data-edit="7"]').waitFor();
  await el('#more-channels').click();
  await el('[data-type="email"]').click();
  await el('[name=__fail]').waitFor();
  assert.deepEqual(errors, []);
  console.log('PASS default ntfy, RTL, QR creation and redisplay, priorities, test, masked edits, alternate channels');
} finally {
  await browser.close();
}
