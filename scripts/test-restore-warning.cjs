// Run with Node, playwright-core and Chrome. Requests stay inside the fixture.
const { chromium } = require('playwright-core');
const path = require('node:path');
const fs = require('node:fs');
const assert = require('node:assert/strict');

async function check(browser, count, rate) {
  const page = await browser.newPage();
  const databases = Array.from({ length: count }, (_, i) => ({
    name: i === 0 ? 'قاعدة "تجربة" [1]' : 'db' + i, size_bytes: 120
  }));
  const responses = {
    '/auth/status': { authenticated: true, version: '1', platform: 'windows', user: { role: 'admin', username: 'test', id: 1 } },
    '/runs/1': { run: { id: 1, method: 'mysqldump', status: 'success', server_id: 1, files: [],
      locations: [{ id: 1, status: 'ok', storage_name: 'Test' }], databases, meta: {} } },
    '/servers': [{ id: 1, name: 'Test', engine: 'mysql' }],
    '/engines': [{ engine: 'mysql', methods: [{ id: 'mysqldump' }], restore_options: [] }],
    '/runs/1/restore-check': { ok: true, existing: databases.map(x => x.name), warnings: [], suggest: {}, same_server: true }
  };
  const web = path.resolve('web');
  let submitted = false;
  await page.route('**/*', route => {
    const { hostname, pathname } = new URL(route.request().url());
    if (hostname !== 'localhost') return route.abort();
    if (pathname === '/api/runs/1/restore') submitted = true;
    if (pathname.startsWith('/api/')) return route.fulfill({ json: responses[pathname.slice(4)] || [] });
    const file = path.resolve(web, pathname === '/' ? 'index.html' : pathname.slice(1));
    return file.startsWith(web + path.sep) && fs.existsSync(file)
      ? route.fulfill({ path: file }) : route.fulfill({ status: 404 });
  });
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('Emulation.setCPUThrottlingRate', { rate });
  await page.goto('http://localhost/?lang=ar#/runs/1/restore');
  await page.waitForSelector('#overwrite-warn .banner-danger');
  const median = await page.evaluate(() => {
    const inputs = [...document.querySelectorAll('[data-rename]')];
    const boxes = [...document.querySelectorAll('input[name=db]')];
    const warning = () => document.querySelector('#overwrite-warn code')?.textContent || '';
    const times = [];
    for (let i = 0; i < 7; i++) {
      inputs[0].value = i % 2 ? inputs[0].dataset.rename : 'new';
      const start = performance.now();
      inputs[0].dispatchEvent(new Event('input', { bubbles: true }));
      times.push(performance.now() - start);
      const expected = inputs.slice(i % 2 ? 0 : 1).map(x => x.dataset.rename);
      if (warning() !== expected.join(', ')) throw Error('Incorrect overwrite warning');
    }
    boxes[1].click();
    if (!inputs[1].disabled || warning().split(', ').includes('db1')) throw Error('Deselection');
    document.querySelector('#suffix').click();
    if (warning()) throw Error('Suffix');
    document.querySelector('#nosuffix').click();
    if (!warning().includes(inputs[0].dataset.rename)) throw Error('Reset');
    document.querySelector('#rs-form').requestSubmit();
    return times.sort((a, b) => a - b)[3];
  });
  await page.waitForSelector('#cf-type');
  assert(await page.locator('#cf-ok').isDisabled());
  assert(!submitted);
  console.log({ count, rate, median });
  await page.close();
}

(async () => {
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    for (const [n, rate] of [[1000, 1], [1000, 4], [20, 1]]) await check(browser, n, rate);
  } finally {
    await browser.close();
  }
})();
