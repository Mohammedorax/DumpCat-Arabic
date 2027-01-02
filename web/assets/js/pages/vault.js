import {bindSchedule,scheduleField} from '../schedule.js';
import { language } from '../locale.js';
import { get, post } from '../api.js';
import { describeCron, html, patch, setHTML, $, on, modal, bindModalForm, busy, copyText, confirmBox, empty, fmtDate, fmtBytes, fmtDur, toast, toastErr, icon } from '../ui.js';
import { isAdmin, poll, navigate } from '../app.js';


const t = (ar, en) => language === 'ar' ? ar : en;
const title = t('الملفات والنقل', 'Files & transfers');
const tabs = {
  files: ['folder', t('مهام المجلدات', 'Folder jobs')],
  devices: ['monitor', t('الأجهزة', 'Devices')],
  transfers: ['upload', t('مركز النقل', 'Transfers')],
  archives: ['archive', t('الأرشيف', 'Archives')],
};
const states = {
  interrupted: t('انقطع النسخ','Interrupted'), idle: t('جاهزة', 'Ready'), running: t('جارٍ النسخ', 'Backing up'), success: t('نجح النسخ', 'Backed up'),
  queued: t('في قائمة الانتظار', 'Queued'), sending: t('جارٍ تجهيز الإرسال', 'Staging transfer'),
  waiting: t('بانتظار تأكيد الاستلام', 'Awaiting receipt'), received: t('تم الاستلام', 'Received'),
  paused: t('متوقف مؤقتًا', 'Paused'), canceled: t('ملغى', 'Canceled'), failed: t('فشل', 'Failed'),
};

const active = j => ['running','queued'].includes(j.status);
const date = n => n > 0 ? fmtDate(n * 1000) : '—';
const lines = str => [...new Set(str.split(/\r?\n/).map(x=>x.trim()).filter(Boolean))];
const deviceName = (d,id) => d.devices.find(x=>x.id===id)?.name || id;
const issue = error => error ? html`<div class="alert bad" style="overflow-wrap:anywhere">${icon('alert')}<span>${error}</span></div>` : '';
const action = (key,label,ic,id='',style='') => html`<button type="button" class="btn btn-sm ${style}" data-key="${key}-${id}" data-action="${key}" data-id="${id}">${ic?icon(ic):''}${label}</button>`;
const options = (items,value) => items.map(([key,text])=>html`<option value="${key}" ${key===value?'selected':''}>${text}</option>`);
const headline = (name,sub,actions) => html`<div class="page-head"><div><h1>${name}</h1><div class="sub">${sub}</div></div><div class="btn-group">${actions}</div></div>`;
const row = (name,info,controls,detail='') => html`<section class="card">
  <div class="card-head" style="flex-wrap:wrap"><h2 style="overflow-wrap:anywhere;min-width:150px"><bdi>${name}</bdi></h2>
    <div class="btn-group">${controls}</div></div>
  <div class="card-body" style="overflow-wrap:anywhere">${info}${detail}</div></section>`;
