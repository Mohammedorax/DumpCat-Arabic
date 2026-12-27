// Run with Node.js 22.13+ from the source directory. No database or network needed.
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
const [mode, screen] = process.argv.slice(2);
if (!mode) {
  for (const lang of ['default', 'en', 'blocked', 'invalid']) {
    for (const page of ['setup','login']) execFileSync(process.execPath,[process.argv[1],lang,page],{stdio:'inherit'});
  }
  process.exit(0);
}
let saved = mode === 'default' ? null : mode;
const ar = mode !== 'en';
const root = { innerHTML: '', querySelector() { return this; }, addEventListener() {} };
globalThis.document = { documentElement:{}, querySelector:()=>null, getElementById:()=>root, addEventListener(){} };
globalThis.window = {addEventListener(){}};
globalThis.MutationObserver = class { observe(){} };
globalThis.location = {href:'https://example.invalid/?a=1#/jobs',reload(){this.reloaded=true},replace(url){this.href=url}};
globalThis.localStorage = {
  getItem(){ if(mode==='blocked') throw Error();return saved },
  setItem(k,v){assert.equal(k,'dumpcat-language');if(mode==='blocked') throw Error();saved=v}
};
globalThis.fetch = async (url,options) => {
  assert.equal(url,'/api/auth/status');
  assert.equal(options.method,'GET');
  return Response.json({setup_required:screen==='setup', platform:'windows',version:'1.9.0'});
};
const locale = await import('../web/assets/js/locale.js');
assert.equal(locale.tr('scheduled'), ar ? 'مجدول' : 'scheduled');
assert.equal(locale.tr('Search by job, server, directory...'), ar ? 'ابحث بالمهمة أو الخادم أو المجلد…' : 'Search by job, server, directory...');
assert.equal(locale.language,ar?'ar':'en');
assert.equal(document.documentElement.dir, ar?'rtl':'ltr');
await import('../web/assets/js/app.js');
await new Promise(resolve=>setImmediate(resolve));
const markup=root.innerHTML;
assert.ok(markup.includes(ar?'English':'العربية'));
assert.ok(markup.includes(screen==='setup'?(ar?'الإعداد الأولي':'Initial setup'):(ar?'تسجيل الدخول':'Sign in')));
assert.ok(markup.includes('name="password"'));
if(screen==='setup') assert.ok(markup.includes('dumpcat.exe" setup-token'));
const ui=await import('../web/assets/js/ui.js');
assert.ok(String(ui.statusBadge('success')).includes(ar?'نجاح':'Success'));
assert.equal(String(ui.html`<b>${'Backup <test>'}</b>`),'<b>Backup &lt;test&gt;</b>');
const dir=new URL('../web/assets/js/pages/', import.meta.url);
for(const page of readdirSync(dir)) {
  const mod=await import(new URL(page,dir));
  if (page === 'updates.js') { assert.equal(typeof mod.mountUpdates,'function'); continue; }
  assert.ok(mod.title,page);
  if(ar && page!=='wireguard.js')assert.match(mod.title,/\p{Script=Arabic}/u,page);
}
locale.changeLanguage(ar?'en':'ar');
assert.equal(locale.getLanguage(),ar?'en':'ar');
assert.ok(location.href.endsWith('#/jobs'));
assert.ok(location.href.includes('a=1'));



const api = await import('../web/assets/js/api.js');
api.setCsrf('mock-csrf');
for (const [path,payload] of [
  ['/jobs/7/run',{type:'full'}],
  ['/jobs/7/run',{type:'differential'}],
  ['/runs/42/restore-check',{target_server_id:8}],
  ['/runs/42/restore',{target_server_id:8,drop_existing:true,confirm:'RESTORE'}],
  ['/pitr/plan',{run_id:42,target:{type:'time',time:'2026-01-01T00:00:00Z'}}]
]) {
  let captured;
  globalThis.fetch = async (url,opts) => { captured={url,opts};return Response.json({id:42}); };
  assert.deepEqual(await api.post(path,payload),{id:42});
  assert.equal(captured.url,'/api'+path);
  assert.equal(captured.opts.method,'POST');
  assert.equal(captured.opts.headers['X-CSRF-Token'],'mock-csrf');
  assert.deepEqual(JSON.parse(captured.opts.body),payload);
}
globalThis.fetch = async () => Response.json({error:'denied'},{status:403});
await assert.rejects(api.post('/runs/42/restore',{}),e=>e.status===403 && e.message==='denied');

console.log('PASS',mode,screen,'and simulated requests');
