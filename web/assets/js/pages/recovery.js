import {language} from '../locale.js';
import {get,post,put} from '../api.js';
import {isAdmin} from '../app.js';
import {html,setHTML,toast,toastErr,confirmBox,fmtDate,fmtBytes,icon} from '../ui.js';
import {readProfile,preferences,healthCounts} from '../recovery.js';
const t=(ar,en)=>language==='ar'?ar:en;
export const title=t('مركز الاستعادة','Recovery center');
export async function render({el,cleanup,alive}){
  if(!isAdmin()){el.textContent=t('يتطلب صلاحية المسؤول','Administrator access required');return}
  const [d,stores,plans]=await Promise.all([get('/dashboard'),get('/storages'),get('/drills')]);
  if(!alive())return;
  const h=healthCounts(d.jobs);
  const isolated=plans.filter(p=>p.drill.enabled&&p.drill.schedule&&!p.problem&&p.same_server===false);
  setHTML(el,html`
    <div class="page-head"><div><h1>${title}</h1><div class="sub">${t('راجع حالة النسخ وأعد ربط وجهات التخزين بعد تغيير الجهاز.','Check coverage and reconnect storage after moving to a new machine.')}</div></div>
      <a class="btn" href="#/dashboard">${t('تفاصيل كل قاعدة','Database coverage')}</a></div>
    <div class="card"><div class="card-head"><h2>${t('جاهزية الاستعادة','Recovery readiness')}</h2>
      <a class="btn" href="#/drills">${t('نتائج الاختبارات','Drill history')}</a></div>
      <div class="card-body">
      <p>${t('التحقق من الملفات','File verification')} <bdi>${h.checked} / ${h.count}</bdi> · ${t('نجحت استعادة النسخة الحالية','Current backup restored')} <bdi>${h.restored} / ${h.count}</bdi></p>
      <p>${t('اختبارات مجدولة على خادم منفصل','Scheduled drills on a separate server')} <b>${isolated.length}</b></p>
      ${isolated.map(p=>html`<p><a href="#/drills/${p.drill.id}/edit">${p.drill.name}</a> · ${p.drill.target_server_name} · ${p.next_at?fmtDate(p.next_at):'—'}</p>`)}
      <a class="btn" href="#/drills/new">${icon('flask')}${t('جدولة اختبار استعادة على خادم اختبار','Schedule a sandbox restore drill')}</a>
      </div></div>
    <div class="grid grid-2">
      <section class="card"><div class="card-head"><h2>${t('استيراد النسخ من وجهة','Recover from storage')}</h2></div>
        <div class="card-body"><p>${t('احتفظ بملفات الفهرس والأرشيفات معًا. استورد كل الوجهات، ثم افحص النسخ قبل الاستعادة.','Keep manifests with their archives. Import all destinations and verify before restoring.')}</p>
        <a href="#/storages">${t('إضافة وجهة أو تعديل الاتصال','Connect a storage destination')}</a>
        ${stores.map(s=>html`<p><button class="btn btn-sm" data-scan="${s.id}">${t('استيراد الفهرس','Import catalog')}</button> ${s.name} · ${s.type}</p>`)}
        <div id="scan-report" aria-live="polite"></div><a class="btn btn-primary" href="#/runs">${t('الفحص والاستعادة','Verify and restore')}</a></div>
      </section>
      <section class="card"><div class="card-head"><h2>${t('نقل التفضيلات','Transfer preferences')}</h2></div>
        <div class="card-body"><p>${t('ينقل التوقيت والأداء وحدود النقل ومواعيد التقارير. لا يتضمن كلمات المرور أو المفاتيح أو المهام أو مسارات الجهاز.','Transfers time zone, performance, transfer limits and report times. Excludes credentials, keys, jobs and device paths.')}</p>
        <button class="btn" id="export-profile">${t('حفظ التفضيلات','Save preferences')}</button>
        <label class="field" style="margin-top:14px">${t('استعادة من ملف التفضيلات','Restore preferences from file')}<input type="file" id="profile" accept=".json,application/json"></label>
        <p class="sub">${t('لاستعادة الإعدادات كاملة، احفظ لقطة قاعدة إعدادات البرنامج ومفتاحها الأصلي في مكانين آمنين منفصلين.','For full configuration recovery, retain the catalog snapshot and original key in separate secure locations.')}</p></div>
      </section>
    </div>
    <section class="card"><div class="card-head"><h2>${t('صيانة مجدولة','Maintenance window')}</h2></div>
      <div class="card-body"><p id="maintenance-state" aria-live="polite"></p>
        <p>${t('تتوقف البدايات التلقائية للنسخ والاختبارات مؤقتًا. تستمر المهام الجارية والنقل والتشغيل اليدوي. تعود الجدولة تلقائيًا بعد انتهاء المدة.','Pause automatic backups and drills. Active jobs, transfers and manual runs continue. Scheduling resumes automatically.')}</p>
        <select id="minutes" style="width:auto" aria-label="${t('مدة الصيانة','Maintenance duration')}">
        ${[15,30,60,120,240,720,1440].map(n=>html`<option value="${n}">${n} ${t('دقيقة','minutes')}</option>`)}</select>
        <button class="btn" id="pause">${t('بدء الصيانة','Start maintenance')}</button>
        <button class="btn" id="resume">${t('استئناف الآن','Resume now')}</button>
      </div></section>
    <section class="card"><div class="card-head"><h2>${t('سعة التخزين','Storage capacity')}</h2><a href="#/notifications">${t('التقرير اليومي والتنبيهات','Reports and alerts')}</a></div>
      <div class="card-body">${(d.capacity||[]).map(c=>html`<p>${c.name} · ${fmtBytes(c.free)} ${t('متاح','free')} · ${c.days>=0?t('تقدير الامتلاء خلال '+c.days+' يوم','Estimated full in '+c.days+' days'):t('النمو غير معروف','Growth unknown')}</p>`)}
       <div class="sub">${t('تقدير للوجهات المحلية وفق حجم النسخ في آخر سبعة أيام قبل الحذف.','Local destinations, based on the last seven days of writes before retention.')}</div></div></section>`);
  const q=s=>el.querySelector(s);
  let expiry;
  cleanup(()=>clearTimeout(expiry));
  function state(until){
    if(!alive())return;
    clearTimeout(expiry);
    const active=until>Date.now()/1000;
    if(active)expiry=setTimeout(()=>state(until),Math.max(50,until*1000-Date.now()+50));
    q('#resume').disabled=!active;
    q('#maintenance-state').textContent=active?t('الصيانة مستمرة حتى ','Maintenance until ')+fmtDate(until*1000):t('الجدولة مفعّلة','Scheduling active');
  }
  state(d.maintenance_until);
  for(const name of ['pause','resume'])q('#'+name).onclick=async()=>{
    const minutes=name==='pause'?Number(q('#minutes').value):0;
    try{state((await post('/settings/maintenance',{minutes})).until)}catch(err){toastErr(err)}
  };
  for(const b of el.querySelectorAll('[data-scan]'))b.onclick=async()=>{
    b.disabled=true;
    try{
      const r=await post('/storages/'+b.dataset.scan+'/import');
      if(!alive())return;
      setHTML(q('#scan-report'),html`<p>${t('جديدة','Imported')} ${r.imported} · ${t('مرتبطة','Linked')} ${r.linked} · ${t('متخطاة','Skipped')} ${r.skipped}</p>
        ${(r.errors||[]).map(x=>html`<p class="alert warn">${x}</p>`)}`);
    }catch(err){toastErr(err)}finally{b.disabled=false}
  };
  q('#export-profile').onclick=async()=>{
    try{
      const profile=preferences(await get('/settings'));
      const a=document.createElement('a');
      a.href=URL.createObjectURL(new Blob([JSON.stringify(profile,null,2)],{type:'application/json'}));
      a.download='OraxBAK-preferences.json';a.click();setTimeout(()=>URL.revokeObjectURL(a.href),1000);
    }catch(err){toastErr(err)}
  };
  q('#profile').onchange=async e=>{
    const file=e.target.files[0];if(!file)return;e.target.value='';
    let values;
    try{if(file.size>16384)throw Error();values=readProfile(await file.text())}
    catch{toast(t('ملف التفضيلات غير صالح','Invalid preference file'),'bad');return}
    if(!await confirmBox({title:t('استعادة التفضيلات','Restore preferences'),message:html`${t('استبدال التفضيلات الحالية من الملف','Replace portable preferences using')} <bdi>${file.name}</bdi>؟`}))return;
    try{const current=await get('/settings');await put('/settings',{...values,tool_paths:current.tool_paths});toast(t('تمت الاستعادة','Preferences restored'))}catch(err){toastErr(err)}
  };
}