function state(item, rate) {
  const s=item.status || 'idle', good=['success','received'].includes(s);
  const pct=item.total>0?Math.min(100,Math.max(0,Math.floor(item.done/item.total*100))):0;
  return html`<span class="badge ${good?'good':s==='failed'?'bad':'warn'}">${states[s]||s}</span>
    ${item.total>0 ? html` <bdi>${fmtBytes(item.done)} / ${fmtBytes(item.total)} · ${pct}%</bdi>
    ${rate>0&&item.total>item.done?html` · <bdi>${fmtBytes(rate)}/s</bdi> · ${t('المتبقي للتجهيز تقريبًا','Staging ETA')} <bdi>${fmtDur((item.total-item.done)/rate)}</bdi>`:''}
    <div class="progress" style="margin-top:10px"><div style="width:${pct}%"></div></div>`:''}${issue(item.error)}`;
}
function files(d) {
  return html`${headline(tabs.files[1],t('حدّد المجلدات ومكان الحفظ، ثم اختر أجهزة الإرسال إن رغبت.','Choose source folders, a backup destination and optional remote devices.'),
    action('new',t('مهمة جديدة','New job'),'plus','','btn-primary'))}
    ${!d.jobs.length ? html`<div class="card">${empty(t('ابدأ بنسخة محلية. يمكنك إضافة الإرسال إلى جهاز آخر لاحقًا.','Start with a local backup and add a device later.'),'folder')}</div>` :
      d.jobs.map(j=>row(j.name,html`<div class="sub">${(j.sources||[]).length} ${t('مجلدات','folders')} · <bdi>${j.format}</bdi> ${j.encrypted?icon('lock'):''}
         · ${describeCron(j.schedule)} ${!j.enabled&&j.schedule?t(' (الجدولة معطلة)',' (disabled)'):''}
         · ${t('آخر تشغيل','Last run')} <bdi>${date(j.last)}</bdi>
         ${j.verified_at?html` · ${t('آخر استعادة ناجحة','Last trial restore')} <bdi>${date(j.verified_at)}</bdi>`:''}
         ${j.source_size>0?html` · ${t('حجم المصدر','Source')} <bdi>${fmtBytes(j.source_size)}</bdi> · ${t('حجم النسخة بأجزائها','Copy including referenced parts')} <bdi>${fmtBytes(j.packed_size)}</bdi>`:''}</div>
         <div style="margin:8px 0">${t('الوجهة','Destination')} <bdi dir="ltr">${j.dest}</bdi> ${(j.devices||[]).map(id=>html` · <bdi>${deviceName(d,id)}</bdi>`)}</div>`,
        active(j)?action('stop',t('إيقاف','Stop'),'stop',j.id,'btn-danger'):[
          action('run',t('نسخ الآن','Run now'),'play',j.id,'btn-primary'),action('edit',t('تعديل','Edit'),'edit',j.id),
          action('delete',t('حذف المهمة','Delete job'),'trash',j.id,'btn-danger')],state(j)))}`;
}
function devices(d) {
  const modes={send:t('إرسال فقط','Send only'),receive:t('استقبال فقط','Receive only'),both:t('إرسال واستقبال','Send & receive')};
  return html`${headline(tabs.devices[1], d.enabled?modes[d.mode]:t('النقل البعيد معطّل. تظل المهام المحلية متاحة.','Remote transfer is off. Local backups are still available.'),
    [action('settings',d.enabled?t('إعدادات النقل','Transfer settings'):t('تفعيل النقل','Enable transfer'),'sliders','','btn-primary'),
     d.enabled&&d.device_id?action('nearby',t('أجهزة قريبة','Nearby'),'monitor'):'',
     d.enabled&&d.device_id?action('invite',t('إنشاء رمز','Create code'),'plus'):'',
     d.enabled&&d.device_id?action('redeem',t('إدخال رمز','Enter code'),'link'):'',
     d.enabled&&d.device_id?action('pair',t('ربط جهاز','Pair device'),'plus'):''])}
    ${d.enabled&&d.device_id ? html`<section class="card card-body" style="display:flex;flex-wrap:wrap;gap:18px;align-items:center">
      <img src="/api/vault/qr" width="138" height="138" class="qr" alt="${t('رمز معرّف هذا الجهاز','Device ID QR code')}">
      <div style="flex:1;min-width:180px"><h2>${t('معرّف هذا الجهاز','This device ID')}</h2><p class="mono" dir="ltr" style="overflow-wrap:anywhere;user-select:all">${d.device_id}</p>
      ${action('copy',t('نسخ المعرّف','Copy ID'),'copy')}<p class="muted">${t('تبادل المعرّفات عبر قناة موثوقة. أضف كل جهاز إلى الآخر وتحقّق من المعرّف الكامل على الشاشتين.','Exchange IDs privately. Add each device to the other and compare full IDs on both screens.')}</p></div></section>`:''}
    ${d.devices.map(x=>row(x.name,html`<span class="badge ${x.online?'good':''}">${x.online?t('متصل','Online'):t('غير متصل','Offline')}</span> <bdi>${x.online?(x.connection?.toLowerCase().includes("relay")?t("اتصال عبر وسيط","Relay"):x.connection?t("اتصال مباشر","Direct"):""):""} ${x.connection}</bdi>
       <div class="sub mono" dir="ltr">${x.id}</div>
       ${x.remote?.map(j=>html`<div style="margin-top:8px"><b>${j.name}</b> · ${states[j.status]||j.status} · ${date(j.last)}
         ${j.verified?html` · ${t('اختبار الاستعادة','Trial restore')} ${date(j.verified)}`:''}
         ${j.history?.length?html`<details><summary>${t('سجل آخر عمليات النسخ','Recent backup history')}</summary>
           ${j.history.map(run=>html`<div class="help"><bdi>${date(run.at)}</bdi> · ${states[run.status]||run.status} ${run.verified?t('· اجتاز اختبار الاستعادة','· Restore verified'):''}</div>`)}
         </details>`:''}
         ${x.online&&j.can_run?action('remote_run',t('طلب نسخ الآن','Request backup'),'play',x.id+':'+j.id):''}</div>`)}
       ${x.last_run?html`<div class="help">${t('آخر تشغيل بطلب هذا الجهاز','Last request by device')} ${date(x.last_run)}</div>`:''}`,
       [action('grant',t('صلاحيات الفرع','Branch permissions'),'sliders',x.id),action('remove',t('إلغاء الربط','Unpair'),'x',x.id,'btn-danger')]))}
    ${!d.devices.length?html`<div class="card">${empty(t('لا توجد أجهزة مرتبطة حتى الآن.','No devices paired yet.'),'monitor')}</div>`:''}`;
}
function transfers(d,rates) {
  return html`${headline(tabs.transfers[1],t('اكتمال تجهيز الملف لا يعني وصوله. انتظر تأكيد الجهاز المستقبِل.','Staging is not delivery. Wait for receiver confirmation.'),
    action('settings',t('حدود السرعة','Speed limits'),'sliders'))}
    ${d.transfers.length?d.transfers.map(x=>row(x.name, html`<p class="sub" style="margin-top:0"><bdi>${deviceName(d,x.device)}</bdi> · <bdi>${date(x.time)}</bdi>${x.retry_at?html` · ${t("إعادة المحاولة تلقائيًا","Auto retry")} (${x.attempts}/5) <bdi>${date(x.retry_at)}</bdi>`:""}</p>`,
      [x.status==='queued'?action('priority',x.priority?t('إلغاء الأولوية','Normal priority'):t('تقديم في الطابور','Prioritize'),'clock',x.id):'',
       ['paused','failed'].includes(x.status)?action('resume',x.status==='failed'?t('إعادة المحاولة','Retry'):t('استئناف','Resume'),'play',x.id):
       ['queued','sending','waiting'].includes(x.status)?action('pause',t('إيقاف مؤقت','Pause'),'clock',x.id):'',
       ['paused','queued','sending','waiting','failed'].includes(x.status)?action('cancel',t('إلغاء','Cancel'),'x',x.id,'btn-danger'):''],state(x,rates.get(x.id)))) :
       html`<div class="card">${empty(t('لإرسال نسخة محفوظة، اخترها من الأرشيف.','Send an existing backup from Archives.'),'upload',{label:tabs.archives[1],href:'#/vault/archives',icon:'archive'})}</div>`}`;
}
function archives(d) {
  return html`${headline(tabs.archives[1],t('استعد نسخة في مجلد جديد أو أرسلها إلى جهاز مرتبط.','Restore to a new folder or send to a paired device.'),action('manual',t('إرسال يدوي','Manual sharing'),'upload'))}
    ${d.restore?html`<div class="alert info" role="status">${icon('restore')}<span>${d.restore}</span></div>`:''}
    ${d.archives.length?d.archives.map(a=>row(a.name,html`${a.encrypted?icon('lock'):''} <bdi>${date(a.time)}</bdi> · <bdi>${fmtBytes(a.size)}</bdi> · <bdi>${a.from?deviceName(d,a.from):t('محلي','Local')}</bdi>
      ${a.locked_until>Date.now()/1000?html`<div class="help">${t('محمية من التنظيف حتى','Protected until')} ${date(a.locked_until)}</div>`:''}
      <div class="sub mono"><bdi dir="ltr">${a.file}</bdi></div>`,
      [action('restore',t('استعادة','Restore'),'restore',a.id,'btn-primary'),
        d.enabled&&d.mode!=='receive'&&d.devices.length?action('send',t('إرسال','Send'),'upload',a.id):''])):
        html`<div class="card">${empty(t('ستظهر النسخ المكتملة هنا.','Completed backups will appear here.'),'archive')}</div>`}`;
}

