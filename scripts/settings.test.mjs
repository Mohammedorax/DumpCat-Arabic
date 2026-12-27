import {readFileSync} from 'node:fs';
import assert from 'node:assert/strict';

// Exercise the real submit and reset handlers with isolated controls and a fake API.
const source = f => readFileSync(new URL('../web/assets/js/' + f, import.meta.url), 'utf8');
const helpers = 'class Raw' + source('ui.js').split('class Raw')[1].split('/** Delegated')[0];
const page = source('pages/settings.js').replace(/^import .*$/gm, '');
for (const language of ['ar', 'en']) {
  const writes = [], controls = {}, handlers = {};
  let current = {timezone:'UTC', instance_name:'Site', tool_paths:{mysql:'D', pg_ctl:'B', mysqlbinlog:'A', custom:'C'}};
  const tools = [];
  const control = key => controls[key] ??= {
    value:current[key] ?? '', checked:false, classList:{toggle(){}}, addEventListener(){}
  };
  const form = new Proxy({
    querySelector:control,
    querySelectorAll:s => s === '[data-tool]' ? tools : [],
    addEventListener:(event, fn) => { handlers[event] = fn; }
  }, {get:(target, key) => target[key] ?? control(key)});
  const el = {querySelector:s => s === '#set-form' ? form : control(s)};
  let pending;
  const env = {
    language, tr:String, icon:String, document:{documentElement:{lang:language}}, location:{origin:'http://localhost'},
    SECRET_MASK:'***', app:{brand:{}}, setBrand(){}, setLeaveGuard(){}, setTimeout(){}, toast(){},
    validate:() => true, confirmBox:async () => true, busy:(_, fn) => pending = fn(),
    formError:(_, msg) => {if (msg) throw Error(msg);}, toastErr:e => {throw e;},
    get:async path => path === '/settings' ? structuredClone(current) : {client_secret:'***'},
    put:async (path, body) => {
      writes.push([path, structuredClone(body)]);
      if (path === '/settings/sso') return {client_secret:'***'};
      const {tool_path_changes, ...prefs} = body;
      current = {...current, ...prefs};
      for (const [key,value] of Object.entries(tool_path_changes || {})) {
        if (value) current.tool_paths[key] = value;
        else delete current.tool_paths[key];
      }
      return structuredClone(current);
    },
    del:async () => ({})
  };
  const render = Function(...Object.keys(env), (helpers + page + ';return render;').replaceAll('export ', ''))(...Object.values(env));
  Object.defineProperty(el, 'innerHTML', {set(html) {
    for (const [,name,value] of html.matchAll(/name="(work_from|work_until)"[^>]*value="(\d+)"/g)) {
      form[name].value = value;
    }
    for (const [,tool,value] of html.matchAll(/data-tool="([^"]+)" value="([^"]*)"/g)) {
      tools.push({dataset:{tool}, value});
    }
  }});
  await render({el});
  const submit = async () => { handlers.submit({preventDefault(){}}); await pending; return writes.splice(0); };
  form.timezone.value = 'Asia/Aden';
  assert.deepEqual(await submit(), [['/settings', {timezone:'Asia/Aden'}]]);
  form.work_hours.checked = true;
  assert.deepEqual(await submit(), [['/settings', {work_hours:true, work_from:8, work_until:17}]]);
  for (const name of ['mysqlbinlog','mariadb-binlog','pg_basebackup','pg_receivewal','postgres','pg_ctl']) {
    assert.ok(tools.some(i => i.dataset.tool === name), name);
  }
  // Another session updated the PostgreSQL path since this page was loaded.
  current.tool_paths.pg_ctl = 'updated';
  const mysql = tools.find(i => i.dataset.tool === 'mysql');
  mysql.value = '';
  assert.deepEqual(await submit(), [['/settings', {tool_path_changes:{mysql:''}}]]);
  assert.deepEqual(current.tool_paths,{pg_ctl:'updated', mysqlbinlog:'A', custom:'C'});
  mysql.value = ' D ';
  assert.deepEqual(await submit(), [['/settings', {tool_path_changes:{mysql:'D'}}]]);
  assert.equal(current.tool_paths.pg_ctl, 'updated');
  form.sso_button_label.value = 'Sign in';
  assert.deepEqual(await submit(), [['/settings/sso', {button_label:'Sign in'}]]);
  form.sso_client_secret.value = 'replacement';
  assert.deepEqual(await submit(), [['/settings/sso', {client_secret:'replacement'}]]);
  assert.equal(form.sso_client_secret.value, '');
  await el.querySelector('#brand-reset').onclick({currentTarget:{}});
  assert.deepEqual(writes.splice(0), [['/settings', {instance_name:''}]]);
  assert.deepEqual(await submit(), []);
  console.log('PASS settings isolated writes, tool overrides, SSO and brand reset', language);
}
