import {readFileSync} from 'node:fs';
import assert from 'node:assert/strict';
import {preferences,readProfile,healthCounts} from '../web/assets/js/recovery.js';
const state={timezone:'Asia/Aden',max_concurrent:2,engine_cpu:30,busy_percent:85,work_hours:false,work_from:8,work_until:17,work_up:0,work_down:100,
  freshness_alerts:true,stale_grace_minutes:15,digest_weekday:2,digest_hour:8,binlog_lag_minutes:10};
const p=preferences({...state,tool_paths:{zip:'X'},password:'Y',base_url:'Z',pair_worker:'internal'});
assert.deepEqual(p.values,state);
p.values.require_2fa_admins=false;
p.values.update_url='ignored';
assert.deepEqual(readProfile(JSON.stringify(p)),state);
assert.throws(()=>readProfile('{}'));
assert.throws(()=>preferences({...state,work_up:'50'}));
assert.deepEqual(healthCounts([{coverage:[{verification:'ok',tested_current:true},{missing:true},{verification:'partial'}]}]),
  {checked:1,restored:1,count:3,attention:2});
console.log('PASS recovery preferences, rejected invalid data and coverage indicators');

// Render both languages with the production escaping helpers, without network or a browser.
const source=f=>readFileSync(new URL('../web/assets/js/'+f,import.meta.url),'utf8');
const helpers=source('ui.js').split('class Raw')[1].split('/** Delegated')[0];
const page=source('pages/recovery.js').replace(/^import .*$/gm,'');
for(const language of ['ar','en']){
  const elements={}, requests=[], cleanups=[];
  const scan={dataset:{scan:'21'}};
  const el={querySelector:s=>elements[s]??={},querySelectorAll:()=>[scan]};
  const ctx={el,alive:()=>true,cleanup:fn=>cleanups.push(fn)};
  const get=async path=>{
    requests.push(path);
    if(path==='/dashboard')return {jobs:[],maintenance_until:0,capacity:[]};
    if(path==='/storages')return [{id:21,name:'<Disk>',type:'local'}];
    if(path==='/drills')return [{drill:{name:'Local test',enabled:true,schedule:'@daily'},same_server:true}];
    throw Error(path);
  };
  const post=async(path,body)=>{
    requests.push(path);
    if(path==='/settings/maintenance')return {until:body.minutes?Date.now()/1000+60:0};
    if(path==='/storages/21/import')return {imported:1,linked:0,skipped:1,errors:['<missing>']};
    throw Error(path);
  };
  const build=admin=>Function('language','isAdmin','get','post','healthCounts','fmtDate','fmtBytes','icon','toastErr',
    ('class Raw'+helpers+page+';return render;').replaceAll('export ','')
  )(language,()=>admin,get,post,healthCounts,String,String,String,e=>{throw e});
  await build(false)(ctx);
  assert.equal(requests.length,0);
  await build(true)(ctx);
  assert.ok(el.innerHTML.includes(language==='ar'?'جاهزية الاستعادة':'Recovery readiness'));
  assert.ok(el.innerHTML.includes('&lt;Disk&gt;')&&!el.innerHTML.includes('Local test'));
  assert.equal(elements['#resume'].disabled,true);
  el.querySelector('#minutes').value='15';
  try{
    await elements['#pause'].onclick();
    assert.equal(elements['#resume'].disabled,false);
    await elements['#resume'].onclick();
    assert.equal(elements['#resume'].disabled,true);
    await scan.onclick();
    assert.ok(elements['#scan-report'].innerHTML.includes('&lt;missing&gt;'));
    assert.equal(scan.disabled,false);
  }finally{for(const fn of cleanups)fn()}
  console.log('PASS recovery center rendering, admin controls, import and maintenance',language);
}