const pick = field => window.chrome?.webview ? html`<button class="btn btn-sm" data-pick="${field}" type="button">${icon('folder')}${t('تصفح','Browse')}</button>`:'';
const textInput = (key,label,value='',opts={}) => html`<div class="field ${opts.wide?'full':''}"><label>${label}</label>
  <div class="inline"><input style="min-width:0" name="${key}" type="${opts.type||'text'}" value="${value}" ${opts.optional?'':'required'}
  dir="${opts.path?'ltr':'auto'}" autocomplete="${opts.type==='password'?'new-password':'off'}" placeholder="${opts.hint||''}" ${opts.type==='number'?html`min="${opts.min??0}" max="${opts.max??10000000}"`:''}>
  ${opts.pick?pick(key):''}</div></div>`;
const select = (key,label,items,value,wide=false)=>html`<div class="field ${wide?'full':''}"><label>${label}</label><select name="${key}" ${key==='schedule'?'':'required'}>${options(items,value)}</select></div>`;
const check = (key,label,on,value='1')=>html`<label class="check"><input name="${key}" value="${value}" type="checkbox" ${on?'checked':''}><span>${label}</span></label>`;
function dialog(title,body,submit,save,size='') {
  let pending;
  function picked(event) {
    if (!pending || typeof event.data?.folder!=='string') return;
    const path=event.data.folder;
    if(path){
      pending.value=pending.name==='sources' ? lines(pending.value+'\n'+path).join('\n') : path;
      pending.dispatchEvent(new Event('input',{bubbles:true}));
    }
    pending=null;
  }
  const m=modal({title,body:html`<form class="form-grid">${body}</form>`,size,
    footer:html`<button class="btn" data-close>${t('إلغاء','Cancel')}</button><button class="btn btn-primary">${submit}</button>`,
    onClose:()=>window.chrome?.webview?.removeEventListener('message',picked)});
  const f=$('form',m.el);
  on(f,'click','[data-pick]',(_,b)=>{pending=f.elements[b.dataset.pick];window.chrome.webview.postMessage('pick-folder');});
  window.chrome?.webview?.addEventListener('message',picked);
  bindModalForm(f,$('.modal-foot .btn-primary',m.el),async()=>{await save(f);m.close();});
  return f;
}
function parsePaths(text,csv) {
  const paths = lines(text).map(row=>{
    if (!csv) return row.replace(/^"(.*)"$/,'$1');
    const quoted = row.match(/^"((?:""|[^"])*)"\s*(?:[,;]|$)/);
    return quoted ? quoted[1].replaceAll('""','"') : row.split(/[,;]/)[0].trim();
  });
  if(csv && /^(path|folder|source|المسار|المجلد)$/i.test(paths[0])) paths.shift();
  return paths.filter(Boolean);
}
function editJob(d,job,perform) {
  const selected = job.schedule || '';

  const patterns = {'.NET':['bin','obj','.vs'], JavaScript:['node_modules','.next'], Python:['__pycache__','.venv']};
  const f=dialog(job.id?t('تعديل المهمة','Edit job'):t('مهمة نسخ مجلدات','New folder backup'),
    html`${textInput('name',t('اسم المهمة','Job name'),job.name,{wide:true})}
      <div class="field full"><label>${t('مسارات المصادر، مسار كامل في كل سطر','Source folders, one absolute path per line')}</label>
      <textarea required name="sources" rows="3" dir="ltr" placeholder="C:\\Users\\Ali\\source">${(job.sources||[]).join('\n')}</textarea>
      <div class="btn-group">${pick('sources')}<button type="button" class="btn btn-sm" data-import>${icon('upload')}${t('استيراد TXT أو CSV','Import TXT or CSV')}</button>
      <input type="file" hidden accept=".txt,.csv" name="paths"></div><span class="help">${t('ألصق مسارات الجهاز الذي يعمل عليه المحرك أو أفلت ملف قائمة. يُقرأ العمود الأول من CSV.','Paste paths on the engine host or drop a path list. CSV imports the first column.')}</span></div>
      ${textInput('dest',t('مجلد الحفظ المحلي','Local backup folder'),job.dest,{wide:true,path:true,pick:true,hint:'E:\\BAK_SAVE'})}
      <div class="full muted">${t('ينشئ البرنامج مجلدًا مستقلًا للمهمة داخل الوجهة. اختر مسارًا خارج مجلدات المصدر.','Each job gets a subfolder at the destination. Pick a location outside the source folders.')}</div>
      ${select('format',t('صيغة النسخ','Format'),[['zstd',t('تزايدي · Zstandard','Incremental · Zstandard')],['zip','ZIP'],['7z',t('7z · مدمج في حزم ويندوز','7z · bundled on Windows')]],job.format||'zstd')}
      ${select('level',t('مستوى الضغط','Compression'),[[0,t('تلقائي حسب نوع الملفات','Automatic by file type')],[1,t('سريع','Fast')],[3,t('متوازن','Balanced')],[9,t('عالٍ','High')]],job.level??0)}
      <details class="field full"><summary>${t('تخصيص الضغط وتقسيم الملفات','Compression and file splitting')}</summary>
        ${select('threads',t('عدد أعمال الضغط في الوقت نفسه','Concurrent compression workers'),[[0,t('تلقائي حسب أداء الجهاز','Automatic')],...[1,2,3,4,5,6].map(n=>[n,n])],job.threads??0)}
        <div class="help">${t('اختر ١ لتخفيف الحمل أو ٢ لتسريع الضغط عند توفر موارد. قد يقلّل البرنامج هذا العدد عند انشغال الجهاز. يستخدم ZIP مسار ضغط واحدًا.','Use 1 to reduce load, or 2 to speed up compression when resources allow. ZIP uses one compression worker.')}</div>
        ${select('split_mb',t('أقصى حجم لكل جزء','Maximum part size'),[[0,t('ملف واحد','Single file')],[256,t('٢٥٦ ميجابايت','256 MiB')],[1024,t('١ جيجابايت','1 GiB')],[2048,t('٢ جيجابايت','2 GiB')],[4096,t('٤ جيجابايت','4 GiB')]],job.split_mb||0)}
        <div class="help" data-volume-note>${t('احتفظ بملف الفهرس وجميع الأجزاء معًا. يجمعها البرنامج ويفحصها تلقائيًا. يلزم مؤقتًا قرص به مساحة إضافية بحجم الأرشيف المضغوط.','Keep the index with all parts. Assembly and verification are automatic. Allow temporary space equal to the compressed archive.')}</div>
        <div class="help" data-block-note>${t('يقسّم Zstandard الملفات تلقائيًا ويعيد استخدام الأجزاء المتطابقة.','Zstandard automatically splits files and reuses identical blocks.')}</div>
      </details>
      ${textInput('keep',t('عدد النسخ المحلية، 0 للجميع','Local copies, 0 keeps all'),job.keep??7,{type:'number'})}
      <details class="field full"><summary>${t('الحماية واختبار الاستعادة','Protection and trial restore')}</summary>
        ${check('shadow',t('قراءة الملفات المفتوحة من لقطة ويندوز (VSS)','Use Windows shadow copies (VSS)'),job.shadow)}
        <div class="help">${t('يتطلب صلاحيات المسؤول وقرصًا محليًا متوافقًا. لا يغني عن نسخ SQL Server الأصلي. عند تعذّر إنشاء اللقطة ستتوقف المهمة.','Requires admin privileges and a supported local volume. Use native SQL Server backups for databases. Failure stops the job.')}</div>
        ${check('guard',t('إيقاف المهمة عند تغيّر جماعي غير معتاد','Stop on mass changes'),job.guard??!job.id)}
        <div class="help">${t('للمجلدات التي تحتوي على 10 ملفات فأكثر. يتوقّف النسخ إذا اختفى 30% أو تغيّر أو اختفى 85% من الملفات. قد يحدث ذلك بعد تعديل مقصود.','For 10+ files, stop at 30% missing or 85% changed or missing. Intentional changes can also trigger this.')}</div>
        ${check('trial',t('اختبار استعادة كل نسخة قبل إرسالها وتنظيف النسخ السابقة','Trial restore before transfer and retention'),job.trial)}
        <div class="help">${t('يتطلب مساحة إضافية بحجم الملفات الأصلية ووقتًا لفحصها. يُحذف مجلد الاختبار تلقائيًا.','Needs enough free space for the original files. The test directory is removed automatically.')}</div>
        ${textInput('protected_days',t('حماية النسخ الجديدة من التنظيف التلقائي بالأيام','Days to lock new copies against cleanup'),job.protected_days||0,{type:'number',max:3650})}
        <div class="help">${t('يحمي هذا الخيار داخل البرنامج فقط. لا يمنع الحذف من ويندوز.','Application retention only. Windows users can still delete these files.')}</div>
      </details>
      <div class="field full" data-crypt>${check('encrypted',t('تشفير النسخة بكلمة مرور','Encrypt with a password'),job.encrypted)}
      <div class="help">${t('احتفظ بكلمة المرور خارج البرنامج. ستحتاج إليها عند الاستعادة على أي جهاز.','Keep the password safe outside this app. You need it to restore on any device.')}</div></div>
      ${textInput('password',job.encrypted?t('كلمة مرور جديدة، اتركها فارغة للاحتفاظ بالحالية','New password, leave blank to keep current'):t('كلمة مرور النسخة','Backup password'),'',{wide:true,type:'password',optional:true})}
      <div class="field full"><label>${t('الاستثناءات، نمط في كل سطر','Exclusions, one pattern per line')}</label>
      <textarea name="exclude" rows="2" dir="ltr" placeholder="*.tmp">${(job.exclude||[]).join('\n')}</textarea>
      <div class="btn-group">${Object.keys(patterns).map(x=>html`<button type="button" class="btn btn-sm" data-template="${x}">${icon('plus')}<bdi>${x}</bdi></button>`)}</div></div>
      <div class="field full">${scheduleField('schedule',selected,t('تكرار التشغيل','Schedule'))}</div>
      <div class="field full" data-db><span class="help">${t('اختر أعلاه مجلد النسخ المحلي الخاص بقواعد البيانات. سيشمل النسخ كل ما في هذا المجلد بعد نجاح مهمة قاعدة بيانات.','Choose your local database backup folder above. Its contents will be backed up after a successful database job.')}</span></div>
      <div class="full">${check('enabled',t('تفعيل المهمة','Enable job'),job.enabled!==false)}</div>
      <div class="field full"><strong>${t('إرسال تلقائي بعد النسخ','Send after backup')}</strong>
      ${d.devices.length?html`<div class="checks">${d.devices.map(x=>check('device',x.name,(job.devices||[]).includes(x.id),x.id))}</div>`:html`<div class="help">${t('احفظ المهمة ثم اربط جهازًا من قسم الأجهزة لإتاحة الإرسال.','Save this job, then pair a device to enable sending.')}</div>`}
      ${!d.enabled||d.mode==='receive'?html`<div class="help">${t('الإرسال معطّل في إعدادات النقل.','Sending is disabled in transfer settings.')}</div>`:''}</div>`,
    t('حفظ المهمة','Save job'), async form=>{
      const x=form.elements, sources=lines(x.sources.value);
      if(!sources.length)throw Error(t('أضف مجلد مصدر.','Add a source folder.'));
      const encrypted=x.format.value==='zstd'&&x.encrypted.checked;
      if(job.encrypted&&!encrypted&&!(await confirmBox({message:t('ستكون النسخ الجديدة غير مشفّرة. متابعة؟','New backups will be unencrypted. Continue?')})))throw Error(t('لم تُحفظ التغييرات.','Changes not saved.'));
      await perform('save',{job:{id:job.id||'',name:x.name.value.trim(),sources,exclude:lines(x.exclude.value),dest:x.dest.value.trim(),format:x.format.value,
        split_mb:x.format.value==="zstd"?0:+x.split_mb.value,shadow:x.shadow.checked,guard:x.guard.checked,trial:x.trial.checked,protected_days:+x.protected_days.value,level:+x.level.value,threads:+x.threads.value,keep:+x.keep.value,encrypted,enabled:x.enabled.checked,
        schedule:x.schedule.value.trim(),devices:new FormData(form).getAll('device')},
        password:encrypted?x.password.value:''});
    },'lg');
  const x=f.elements;
  function refresh(){
    const z=x.format.value==='zstd';
    x.threads.disabled=x.format.value==='zip';
    x.split_mb.disabled=z;
    x.split_mb.closest('.field').classList.toggle('hidden',z);
    $('[data-volume-note]',f).classList.toggle('hidden',z||!+x.split_mb.value);
    $('[data-block-note]',f).classList.toggle('hidden',!z);
    $('[data-crypt]',f).classList.toggle('hidden',!z);
    x.password.closest('.field').classList.toggle('hidden',!z||!x.encrypted.checked);
    x.password.minLength=10;
    x.password.required=z&&x.encrypted.checked&&!job.encrypted;

    $('[data-db]',f).classList.toggle('hidden',x.schedule.value!=='@backup');
  }
  bindSchedule(x.schedule,undefined,true);
  refresh();f.addEventListener('change',refresh);
  on(f,'click','[data-template]',(_,b)=>{x.exclude.value=lines([x.exclude.value,...patterns[b.dataset.template]].join('\n')).join('\n');x.exclude.dispatchEvent(new Event('input',{bubbles:true}));});
  $('[data-import]',f).onclick=()=>x.paths.click();
  async function importList(file) {
    if(!file)return;
    try{
      if(!/\.(txt|csv)$/i.test(file.name)||file.size>1024*1024)throw Error(t('اختر ملف TXT أو CSV أصغر من 1 م.ب.','Choose a TXT or CSV under 1 MB.'));
      const paths=parsePaths(await file.text(),/\.csv$/i.test(file.name));
      if(!paths.length)throw Error(t('قائمة فارغة.','The list is empty.'));
      x.sources.value=lines([x.sources.value,...paths].join('\n')).join('\n');
      x.sources.dispatchEvent(new Event('input',{bubbles:true}));
    }catch(e){toastErr(e);}
  }
  x.paths.onchange=()=>importList(x.paths.files[0]);
  x.sources.ondragover=e=>{if(e.dataTransfer.types.includes('Files'))e.preventDefault();};
  x.sources.ondrop=e=>{if(e.dataTransfer.types.includes('Files')){e.preventDefault();importList(e.dataTransfer.files[0]);}};
}

