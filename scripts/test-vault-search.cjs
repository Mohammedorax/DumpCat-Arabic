// Run from the repository root with Chrome and playwright-core.
const { chromium } = require('playwright-core');
const fs = require('node:fs');
const path = require('node:path');
async function measure(browser, root, n, rate) {
  const page = await browser.newPage();
  const web = path.resolve(root, 'web');
  const files = Array.from({ length: n }, (_, i) => 'بيانات/Branch-' + (i % 10) + '/' +
    (i % 100 === 42 ? 'Invoice-' : 'Record-') + String(i).padStart(6, '0') + '.txt');
  let loads = 0;
  await page.route('**/*', route => {
    const u = new URL(route.request().url());
    if (u.hostname !== 'localhost') return route.abort();
    if (u.pathname === '/api/auth/status') return route.fulfill({ json: {
      authenticated: true, version: '1', platform: 'windows', user: { role: 'admin', username: 'test', id: 1 }
    } });
    if (u.pathname === '/api/vault') {
      if (route.request().method() === 'GET') return route.fulfill({ json: {
        archives: [{id: 'demo', name: 'Demo', file: 'test.zip', size: 1000}]
      } });
      if (route.request().postDataJSON().action !== 'list') return route.abort();
      return route.fulfill({ json: { files: ++loads === 1 ? files : ['new/Invoice-000042.txt'] } });
    }
    if (u.pathname.startsWith('/api/')) return route.fulfill({ json: [] });
    const f = path.resolve(web, u.pathname === '/' ? 'index.html' : u.pathname.slice(1));
    return f.startsWith(web + path.sep) && fs.existsSync(f) ? route.fulfill({path:f}) : route.abort();
  });
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('Emulation.setCPUThrottlingRate', { rate });
  await page.goto('http://localhost/?lang=ar#/vault/archives');
  await page.click('[data-action=restore]');
  await page.check('[name=partial]');
  await page.click('[data-load]');
  await page.waitForSelector('[name=entry]');
  const timings = await page.evaluate(files => {
    const input = document.querySelector('[name=search]');
    const edit = q => {
      input.value = q;
      const start = performance.now();
      input.dispatchEvent(new Event('input', { bubbles: true }));
      return performance.now() - start;
    };
    const check = q => {
      edit(q);
      const expected = files.filter(f => f.toLowerCase().includes(q.toLowerCase()));
      const shown = [...document.querySelectorAll('[name=entry]')].map(x => x.value);
      if (JSON.stringify(expected.slice(0,50)) !== JSON.stringify(shown)) throw Error(q);
    };
    document.querySelector('[name=entry]').click();
    const times = [];
    for (let trial = 0; trial < 3; trial++) {
      edit('');
      const query = 'Invoice-000042';
      let ms = 0;
      for (let i = 1; i <= query.length; i++) ms += edit(query.slice(0,i));
      times.push(ms);
    }
    for (const q of ['Invoice-00','RECORD','بيانات','missing','MissingX','', 'Invoice-000042']) check(q);
    edit('');
    if (!document.querySelector('[name=entry]').checked) throw Error('selection lost');
    if (files.length > 50) {
      document.querySelector('[data-next]').click();
      if (document.querySelector('[name=entry]').value !== files[50]) throw Error('pagination');
      check('RECORD-');
    }
    edit('Invoice-000042');
    const broad = [];
    for (let trial = 0; trial < 3; trial++) {
      edit('');
      broad.push(edit('b'));
    }
    edit('invoice-000042');
    return { times, broad };
  }, files);
  await page.click('[data-load]');
  await page.waitForFunction(() => document.querySelector('[name=entry]')?.value === 'new/Invoice-000042.txt');
  console.log(root,n,rate,timings);
  await page.close();
}
(async () => {
  const b = await chromium.launch({channel:'chrome',headless:true});
  try {
    console.log(b.version());
    const { COUNT = '100000', RATE = '1' } = process.env;
    for (const root of process.argv.slice(2)) await measure(b,root,Number(COUNT),Number(RATE));
  } finally { await b.close(); }
})();