function settings(d,perform){
  dialog(t('إعدادات النقل','Transfer settings'),html`
    <div class="field full">${check('enabled',t('تفعيل النقل بين الأجهزة عبر Syncthing','Enable peer transfers via Syncthing'),d.enabled)}
    <span class="help">${t('يتطلب النقل عمل الجهازين في الوقت نفسه. قد يُستخدم وسيط مشفّر إذا تعذّر الاتصال المباشر.','Both devices must be online for transfer. An encrypted relay may be used if direct connection fails.')}</span></div>
    ${select('mode',t('وضع هذا الجهاز','This device'),[['both',t('إرسال واستقبال','Send and receive')],['send',t('إرسال فقط','Send only')],['receive',t('استقبال فقط','Receive only')]],d.mode||'both',true)}
    ${textInput('receive',t('مجلد استقبال محلي','Local receive directory'),d.receive,{optional:true,path:true,pick:true,wide:true,hint:t('تلقائي','Automatic')})}
    ${textInput('retention',t('النسخ المستلمة لكل مصدر ومهمة، 0 للجميع','Received copies per sender and job, 0 keeps all'),d.retention||0,{type:'number',wide:true})}
    ${textInput('up',t('حد الرفع (KB/s)','Upload limit (KB/s)'),d.up||0,{type:'number'})}
    ${textInput('down',t('حد التنزيل (KB/s)','Download limit (KB/s)'),d.down||0,{type:'number'})}
    <span class="full muted">${t('استخدم 0 لسرعة غير محدودة.','Use 0 for unlimited speed.')}</span>`,
    t('حفظ الإعدادات','Save settings'),async f=>{
      const x=f.elements;
      await perform('settings',{enabled:x.enabled.checked,mode:x.mode.value,receive:x.receive.value.trim(),retention:+x.retention.value,up:+x.up.value,down:+x.down.value});
    });
}
async function showInvite(perform){
  const {code,token}=await post('/vault',{action:'invite'});
  let timer,closed=false;
  const deadline=Date.now()+180000;
  const m=modal({title:t('رمز لمرة واحدة','Single-use code'),
    body:html`<div dir="ltr" style="font-size:32px;text-align:center;letter-spacing:5px">${code}</div>
      <p>${t('أدخل الرمز على الجهاز الثاني خلال ٣ دقائق. قارن المعرّفين قبل تأكيد الربط على كل جهاز.','Enter within 3 minutes, then compare full IDs and confirm on both devices.')}</p>`,
    onClose:()=>{closed=true;clearTimeout(timer)}});
  async function poll(){
    if(closed)return;
    try{
      if(Date.now()>=deadline)throw Error(t('انتهت صلاحية الرمز','Code expired'));
      const x=await post('/vault',{action:'check_invite',code,token});
      if(closed)return;
      if(x.pending){timer=setTimeout(poll,5000);return}
      m.close();pair(perform,x.id);
    }catch(e){if(!closed){m.close();toastErr(e)}}
  }
  timer=setTimeout(poll,5000);
}
function pair(perform,candidate='') {
  dialog(t('ربط جهاز','Pair a device'),html`
    ${textInput('name',t('اسم مميز للجهاز','Device nickname'),'',{wide:true})}
    ${textInput('id',t('معرّف الجهاز الآخر','Other device ID'),candidate,{wide:true,path:true})}
    <div class="full muted">${t('أضف جهازًا تثق به فقط، ثم أدخل معرّف هذا الجهاز في الطرف الآخر.','Only pair a trusted device. Enter this device’s ID on the other end as well.')}</div>`,
  t('تأكيد الربط','Confirm pairing'),f=>perform('pair',{name:f.elements.name.value.trim(),id:f.elements.id.value.toUpperCase().replace(/\s+/g,'')}));
}
function restore(a,perform){
  const picked=new Set();
  const f=dialog(t('استعادة نسخة','Restore backup'),html`
    <div class="full"><bdi>${a.name}</bdi> · <bdi>${date(a.time)}</bdi> · <bdi>${fmtBytes(a.size)}</bdi></div>
    ${textInput('dest',t('مسار جديد غير موجود','New destination path'),'',{wide:true,path:true,hint:'D:\\Restored\\NewCopy'})}
    <div class="full muted">${t('سيُنشأ هذا المجلد عند الاستعادة. لا يمكن استبدال مجلد موجود.','This folder will be created on restore. Existing folders cannot be overwritten.')}</div>
    ${a.encrypted?textInput('password',t('كلمة مرور النسخة','Backup password'),'',{wide:true,type:'password'}):''}
    <div class="full">${check('partial',t('اختيار ملفات أو مجلدات محددة فقط','Restore only selected files or folders'),false)}</div>
    <div class="field full hidden" data-picker>
      <div class="inline"><input type="search" name="search" aria-label="${t('بحث','Search')}" placeholder="${t('بحث بالاسم','Search by name')}">
      <button type="button" class="btn" data-load>${t('عرض الملفات','List files')}</button></div>
      <div class="sub" data-counter></div><div style="max-height:200px;overflow:auto;overflow-wrap:anywhere" data-list></div>
      <div class="btn-group"><button type="button" class="btn btn-sm" data-prev>${t('السابق','Previous')}</button>
      <button type="button" class="btn btn-sm" data-next>${t('التالي','Next')}</button></div>
    </div>`,t('بدء الاستعادة','Start restore'),async form=>{
      if(form.elements.partial.checked&&!picked.size)throw Error(t('اختر ملفًا واحدًا على الأقل.','Select at least one file.'));
      await perform('restore',{id:a.id,dest:form.elements.dest.value.trim(),password:form.elements.password?.value||'',selected:form.elements.partial.checked?[...picked]:[]});
    },'lg');
  let names=[],results=[],offset=0,previous='';
  const pageSize=50;
  const list=$('[data-list]',f),x=f.elements;
  function counter() {
    $('[data-counter]',f).textContent=`${t('المحدد','Selected')} ${picked.size} · ${t('النتائج','Results')} ${results.length?offset+1:0}–${Math.min(offset+pageSize,results.length)} / ${results.length}`;
  }
  function display(){
    counter();
    setHTML(list,results.slice(offset,offset+pageSize).map(name=>check('entry',html`<bdi dir="ltr">${name}</bdi>`,picked.has(name),name)));
    $('[data-prev]',f).disabled=offset===0;
    $('[data-next]',f).disabled=offset+pageSize>=results.length;
  }
  x.partial.onchange=()=>{$('[data-picker]',f).classList.toggle('hidden',!x.partial.checked);};
  on(list,'change','input',(_,b)=>{if(b.checked)picked.add(b.value);else picked.delete(b.value);counter();});
  x.search.oninput=()=>{
    const q=x.search.value.toLowerCase();
    // Extending a query can only narrow the current results. Recheck the
    // entire archive on backspace, replacement or a new listing.
    const pool=previous && q.startsWith(previous) ? results : names;
    results=q ? pool.filter(n=>n.toLowerCase().includes(q)) : names;
    previous=q;
    offset=0;
    display();
  };
  $('[data-load]',f).onclick=e=>busy(e.currentTarget,async()=>{
    try{
      const data=await post('/vault',{action:'list',id:a.id,password:x.password?.value||''});
      names=data.files||[];previous='';picked.clear();x.search.oninput();
    }catch(err){toastErr(err);}
  });
  $('[data-prev]',f).onclick=()=>{offset-=pageSize;display();};
  $('[data-next]',f).onclick=()=>{offset+=pageSize;display();};
  display();
}
async function render(ctx){
  const {el}=ctx;
  if(!isAdmin()){setHTML(el,empty(t('هذه الصفحة للمدير فقط.','Administrators only.'),'lock'));return;}
  const tab=Object.hasOwn(tabs,ctx.params.section)?ctx.params.section:'files';
  let d,seq=0;
  const samples=new Map(),rates=new Map();
  async function refresh(){
    const current=++seq;
    const data=await get('/vault');
    if(!ctx.alive()||current!==seq)return;
    d=data;
    for(const key of ['jobs','archives','transfers','devices'])d[key]??=[];
    const now=performance.now();
    for(const x of d.transfers){
      const old=samples.get(x.id);
      if(old&&x.status==='sending'&&old.elapsed<now&&x.done>old.done)rates.set(x.id,(x.done-old.done)*1000/(now-old.elapsed));
      else rates.delete(x.id);
      if(old&&old.status!=='received'&&x.status==='received')toast(t('تم الاستلام والتحقق من سلامة النسخة','Delivery verified')+' · '+x.name);
      samples.set(x.id,{done:x.done,elapsed:now,status:x.status});
    }
    patch(el,html`
      <div class="tabs">${Object.entries(tabs).map(([key,[ic,name]])=>html`
        <button type="button" data-tab="${key}" class="${key===tab?'active':''}" aria-current="${tab===key?'page':'false'}">${icon(ic)} ${name} · ${d[key==='files'?'jobs':key].length}</button>`)}</div>
      ${issue(d.error)}${{files,devices,archives,transfers}[tab](d,rates)}`);
  }
  async function perform(action,payload){
    await post('/vault',{action,...payload});
    if(ctx.alive()){
      toast(t('تم قبول الطلب.','Request accepted.'));
      try{await refresh();}catch(err){toastErr(err);}
    }
  }
  on(el,'click','[data-tab]',(_,b)=>navigate('/vault/'+b.dataset.tab));
  on(el,'click','[data-action]',(_,b)=>busy(b,async()=>{
    try{
      const {action:key,id}=b.dataset;
      const a=d.archives.find(x=>x.id===id);
      switch(key){
        case 'copy':return copyText(d.device_id);
        case 'new':return editJob(d,{},perform);
        case 'edit':return editJob(d,d.jobs.find(x=>x.id===id),perform);
        case 'settings':return settings(d,perform);
        case 'grant':{
          const remote=d.devices.find(x=>x.id===id);
          return dialog(t('صلاحيات الفرع','Branch permissions')+' · '+remote.name,html`
            <p class="full">${t('حدّد مهام المجلدات التي تسمح لهذا الجهاز برؤية اسمها وحالتها ووقت آخر اختبار استعادة ونتائج آخر خمس عمليات. لا تُرسل مسارات الملفات أو تفاصيل الأخطاء. أزل التحديد لإلغاء المشاركة.','Share only selected folder job names, status, last verification time and up to five recent results. No paths or error details. Clear all to revoke.')}</p>
            <div class="full">${d.jobs.map(j=>check('shared',j.name,remote.shared?.includes(j.id),j.id))}</div>
            <div class="full">${check('allow',t('السماح بطلب تشغيل المهام المحدّدة والمفعّلة','Allow requests to run selected enabled jobs'),remote.allow_run)}</div>
            <p class="help full">${t('التشغيل فقط، دون تعديل أو حذف أو استعادة. تُسجل الطلبات محليًا.','Run only. No editing, deletion or restore. Requests are audited locally.')}</p>`,
            t('حفظ الصلاحيات','Save permissions'),f=>perform('grant',{id,selected:new FormData(f).getAll('shared'),allowRun:f.elements.allow.checked}));
        }
        case 'remote_run':{
          const [device,job]=id.split(':');
          if(await confirmBox({message:t('طلب تشغيل هذه المهمة على جهاز الفرع؟ ينتهي الطلب خلال دقيقتين.','Request backup at the branch? Valid for two minutes.')})){
            await perform('remote_run',{id:device,job:{id:job}});
          }
          return;
        }
        case 'nearby':{
          const ids=(await post('/vault',{action:'nearby'})).filter(id=>!d.devices.some(x=>x.id===id));
          if(!ids.length)return toast(t('لا توجد إعلانات محلية جديدة. أدخل المعرّف يدويًا أو استخدم رمز الربط.','No new local announcements. Try a code or full ID.'));
          return dialog(t('أجهزة أعلنت عن نفسها محليًا','Local announcements'),html`
            ${select('candidate',t('تحقق من هوية الجهاز قبل الربط','Check the device before pairing'),ids.map(x=>[x,x]),ids[0],true)}`,
            t('مراجعة','Review'),f=>pair(perform,f.elements.candidate.value));
        }
        case 'invite':return showInvite(perform);
        case 'redeem':return dialog(t('رمز الربط','Pairing code'),html`<label class="field full">${t('الرمز المكوّن من ٦ أرقام','Six digits')}<input required name="code" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" dir="ltr"></label>`,t('التحقق','Verify'),async f=>{
          const x=await post('/vault',{action:'redeem',code:f.elements.code.value});
          pair(perform,x.id);
        });
        case 'pair':return pair(perform);
        case 'restore':return restore(a,perform);
        case 'send':return dialog(t('إرسال نسخة','Send backup'),html`
          <div class="full"><bdi>${a.name}</bdi> · <bdi>${date(a.time)}</bdi> · <bdi>${fmtBytes(a.size)}</bdi></div>
          ${select('device',t('الجهاز المستقبِل','Recipient device'),[['',t('اختر جهازًا','Choose device')],...d.devices.map(x=>[x.id,`${x.name} · ${x.id.slice(0,7)}`])],'',true)}
          ${a.encrypted?'':html`<div class="alert warn full">${t('هذا الأرشيف غير مشفّر على القرص. تحقّق من الجهاز المستقبِل.','This archive is unencrypted at rest. Verify the recipient.')}</div>`}`,
          t('إرسال','Send'),f=>perform('send',{id,device:f.elements.device.value}));
        case 'manual':return modal({title:t('إرسال يدوي عبر DashBeam','Manual sharing with DashBeam'),
          body:html`<p>${t('اختر أرشيف ZIP أو 7z مستقلًا من مسار النسخة. افتح DashBeam واختر الأرشيف، ثم أرسل إلى جهاز مقترن أو شارك رمز النقل عبر قناة خاصة.','Select a standalone ZIP or 7z archive at its listed path. Open DashBeam, choose the archive, and select a paired device or share the ticket privately.')}</p>
          <div class="alert warn">${t('ملف dcsnap وحده غير كافٍ للاستعادة. استخدم الإرسال المدمج للنسخ التزايدية.','A dcsnap file alone cannot be restored. Use built-in transfer for incremental backups.')}</div>`,
          footer:html`<a class="btn" target="_blank" rel="noopener noreferrer" href="https://dashbeam.net/en/downloads">DashBeam</a><button class="btn btn-primary" data-close>${t('إغلاق','Close')}</button>`});
        default:{
          const confirmation={remove:t('إلغاء ربط هذا الجهاز؟','Unpair device?'),delete:t('حذف إعدادات هذه المهمة؟ احتفظ بكلمة مرور نسخك المشفرة.','Delete these job settings? Keep your backup password.'),stop:t('إيقاف هذه المهمة الآن؟','Stop this job?'),cancel:t('إلغاء هذا النقل؟','Cancel this transfer?')};
          if(confirmation[key]&&!await confirmBox({message:confirmation[key],danger:true}))return;
          await perform(key,{id});
        }
      }
    }catch(e){toastErr(e);}
  }));
  await refresh();
  if(ctx.alive())poll(ctx,refresh,4000);
}
export { title, render };
