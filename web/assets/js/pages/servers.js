import { tr, language } from '../locale.js';
import { diagnoseSQL, localChoice, autoTarget, splitLAN, chooseLAN, lanPayload } from '../sql-local.js';
import { get, post, put, del } from '../api.js';
import { html, setHTML, icon, on, fmtBytes, fmtDur, toast, toastErr, confirmBox, modal, busy, empty, formData, copyText, bindModalForm } from '../ui.js';
import { canOperate } from '../app.js';
import { agentPhysical, agentFolder, engines, engineOf } from '../components.js';

export const title = tr("Database servers");

const GRANT_SQL = {
  mysql: `CREATE USER 'dumpcat'@'localhost' IDENTIFIED BY 'a_strong_password';
-- logical backups (mysqldump/mydumper)
GRANT SELECT, SHOW VIEW, TRIGGER, EVENT, LOCK TABLES, PROCESS, RELOAD,
      REPLICATION CLIENT, SHOW DATABASES ON *.* TO 'dumpcat'@'localhost';
-- additionally for physical backups (XtraBackup 8.x)
GRANT BACKUP_ADMIN ON *.* TO 'dumpcat'@'localhost';
GRANT SELECT ON performance_schema.log_status TO 'dumpcat'@'localhost';
GRANT SELECT ON performance_schema.keyring_component_status TO 'dumpcat'@'localhost';
-- additionally for continuous binlog archiving (point-in-time recovery)
GRANT REPLICATION SLAVE ON *.* TO 'dumpcat'@'localhost';
-- restores need write privileges (CREATE, DROP, INSERT, ALTER, INDEX, CREATE ROUTINE...)
-- or a separate restore user with ALL PRIVILEGES (PITR replays binlogs: needs
-- SYSTEM_VARIABLES_ADMIN / REPLICATION_APPLIER as well).`,
  mariadb: `CREATE USER 'dumpcat'@'localhost' IDENTIFIED BY 'a_strong_password';
GRANT SELECT, SHOW VIEW, TRIGGER, EVENT, LOCK TABLES, PROCESS, RELOAD,
      BINLOG MONITOR, SHOW DATABASES ON *.* TO 'dumpcat'@'localhost';
-- additionally for mariabackup
GRANT RELOAD, PROCESS, LOCK TABLES, BINLOG MONITOR, CONNECTION ADMIN,
      SLAVE MONITOR ON *.* TO 'dumpcat'@'localhost';
-- additionally for continuous binlog archiving (point-in-time recovery)
GRANT REPLICATION SLAVE ON *.* TO 'dumpcat'@'localhost';
-- restores need write privileges (or a separate restore user with ALL PRIVILEGES;
-- PITR replays binlogs: needs SUPER or BINLOG REPLAY as well).`,
  postgres: `CREATE ROLE dumpcat LOGIN PASSWORD 'a_strong_password';
-- read every table, sequence and schema of every database (PostgreSQL 14+)
GRANT pg_read_all_data TO dumpcat;
-- PostgreSQL 13 and older: make dumpcat the owner of the databases, or GRANT
-- USAGE on every schema and SELECT on every table and sequence, in each database.
-- Roles are saved with their passwords only when the account is a superuser.
-- Restores create databases and own what they restore: use a separate account
CREATE ROLE dumpcat_restore LOGIN CREATEDB CREATEROLE PASSWORD 'another_password';
-- pg_hba.conf must let the DumpCat host (or the agent) in, e.g.
--   host  all  dumpcat,dumpcat_restore  10.0.0.5/32  scram-sha-256`,
  mssql: language==='en' ? `-- Create a dedicated login named dumpcat in SSMS first.
-- Replace shop with the database to back up. Repeat per database.
USE [shop];
CREATE USER [dumpcat] FOR LOGIN [dumpcat];
GRANT BACKUP DATABASE TO [dumpcat];
-- For transaction log backups only:
-- GRANT BACKUP LOG TO [dumpcat];
-- Verify, header checks and restore may need additional permissions.
-- Grant folder access to the SQL Server and backup service accounts.` :
`-- أنشئ أولًا حساب دخول مستقلًا باسم dumpcat من إدارة SQL Server.
-- استبدل shop بالقاعدة المطلوبة وكرّر الأوامر لكل قاعدة.
USE [shop];
CREATE USER [dumpcat] FOR LOGIN [dumpcat];
GRANT BACKUP DATABASE TO [dumpcat];
-- لنسخ سجل المعاملات فقط، أزل علامتي التعليق من الأمر التالي
-- GRANT BACKUP LOG TO [dumpcat];
-- قد تتطلب قراءة الترويسات والتحقق والاستعادة صلاحيات إضافية.
-- تأكد من وصول حسابَي خدمة SQL Server والبرنامج إلى مجلد النسخ.`,
};

// The engine a server form is about.
const isPG = (e) => e === 'postgres';
const isMS = (e) => e === 'mssql';
const PRODUCT = { postgres: 'PostgreSQL', mssql: 'SQL Server' };

const sqlText=(ar,en)=>language==='en'?en:ar;
function sqlFailure(message){
 const d=diagnoseSQL(message,language==='en');
 return html`<div class="alert bad" role="alert" data-sql-error="${d.code}">${icon('alert')}<div><b>${d.title}</b>
 <div style="margin-top:6px">${d.help}</div>
 <details style="margin-top:8px"><summary>${sqlText('التفاصيل التقنية','Technical details')}</summary><div dir="ltr" class="mono small" style="overflow-wrap:anywhere">${message}</div></details></div></div>`;
}

async function discoverSQL(){
 try{return await get('/servers/local-mssql');}catch{return {unavailable:true,instances:[]};}
}

function localGuide(form,s,defaults,found){
 const guide=document.createElement('div');
 guide.className='field full';guide.style.marginBottom='16px';
 setHTML(guide,html`<div class="card-body" style="border:1px solid var(--line);border-radius:12px">
 <label>${sqlText('مثيلات SQL Server على جهاز البرنامج','SQL Server instances on this computer')}</label>
 <div class="inline" style="display:flex;gap:8px;flex-wrap:wrap">
 <select id="sql-instance" style="flex:1;min-width:155px" aria-label="${sqlText('مثيل محلي','Local instance')}"></select>
 <button type="button" class="btn btn-sm" id="sql-refresh">${sqlText('تحديث المثيلات','Refresh instances')}</button></div>
 <div id="sql-advice" role="status" class="help" style="margin-block:8px"></div>
 <label class="check"><input type="checkbox" id="win-auth"> ${sqlText('استخدام حساب ويندوز المشغّل للبرنامج أو الخدمة','Use the Windows account running the application or service')}</label>
 <div class="help" id="sql-identity" dir="auto" style="overflow-wrap:anywhere"></div>
 <div class="help" id="sql-policy" style="margin-top:6px"></div>
 </div>`);
 form.prepend(guide);
 const select=guide.querySelector('select'),note=guide.querySelector('#sql-advice'),auth=guide.querySelector('#win-auth');
 const button=guide.querySelector('button'),name=form.elements.namedItem('name');
 const direct=()=>isMS(form.engine.value)&&!form.connect.value;
 let authTouched=false,selected=null,dirty=!!(s||defaults.host||defaults.port),generated='',authUser='',editing=0;
 const hostLocal=()=>['localhost','127.0.0.1','::1','.','(local)',...(found.machine&&form.tls_mode.value!=='verify'?[found.machine.toLowerCase()]:[])].includes(form.host.value.trim().toLowerCase().split('\\')[0]);
 auth.checked=form.username.value==='@windows';
 function sync(){
  guide.hidden=!direct()||(!found.windows&&!found.unavailable);
  const valid=direct()&&hostLocal();
  const identity=guide.querySelector('#sql-identity');
  identity.textContent=valid&&found.account?sqlText('حساب التشغيل — ','Running as — ')+found.account:'';
  guide.querySelector('#sql-policy').textContent=valid&&form.tls_mode.value===''?sqlText('تشفير تلقائي. يبدأ الاتصال بـ TLS 1.2 أو أحدث، مع توافق مشفّر للإصدارات القديمة المسجّلة على هذا الجهاز.','Auto encryption starts with TLS 1.2 or newer. Encrypted compatibility is limited to registered local legacy instances.'):'';
  form.tls_mode.options[0].textContent=isMS(form.engine.value)?sqlText('تلقائي (مشفّر)','Automatic (encrypted)'):'Client default';
  if(!valid)auth.checked=false;
  auth.disabled=!valid;
  form.username.readOnly=form.password.disabled=auth.checked;
  if(auth.checked){
   if(form.username.value!=='@windows')authUser=form.username.value;
   form.username.value='@windows';form.password.value='';
  }else if(form.username.value==='@windows')form.username.value=authUser;
 }
 function describe(v){
  if(v.state==='listening')return `${v.name} · ${v.host} · ${v.port}${v.dynamic?sqlText(' (ديناميكي)',' (dynamic)'):''}`;
  return `${v.name} · ${({disabled:sqlText('TCP/IP معطّل','TCP/IP disabled'),stopped:sqlText('الخدمة متوقفة','Service stopped'),closed:sqlText('المنفذ لا يستجيب','Port not responding')})[v.state]||sqlText('المنفذ غير معروف','Unknown port')}`;
 }
 function advice(v){
  if(!v){
   note.textContent=found.unavailable?sqlText('تعذّرت قراءة المثيلات. أدخل بيانات الاتصال أو أعد المحاولة.','Could not load instances. Enter settings or retry.'):
    !found.instances?.length?sqlText('لم يظهر مثيل محلي. تحقّق من تثبيت SQL Server أو أدخل بيانات الخادم البعيد.','No local SQL instance detected. Check installation or enter a remote server.'):
    sqlText('اختر المثيل المطلوب أو أدخل عنوان الخادم والمنفذ يدويًا.','Choose an instance or enter the host and port manually.');return;
  }
  const code=({stopped:'SQL_SERVICE_STOPPED',disabled:'SQL_TCP_DISABLED',closed:'SQL_TCP_CLOSED'})[v.state];
  if(code){const d=diagnoseSQL(code,language==='en');note.textContent=`${v.service} • ${d.title}. ${d.help}`;return;}
  if(v.state!=='listening'){note.textContent=sqlText('تعذّرت قراءة المنفذ. راجع TCP/IP في SQL Server Configuration Manager أو أدخل المنفذ يدويًا.','Check TCP/IP in SQL Server Configuration Manager or enter a port manually.');return;}
  note.textContent=sqlText('المنفذ يستجيب. اضغط «اختبار الاتصال» للتحقق من الحساب وصلاحيات النسخ.','TCP is reachable. Test the connection to check the account and backup permissions.');
 }
 function choose(v,apply){
  selected=null;advice(v);
  for(const id of ['test','save']){
   const btn=form.closest('.modal')?.querySelector('#'+id);
   if(btn&&(!btn.disabled||btn.dataset.sqlBlocked)){
    btn.disabled=!!v&&v.state!=='listening';
    if(btn.disabled)btn.dataset.sqlBlocked='1';else delete btn.dataset.sqlBlocked;
   }
  }
  if(!v||v.state!=='listening'){sync();return;}
  if(apply){
   form.host.value=v.host;form.port.value=v.port;
   if(!name.value||name.value===generated){generated='SQL Server · '+v.name;name.value=generated;}
   if(!authTouched&&!s&&!defaults.username&&!form.password.value&&form.username.value==='dumpcat'&&hostLocal())auth.checked=true;
  }
  if(autoTarget(v)&&v.host===form.host.value&&String(v.port)===form.port.value)selected=v;
  sync();
 }
 function refresh(initial=false){
  const list=found.instances||[];
  setHTML(select,html`<option value="">${sqlText('إدخال يدوي أو خادم بعيد','Manual or remote server')}</option>${list.map((v,i)=>html`<option value="${i}">${describe(v)}</option>`)}`);
  const existing=s&&initial&&s.port===0&&list.find(v=>autoTarget(v)?.host.toLowerCase()===s.host.toLowerCase());
  const match=selected&&list.find(v=>v.name===selected.name&&v.host===selected.host);
  const v=existing||match||(!dirty&&direct()&&(localChoice(list)||(list.length===1?list[0]:null)));
  if(v&&direct()){
   select.value=String(list.indexOf(v));choose(v,true);
  }else{choose(null,false);}
 }
 select.onchange=()=>{editing++;dirty=true;choose(select.value===''?null:found.instances[Number(select.value)],true);form.querySelector('#test-result').textContent='';};
 button.onclick=()=>busy(button,async()=>{const rev=editing;const next=await discoverSQL();if(rev!==editing)return;found=next;form.querySelector('#test-result').textContent='';refresh();});
 form.tls_mode.addEventListener("change",sync);
 auth.onchange=()=>{authTouched=true;sync();};
 for(const field of [form.host,form.port])field.addEventListener('input',()=>{editing++;dirty=true;selected=null;select.value='';choose(null,false);});
 for(const field of [form.engine,form.connect])field.addEventListener('change',()=>{
  editing++;
  if(!direct()&&selected){
   if(name.value===generated)name.value='';
   if(field===form.engine&&form.port.value===String(selected.port))form.port.value='';
   selected=null;
  }
  if(!direct())choose(null,false);else sync();
 });
 refresh(true);
 function offerLogin(box){
  if(!auth.checked||!direct()||!box.querySelector('[data-sql-error="windows"],[data-sql-error="login"]'))return;
  const change=document.createElement('button');
  change.type='button';change.id='sql-use-login';change.className='btn btn-sm';
  change.textContent=sqlText('الدخول بحساب SQL Server','Use a SQL Server login');
  change.onclick=()=>{
   auth.checked=false;authTouched=true;sync();
   if(!s&&!defaults.username&&form.username.value==='dumpcat')form.username.value='';
   box.textContent='';form.username.focus();form.username.select();
  };
  box.append(change);
 }
 return {refresh,offerLogin,apply(d){if(direct()&&selected&&d.host===selected.host&&d.port===selected.port)Object.assign(d,autoTarget(selected));}};
}

function lanGuide(form,s,known){
 const local=form.firstElementChild, panel=document.createElement('div');
 const saved=splitLAN(s?.host);
 const hosts=[...new Set(known.filter(v=>isMS(v.engine)&&!v.agent_id&&!v.wg_peer_id).map(v=>splitLAN(v.host)?.host||v.host?.split('\\')[0]).filter(x=>x&&!['localhost','127.0.0.1','::1','(local)','.'].includes(x)))];
 panel.className='field full';panel.style.marginBottom='12px';
 setHTML(panel,html`<div class="tabs" style="margin-bottom:12px">
 <button type="button" id="sql-direct" class="active">${sqlText('محلي أو يدوي','Local or manual')}</button>
 <button type="button" id="sql-lan">${sqlText('خادم داخل الشبكة','LAN server')}</button></div>
 <div id="lan-panel" class="card-body hidden" style="border:1px solid var(--line);border-radius:12px">
 <label for="lan-host">${sqlText('اسم الخادم أو عنوانه الخاص','Server name or private IP')}</label>
 <div style="display:flex;gap:8px;flex-wrap:wrap">
 <input id="lan-host" list="lan-known" dir="ltr" type="text" autocomplete="off" maxlength="253" placeholder="SQL01 / 192.168.1.20" style="flex:1;min-width:150px">
 <datalist id="lan-known">${hosts.map(x=>html`<option value="${x}"></option>`)}</datalist>
 <button type="button" class="btn btn-sm" id="lan-refresh">${sqlText('تحديث المثيلات','Refresh instances')}</button></div>
 <label for="lan-instance" style="margin-top:12px">${sqlText('المثيل ومنفذ TCP','Instance and TCP port')}</label>
 <select id="lan-instance" dir="ltr"></select>
 <div id="lan-advice" role="status" class="help" style="margin-block:10px"></div>
 <button type="button" id="lan-manual" class="btn btn-sm">${sqlText('إدخال المنفذ يدويًا','Enter port manually')}</button>
 <div class="help" style="margin-top:8px">${sqlText('استخدم حساب SQL Server. يتطلب الاتصال TLS 1.2 أو أحدث. اختر التحقق من الشهادة للتأكد من هوية الخادم.','Use a SQL login and TLS 1.2 or newer. Choose certificate verification to validate server identity.')}</div>
 </div>`);
 form.prepend(panel);
 const el=id=>panel.querySelector('#'+id);
 const input=el('lan-host'),instances=el('lan-instance'),note=el('lan-advice'),refresh=el('lan-refresh');
 const name=form.elements.namedItem('name'),result=form.querySelector('#test-result');
 const disabled=form.tls_mode.querySelector('option[value="disabled"]');
 let active=false,revision=0,items=[],selected=null,expected='',generated='',loading=false;
 const eligible=()=>isMS(form.engine.value)&&!form.connect.value;
 const current=()=>input.value.trim();
 const field=(k)=>form[k].closest('.field');
 function ready(){
  const locked=active&&(!selected||loading);
  for(const id of ['test','save']){
   const btn=form.closest('.modal').querySelector('#'+id);
   if(locked){btn.disabled=true;btn.dataset.lanBlocked='1';}
   else if(btn.dataset.lanBlocked){delete btn.dataset.lanBlocked;if(!btn.dataset.sqlBlocked)btn.disabled=false;}
  }
  refresh.disabled=loading||!current();
  instances.disabled=loading||items.length===0;
 }
 function invalidate(){
  revision++;loading=false;selected=null;items=[];
  setHTML(instances,html`<option value="">—</option>`);
  result.textContent='';
  note.textContent=sqlText('أدخل اسم خادم واحد أو اختر خادمًا محفوظًا. تُقرأ المثيلات عبر SQL Server Browser دون بيانات الدخول.','Enter one server or choose a saved host. SQL Browser discovery uses no credentials.');
  ready();
 }
 function choose(v){
  selected=v||null;
  result.textContent='';
  if(v){
   expected=v.name;
   instances.value=String(items.indexOf(v));
   if(!name.value||name.value===generated){generated=current()+' · '+v.name;name.value=generated;}
   note.textContent=sqlText('سيُحدّث البرنامج المنفذ عند الاتصال بهذا المثيل. اضغط «اختبار الاتصال» للتحقق من الحساب.','The port is resolved on each new connection. Test the login before saving.');
  }else{
   note.textContent=expected?diagnoseSQL('SQL_LAN_INSTANCE',language==='en').help:sqlText('اختر المثيل المطلوب من القائمة.','Choose the intended instance.');
  }
  ready();
 }
 async function discover(){
  if(!active||!current()||loading)return;
  const host=current(),seq=++revision;
  loading=true;selected=null;items=[];ready();result.textContent='';
  note.textContent=sqlText('جارٍ طلب المثيلات من الخادم…','Requesting SQL instances…');
  let response;
  try{response=await post('/servers/lan-mssql',{host});}
  catch(e){response={error:e.message};}
  if(!active||seq!==revision||host!==current()||!form.isConnected)return;
  loading=false;
  items=response.ok?response.instances:[];
  setHTML(instances,html`<option value="">${sqlText('اختر مثيلًا','Choose an instance')}</option>${items.map((x,i)=>html`<option value="${i}">${x.name} · TCP ${x.port}</option>`)}`);
  if(!items.length){
   const d=diagnoseSQL(response.error||'SQL_LAN_BROWSER',language==='en');
   note.textContent=d.title+' — '+d.help;ready();return;
  }
  choose(chooseLAN(items,expected));
 }
 function mode(on,manual=false){
  active=on;
  if(!manual)clearSecrets();
  local.style.display=on?'none':'';
  el('sql-direct').classList.toggle('active',!on);
  el('sql-lan').classList.toggle('active',on);
  el('lan-panel').classList.toggle('hidden',!on);
  field('host').classList.toggle('hidden',on);
  field('port').classList.toggle('hidden',on);
  disabled.disabled=on;
  if(on){
   const prior=form.host.value.trim().split('\\')[0];
   if(!input.value&&!['127.0.0.1','localhost','::1','(local)','.'].includes(prior))input.value=prior;
   if(name.value.startsWith('SQL Server · ')&&!s)name.value='';
   form.host.value='';form.port.value='';
   if(form.tls_mode.value!=='verify')form.tls_mode.value='required';
  }else{
   form.host.value=manual?current():'127.0.0.1';
   form.port.value=manual&&selected?selected.port:'';
   if(!manual&&name.value===generated)name.value='';
  }
  form.host.dispatchEvent(new Event('input',{bubbles:true}));
  if(!on&&!manual&&form.tls_mode.value==='required'&&!s&&!defaults.tls_mode)form.tls_mode.value='';
  if(on&&!s&&form.username.value==='dumpcat')form.username.value='';
  invalidate();
  if(on){if(current())discover();else input.focus();}
  else if(manual)form.port.focus();
 }
 function route(){
  panel.classList.toggle('hidden',!eligible());
  if(!eligible()&&active)mode(false);
 }
 function clearSecrets(){form.password.value='';form.restore_password.value='';}
 input.oninput=()=>{expected='';clearSecrets();invalidate();};
 input.onchange=()=>{if(!loading)discover();};
 input.onkeydown=e=>{if(e.key==='Enter'){e.preventDefault();discover();}};
 refresh.onclick=discover;
 instances.onchange=()=>{clearSecrets();choose(instances.value===''?null:items[Number(instances.value)]);};
 el('sql-direct').onclick=()=>{if(active)mode(false);};
 el('sql-lan').onclick=()=>{if(!active)mode(true);};
 el('lan-manual').onclick=()=>mode(false,true);
 form.engine.addEventListener('change',route);
 form.connect.addEventListener('change',route);
 route();
 if(saved&&eligible()){input.value=saved.host;expected=saved.name;mode(true);}
 return {apply(d){
  if(!active)return;
  if(!eligible()||loading||!selected||!current())throw new Error('SQL_LAN_INSTANCE');
  Object.assign(d,lanPayload(current(),selected,d.tls_mode));
 }};
}

function infoView(res,msTest=false) {
  if(!res.ok&&msTest)return sqlFailure(res.error);
  if (!res.ok) return html`<div class="alert bad">${icon('alert')}<div><b>${tr("Connection failed:")}</b> ${res.error}</div></div>`;
  const i = res.info;
  const user = i.databases.filter((d) => !d.system);
  const pg = isPG(i.engine);
  const ms = isMS(i.engine);
  return html`
    <div class="alert good" style="margin-bottom:14px">${icon('check')}<div>${tr("Connected —")} <b>${pg ? 'PostgreSQL ' : ms ? (i.edition || 'SQL Server') + ' ' : ''}${i.version}</b> ${i.version_comment ? html`<span class="muted">(${i.version_comment})</span>` : ''}</div></div>
    ${ms&&i.sql_compatibility?html`<div class="alert" data-sql-compat style="margin-bottom:12px">${icon('lock')} ${sqlText('اتصال محلي مشفّر بوضع التوافق القديم. يُنصح بتحديث SQL Server لدعم TLS 1.2 أو أحدث.','Encrypted local legacy connection. Update SQL Server for TLS 1.2 or higher.')}</div>`:''}
    <div class="kv" style="margin-bottom:14px">
      ${ms ? html`<div>${tr("Server")}</div><div>${i.hostname} · ${i.platform}</div>
        <div>${tr("Service account")}</div><div class="mono small">${i.service_account || html`<span class="muted">not visible to this account (VIEW SERVER STATE)</span>`}</div>
        <div>${tr("Backup folder")}</div><div class="mono small">${i.backup_dir || html`<span class="muted">—</span>`}${i.backup_dir_via ? html` <span class="muted">· ${i.backup_dir_via}</span>` : ''}</div>
        <div>${tr("Data files")}</div><div class="mono small">${i.datadir || '—'}</div>
        <div>${tr("Compression")}</div><div>${i.backup_compression ? 'Available in this edition' : 'Not in this edition: DumpCat compresses'}</div>
        <div>${tr("Replication")}</div><div>${i.is_replica ? 'Secondary replica of an availability group' : 'Primary'}</div>
        <div>${tr("Current login")}</div><div class="mono small">${i.current_user}${i.grants && i.grants.length ? html` <span class="muted">(${i.grants.join(', ')})</span>` : ''}</div>`
    : pg ? html`<div>${tr("Cluster / address")}</div><div>${i.hostname}</div>
        <div>${tr("Data directory")}</div><div class="mono small">${i.datadir || html`<span class="muted">not readable by this account</span>`}</div>
        <div>${tr("WAL level")}</div><div>${i.wal_level || '—'}</div>
        <div>${tr("Replication")}</div><div>${i.is_replica ? 'This is a standby' : 'Primary'}${i.read_only ? ' · default_transaction_read_only' : ''}</div>
        <div>${tr("Current role")}</div><div class="mono small">${i.current_user}${i.grants && i.grants.length ? html` <span class="muted">(${i.grants.join(', ')})</span>` : ''}</div>`
    : html`<div>${tr("Flavor")}</div><div>${i.flavor}</div><div>${tr("Hostname")}</div><div>${i.hostname}</div>
        <div>${tr("Datadir")}</div><div class="mono small">${i.datadir}</div>
        <div>Binlog</div><div>${i.log_bin ? `on (${i.binlog_format})` : 'off'}${i.gtid_mode ? ' · GTID: ' + i.gtid_mode : ''}</div>
        <div>${tr("Replication")}</div><div>${i.is_replica ? 'This is a replica' : 'Not a replica'}${i.read_only ? ' · read_only' : ''}</div>
        <div>${tr("Current user")}</div><div class="mono small">${i.current_user}</div>`}
      <div>${tr("Uptime")}</div><div>${fmtDur(i.uptime)}</div>
      <div>${tr("Total data")}</div><div>${fmtBytes(i.total_bytes)} · ${user.length} database(s)</div>
    </div>
    ${i.backup_dir_error ? html`<div class="alert bad" style="margin-bottom:14px">${icon('alert')}<div><b>${tr("Backup folder:")}</b> ${ms?sqlText('راجع صلاحيات القراءة والكتابة ومسار المجلد لحساب الخدمة والبرنامج.','Check the folder path and both service accounts.'):''} ${i.backup_dir_error}</div></div>` : ''}
    ${res.support ? html`<div class="section-title">${tr("Backup methods")}</div>
      ${res.support.map((s) => html`<div class="alert ${s.ok ? 'good' : 'warn'}">${icon(s.ok ? 'check' : 'alert')}<div><b>${s.method === 'physical' ? 'Physical (xtrabackup/mariabackup)' : s.method === 'mssql_native' ? 'Native backup (BACKUP DATABASE)' : s.method}</b> — ${s.message}</div></div>`)}` : ''}
    ${i.warnings && i.warnings.length ? html`<div class="section-title" style="margin-top:14px">${tr("Notes")}</div>${i.warnings.map((w) => html`<div class="alert warn">${icon('alert')}<div>${w}</div></div>`)}` : ''}
    ${user.length ? html`<div class="section-title" style="margin-top:14px">${tr("Databases")}</div><div class="table-wrap" style="max-height:300px;overflow:auto"><table class="table"><thead><tr><th>${tr("Name")}</th><th class="right">${tr("Size")}</th><th class="right">${tr("Tables")}</th><th>${pg ? 'Encoding · locale' : ms ? 'Recovery model · collation' : 'Charset'}</th></tr></thead><tbody>
      ${user.map((d) => html`<tr><td><b>${d.name}</b>${d.non_innodb ? html` <span class="badge warn" title="Non-InnoDB tables">${d.non_innodb} non-InnoDB</span>` : ''}</td><td class="right num">${fmtBytes(d.size_bytes)}</td><td class="right num">${d.tables}</td><td class="small">${ms ? html`<span class="${d.recovery_model === 'SIMPLE' ? 'badge warn' : ''}">${d.recovery_model}</span> · ${d.collation}` : d.charset}${pg && d.collation ? ' · ' + d.collation : ''}</td></tr>`)}</tbody></table></div>` : ''}`;
}

// Ways to reach a server: directly, through an agent or a WireGuard peer.
async function loadRoutes() {
  const [agents, wgd] = await Promise.all([get('/agents').then((r) => r.items).catch(() => []), get('/wireguard').catch(() => null)]);
  return { agents, peers: wgd ? wgd.peers : [], wgOn: !!(wgd && wgd.state.running) };
}
const routeOf = (s) => (s.agent_id ? `agent:${s.agent_id}` : s.wg_peer_id ? `wg:${s.wg_peer_id}` : '');
function findRoute(routes, value) {
  const [kind, id] = (value || '').split(':');
  if (kind === 'agent') { const a = routes.agents.find((x) => x.agent.id === +id); return a ? { kind, a } : null; }
  if (kind === 'wg') { const p = routes.peers.find((x) => x.peer.id === +id); return p ? { kind, p } : null; }
  return null;
}

// Help under the Connect select: where the address is seen from.
function connectHelp(rt, wgOn, engine) {
  const pg = isPG(engine);
  if (isMS(engine)) {
    if (!rt) return html`DumpCat connects to the address below (TCP; <span class="mono">host\\INSTANCE</span> with an empty port asks the SQL Server Browser). SQL Server writes its backups on its own disk: see <b>${tr("Backup folder")}</b> below.`;
    if (rt.kind === 'wg') return html`DumpCat connects through its built-in WireGuard: enter the SQL Server host's WireGuard address <span class="mono">${rt.p.peer.address}</span> and the instance's TCP port. The backup folder must be shared with the DumpCat host (below).`;
    const fo = agentFolder(rt.a.status);
    return html`The agent opens the connection: enter the address <b>as seen from the agent host</b>, usually 127.0.0.1 port 1433; the agent must allow it (<span class="mono">-allow 127.0.0.1:1433</span>). An agent started with <span class="mono">--allow-mssql-dir</span> and SQL Server's backup folder moves the backup files: enter that folder below and leave <b>${tr("As DumpCat sees it")}</b> empty. Otherwise share the folder with the DumpCat host.
      <div style="margin-top:6px">${rt.a.status.online ? html`<span class="badge good">${icon('check')}${tr("Online")}</span>${rt.a.status.hostname ? ` on ${rt.a.status.hostname}` : ''}` : html`<span class="badge warn">${icon('alert')}${tr("Offline")}</span> start the agent on the database host`}</div>
      ${fo ? html`<div style="margin-top:6px">${tr("SQL Server backup folder:")} <span class="badge ${fo.ok ? 'good' : fo.off ? '' : 'warn'}">${fo.ok ? html`<span class="mono">${fo.short}</span>` : fo.short}</span> <span class="muted">${fo.detail}</span></div>` : ''}`;
  }
  if (!rt) return html`DumpCat connects to the address below. If the database host accepts no inbound connections, add an <a href="#/agents">agent</a> or a <a href="#/wireguard">${tr("WireGuard peer")}</a> on it.`;
  if (rt.kind === 'wg') {
    const { peer: p, status: st } = rt.p;
    return html`DumpCat connects through its built-in WireGuard: enter the database host's WireGuard address <span class="mono">${p.address}</span>${p.networks.length ? html` or an address in <span class="mono">${p.networks.join(', ')}</span>` : ''}. ${pg ? 'PostgreSQL there must listen on that address (listen_addresses) and let it in (pg_hba.conf).' : 'MySQL there must listen on that address. Physical backups are not available through WireGuard.'}
      <div style="margin-top:6px">${!wgOn ? html`<span class="badge warn">${icon('alert')}${tr("WireGuard is off")}</span> turn it on on the <a href="#/wireguard">WireGuard</a> page` : st.online ? html`<span class="badge good">${icon('check')}${tr("Connected")}</span> ${st.endpoint ? `from ${st.endpoint}` : ''}` : html`<span class="badge warn">${icon('alert')}${tr("Not connected")}</span> start WireGuard on the database host`}</div>`;
  }
  const st = rt.a.status;
  const ph = agentPhysical(st);
  return html`The agent opens the connection: enter the address <b>as seen from the agent host</b>, usually 127.0.0.1 port ${pg ? '5432' : '3306'} or a socket${pg ? html` directory. The agent must allow it (<span class="mono">-allow 127.0.0.1:5432</span>).` : html`. Physical backups run on that host when the agent is started with <span class="mono">--allow-physical</span>.`}
    <div style="margin-top:6px">${st.online ? html`<span class="badge good">${icon('check')}${tr("Online")}</span>${st.hostname ? ` on ${st.hostname}` : ''} — may connect to <span class="mono">${st.allow.join(', ')}</span>` : html`<span class="badge warn">${icon('alert')}${tr("Offline")}</span> start the agent on the database host`}</div>
    ${ph && !pg ? html`<div style="margin-top:6px">${tr("Physical backups:")} <span class="badge ${ph.ok ? 'good' : ph.off ? '' : 'warn'}">${ph.short}</span> <span class="muted">${ph.detail}</span></div>` : ''}`;
}

// An agent that moves SQL Server's backup files (--allow-mssql-dir) names their folder.
function prefillFolder(form, rt) {
  const fo = rt && rt.kind === 'agent' && rt.a.status.caps && rt.a.status.caps.mssql;
  if (isMS(form.engine.value) && fo && fo.dir && !form.backup_dir.value.trim() && !form.backup_dir_local.value.trim()) form.backup_dir.value = fo.dir;
}

function serverForm(s = {}, routes = { agents: [], peers: [], wgOn: false }, engs = []) {
  const v = (k, d = '') => s[k] ?? d;
  const cur = routeOf(s);
  const rt = findRoute(routes, cur);
  const engine = engineOf(engs, s.engine).engine;
  const pg = isPG(engine);
  const ms = isMS(engine);
  return html`<form id="srv-form" autocomplete="off">
  ${!s.id ? html`<div class="alert info" style="margin-bottom:14px">${icon('shield')}<div>Use a dedicated, least-privilege database account for backups (not root or postgres).
    <button type="button" class="btn btn-sm" id="show-grant" style="margin-left:4px">${tr("Show the SQL to create it")}</button></div></div>` : ''}
  <div class="form-grid">
    <div class="field"><label class="req">${tr("Display name")}</label><input type="text" name="name" value="${v('name')}" required placeholder="e.g. db-prod-01"></div>
    <div class="field"><label for="srv-engine">${tr("Database engine")}</label><select name="engine" id="srv-engine">${engs.map((e) => html`<option value="${e.engine}" ${e.engine === engine ? 'selected' : ''}>${e.label}</option>`)}</select>
      ${s.id ? html`<div class="help">${tr("A server with jobs or drills keeps its engine.")}</div>` : ''}</div>
    <div class="field full"><label>${tr("Connect")}</label><select name="connect"><option value="">${tr("Directly from DumpCat")}</option>
      ${routes.agents.length ? html`<optgroup label="Agents">${routes.agents.map(({ agent: a, status: st }) => html`<option value="agent:${a.id}" ${cur === `agent:${a.id}` ? 'selected' : ''}>Through agent: ${a.name}${st.online ? '' : ' (offline)'}</option>`)}</optgroup>` : ''}
      ${routes.peers.length ? html`<optgroup label="WireGuard">${routes.peers.map(({ peer: p, status: st }) => html`<option value="wg:${p.id}" ${cur === `wg:${p.id}` ? 'selected' : ''}>Through WireGuard: ${p.name} (${p.address})${!routes.wgOn ? ' — WireGuard off' : st.online ? '' : ' (not connected)'}</option>`)}</optgroup>` : ''}</select>
      <div class="help" id="connect-help">${connectHelp(rt, routes.wgOn, engine)}</div></div>
    <div class="field"><label>${tr("Host")}</label><input type="text" name="host" value="${v('host', '127.0.0.1')}" placeholder="${ms ? 'sql01.example.com or sql01\\SQLEXPRESS' : '127.0.0.1 or db.example.com'}"></div>
    <div class="field"><label>${tr("Port")}</label><input type="number" name="port" value="${v('port', engineOf(engs, engine).default_port)||''}" min="1" max="65535"></div>
    <div class="field full ${ms ? 'hidden' : ''}" id="socket-field"><label>${tr("Unix socket")} <span class="muted" id="socket-note">(optional — used when host is localhost${pg ? '; the socket directory' : ''})</span></label><input type="text" name="socket" value="${v('socket')}" placeholder="${pg ? '/var/run/postgresql' : '/var/run/mysqld/mysqld.sock'}"></div>
    <div class="field"><label class="req">${tr("User")}</label><input type="text" name="username" value="${v('username', 'dumpcat')}" required autocomplete="off">
      <div class="help ${ms ? '' : 'hidden'}" id="user-help">${tr("A SQL Server login, or")} <span class="mono">DOMAIN\\user</span> ${tr("for Windows authentication (NTLM).")}</div></div>
    <div class="field"><label>${tr("Password")}</label><input type="password" name="password" placeholder="${s.has_password ? '•••••• saved — leave blank to keep' : ''}" autocomplete="new-password">
      <div class="help">Stored encrypted with AES-256-GCM; never appears on a command line.</div></div>
    <div class="field ${pg || ms ? 'hidden' : ''}" id="flavor-field"><label>${tr("Server flavor")}</label><select name="flavor">${[['auto', 'Auto-detect'], ['mysql', 'MySQL'], ['percona', 'Percona Server'], ['mariadb', 'MariaDB']].map(([a, b]) => html`<option value="${a}" ${v('flavor', 'auto') === a ? 'selected' : ''}>${b}</option>`)}</select></div>
    <div class="field"><label>TLS</label><select name="tls_mode">${[['', 'Client default'], ['disabled', tr("Disabled")], ['required', sqlText('مطلوب دون فحص الشهادة','Required (no certificate check)')], ['verify', sqlText('مطلوب مع التحقق من الشهادة','Required + verify certificate')]].map(([a, b]) => html`<option value="${a}" ${v('tls_mode') === a ? 'selected' : ''}>${b}</option>`)}</select></div>
    <div class="field full ${v('tls_mode') === 'verify' ? '' : 'hidden'}" id="ca-field"><label>${tr("CA certificate (PEM)")}</label><textarea name="ca_cert" rows="3">${v('ca_cert')}</textarea></div>
  </div>
  <details class="adv ${ms ? '' : 'hidden'}" id="folder-box" style="margin-top:14px" open><summary>${tr("Backup folder (SQL Server writes its backups on its own host)")}</summary>
    <div class="help" style="margin-bottom:10px">BACKUP DATABASE writes on the SQL Server host. DumpCat reads each file from this folder, stores it on the job's storages and deletes it; restores pass through it the other way. When DumpCat runs on the SQL Server host the two paths are the same: leave the second one empty. Otherwise share the folder (an SMB share, or a mount on Linux) and enter how DumpCat sees it — or connect through an agent started with <span class="mono">--allow-mssql-dir</span> on the SQL Server host, which moves the files: then the second path stays empty.</div>
    <div class="form-grid">
      <div class="field"><label>${tr("As SQL Server sees it")}</label><input type="text" name="backup_dir" value="${v('backup_dir')}" placeholder="empty: the instance's default backup folder">
        <div class="help">e.g. <span class="mono">D:\\Backup\\DumpCat</span>, <span class="mono">\\\\nas\\sql-backup</span>, <span class="mono">/var/opt/mssql/dumpcat</span>. SQL Server's service account needs Modify permission there.</div></div>
      <div class="field"><label>${tr("As DumpCat sees it")}</label><input type="text" name="backup_dir_local" value="${v('backup_dir_local')}" placeholder="empty: the same path">
        <div class="help">e.g. <span class="mono">\\\\sql01\\DumpCat$</span> (Windows), <span class="mono">/mnt/sql01-backup</span> (Linux, a CIFS mount); empty through an agent with <span class="mono">--allow-mssql-dir</span>. "Test connection" checks that both name the same folder.</div></div>
    </div></details>
  <details class="adv" style="margin-top:14px" ${s.restore_username ? 'open' : ''}><summary>${tr("Separate account for restores (recommended)")}</summary>
    <div class="help" style="margin-bottom:10px" id="restore-help">${restoreHelp(engine)}</div>
    <div class="form-grid">
      <div class="field"><label>${tr("Restore user")}</label><input type="text" name="restore_username" value="${v('restore_username')}" autocomplete="off"></div>
      <div class="field"><label>${tr("Restore password")}</label><input type="password" name="restore_password" placeholder="${s.has_restore_password ? '•••••• saved — leave blank to keep' : ''}" autocomplete="new-password"></div>
    </div></details>
  <details class="adv ${(rt && rt.kind === 'wg') || pg || ms ? 'hidden' : ''}" id="physical-box" style="margin-top:14px"><summary>For physical backup/restore (DumpCat on the database server itself, or an agent with --allow-physical)</summary>
    <div class="form-grid">
      <div class="field"><label>${tr("Datadir")}</label><input type="text" name="datadir" value="${v('datadir')}" placeholder="auto-detected from @@datadir"></div>
      <div class="field ${rt ? 'hidden' : ''}" data-local><label>systemd service name</label><input type="text" name="service_name" value="${v('service_name')}" placeholder="mysql / mariadb / mysqld"></div>
      <div class="field ${rt ? 'hidden' : ''}" data-local><label>${tr("OS user that owns the datadir")}</label><input type="text" name="os_user" value="${v('os_user')}" placeholder="mysql"></div>
    </div></details>
  <div class="field" style="margin-top:14px"><label>${tr("Notes")}</label><input type="text" name="notes" value="${v('notes')}"></div>
  <div id="test-result" style="margin-top:14px"></div>
  <details class="adv" id="grant-box" style="margin-top:14px"><summary>${tr("SQL to create a least-privilege backup user")}</summary>
    <div class="tabs" style="margin-bottom:8px"><button type="button" class="${pg || ms ? '' : 'active'}" data-grant="mysql">MySQL / Percona</button><button type="button" data-grant="mariadb">MariaDB</button><button type="button" class="${pg ? 'active' : ''}" data-grant="postgres">PostgreSQL</button><button type="button" class="${ms ? 'active' : ''}" data-grant="mssql">SQL Server</button></div>
    <pre class="code" id="grant-sql">${GRANT_SQL[pg ? 'postgres' : ms ? 'mssql' : 'mysql']}</pre><button type="button" class="btn btn-sm" id="copy-grant" style="margin-top:8px">${icon('copy')}${tr("Copy")}</button>
  </details></form>`;
}

function restoreHelp(engine) {
  if (isMS(engine)) return 'Keep the backup login read-only; restores use a login that may create databases (dbcreator) — to replace an existing database it must own it, or be sysadmin. Leave blank to use the account above.';
  return isPG(engine)
    ? 'Keep the backup account read-only; restores use an account that may create databases (CREATEDB) and, to restore roles, CREATEROLE — or a superuser. Leave blank to use the account above.'
    : 'Keep the backup user read-only; restores use a user with write privileges (CREATE, DROP, INSERT, ALTER, CREATE ROUTINE, EVENT, TRIGGER… or ALL PRIVILEGES). Leave blank to use the account above.';
}

// Add/edit dialog. The restore form uses it too, to add a target instance
// without leaving the page; onSaved receives the saved server. defaults
// presets a new server (e.g. its engine).
export async function openServerForm(s, onSaved, defaults = {}, known = []) {
  const [routes, engs, found] = await Promise.all([loadRoutes(), engines(), discoverSQL()]);
  if(!s&&!defaults.engine&&!defaults.host&&(found.windows||found.instances?.length)&&engs.some(x=>isMS(x.engine)))defaults={...defaults,engine:'mssql'};
  const m = modal({
    title: s ? `Edit server: ${s.name}` : tr("Add database server"), size: 'lg', body: serverForm(s || defaults, routes, engs),
    footer: html`<button class="btn" id="test">${icon('zap')}${tr("Test connection")}</button><span style="flex:1"></span><button class="btn" data-close>${tr("Cancel")}</button><button class="btn btn-primary" id="save">${icon('check')}${tr("Save")}</button>`,
  });
  const form = m.el.querySelector('#srv-form');
  const local=localGuide(form,s,defaults,found);
  const lan=lanGuide(form,s,known);
  const payload = () => {
    const d = formData(form);
    const [kind, id] = (d.connect || '').split(':');
    delete d.connect;
    d.agent_id = kind === 'agent' ? +id : 0;
    d.wg_peer_id = kind === 'wg' ? +id : 0;
    if (s) d.id = s.id;
    local.apply(d);
    lan.apply(d);
    return d;
  };
  const showGrant = (key) => {
    m.el.querySelectorAll('[data-grant]').forEach((x) => x.classList.toggle('active', x.dataset.grant === key));
    m.el.querySelector('#grant-sql').textContent = GRANT_SQL[key];
  };
  // the engine decides the port, the flavor field, physical backups and the help
  form.engine.addEventListener('change', () => {
    const e = form.engine.value;
    const pg = isPG(e);
    const ms = isMS(e);
    const ports = engs.map((x) => String(x.default_port));
    if (!form.port.value || ports.includes(form.port.value)) form.port.value = engineOf(engs, e).default_port;
    m.el.querySelector('#flavor-field').classList.toggle('hidden', pg || ms);
    m.el.querySelector('#socket-field').classList.toggle('hidden', ms);
    m.el.querySelector('#folder-box').classList.toggle('hidden', !ms);
    m.el.querySelector('#user-help').classList.toggle('hidden', !ms);
    form.host.placeholder = ms ? 'sql01.example.com or sql01\\SQLEXPRESS' : '127.0.0.1 or db.example.com';
    form.socket.placeholder = pg ? '/var/run/postgresql' : '/var/run/mysqld/mysqld.sock';
    m.el.querySelector('#socket-note').textContent = `(optional — used when host is localhost${pg ? '; the socket directory' : ''})`;
    m.el.querySelector('#restore-help').textContent = restoreHelp(e);
    const rt = findRoute(routes, form.connect.value);
    setHTML(m.el.querySelector('#connect-help'), connectHelp(rt, routes.wgOn, e));
    prefillFolder(form, rt);
    m.el.querySelector('#physical-box').classList.toggle('hidden', (!!rt && rt.kind === 'wg') || pg || ms);
    showGrant(pg ? 'postgres' : ms ? 'mssql' : 'mysql');
    local.refresh();
  });
  form.connect.addEventListener('change', () => {
    const rt = findRoute(routes, form.connect.value);
    setHTML(m.el.querySelector('#connect-help'), connectHelp(rt, routes.wgOn, form.engine.value));
    // through an agent the backup tool runs on the database host; replacing
    // its datadir (service, owner) only works where DumpCat runs
    m.el.querySelector('#physical-box').classList.toggle('hidden', (!!rt && rt.kind === 'wg') || isPG(form.engine.value) || isMS(form.engine.value));
    m.el.querySelectorAll('[data-local]').forEach((f) => f.classList.toggle('hidden', !!rt));
    prefillFolder(form, rt);
    // through WireGuard the host is the peer's VPN address, not localhost
    if (rt && rt.kind === 'wg' && ['', '127.0.0.1', 'localhost', '::1'].includes(form.host.value.trim())) form.host.value = rt.p.peer.address;
    local.refresh();
  });
  form.tls_mode.addEventListener('change', () => m.el.querySelector('#ca-field').classList.toggle('hidden', form.tls_mode.value !== 'verify'));
  on(m.el, 'click', '[data-grant]', (e, b) => showGrant(b.dataset.grant));
  m.el.querySelector('#copy-grant').onclick = () => copyText(m.el.querySelector('#grant-sql').textContent);
  on(m.el, 'click', '#show-grant', () => {
    const g = m.el.querySelector('#grant-box');
    g.open = true;
    g.scrollIntoView({ behavior: 'smooth', block: 'start' });
  });
  form.addEventListener('input',()=>{form.querySelector('#test-result').textContent='';});
  m.el.querySelector('#test').onclick = (e) => busy(e.currentTarget, async () => {
    const box = m.el.querySelector('#test-result');
    const ms=isMS(form.engine.value);
    try { setHTML(box, infoView(await post('/servers/test', payload()),ms)); }
    catch (er) { setHTML(box, ms?sqlFailure(er.message):html`<div class="alert bad">${icon('alert')}<div>${er.message}</div></div>`); }
    if(ms){local.offerLogin(box);box.scrollIntoView({block:'nearest'});}
  });
  bindModalForm(form, m.el.querySelector('#save'), async () => {
    const saved = s ? await put(`/servers/${s.id}`, payload()) : await post('/servers', payload());
    m.close();
    toast(tr("Server saved"));
    await onSaved(saved);
  });
}

export async function render(ctx) {
  const { el, query } = ctx;
  let [list, routes] = await Promise.all([get('/servers'), loadRoutes()]);
  const routeBadge = (s) => {
    const rt = findRoute(routes, routeOf(s));
    if (!rt) return '';
    if (rt.kind === 'wg') {
      const up = routes.wgOn && rt.p.status.online;
      return html` <a class="badge ${up ? 'outline' : 'warn'}" href="#/wireguard" title="${up ? 'Through WireGuard' : 'Through WireGuard (not connected)'}">${icon('shield')}${rt.p.peer.name}</a>`;
    }
    return html` <a class="badge ${rt.a.status.online ? 'outline' : 'warn'}" href="#/agents" title="${rt.a.status.online ? 'Through agent' : 'Through agent (offline)'}">${icon('link')}${rt.a.agent.name}</a>`;
  };
  const draw = () => {
    setHTML(el, html`
      <div class="page-head"><div><h1>${tr("Database servers")}</h1><div class="sub">${tr("The MySQL, MariaDB, Percona, PostgreSQL and SQL Server servers to back up")}</div></div>
        ${canOperate() ? html`<button class="btn btn-primary" id="add">${icon('plus')}${tr("Add server")}</button>` : ''}</div>
      <div class="card"><div class="table-wrap">${list.length ? html`<table class="table"><thead><tr><th>${tr("Name")}</th><th>${tr("Connection")}</th><th>${tr("Version")}</th><th class="hide-sm">${tr("User")}</th><th class="hide-sm">${tr("Notes")}</th><th></th></tr></thead><tbody>
        ${list.map((s) => html`<tr><td><b>${s.name}</b></td><td class="mono small">${s.socket && (!s.host || s.host === 'localhost') ? s.socket : s.port ? `${s.host}:${s.port}` : (s.host||'').replace(/^lan:/,'')}${s.tls_mode && s.tls_mode !== 'disabled' ? html` <span class="badge outline">${icon('lock')}TLS</span>` : ''}${routeBadge(s)}</td>
          <td>${PRODUCT[s.engine] ? html`<span class="badge outline">${PRODUCT[s.engine]}</span> ` : ''}${s.version || html`<span class="muted">unknown</span>`}</td><td class="hide-sm">${s.username}</td><td class="hide-sm muted">${s.notes}</td>
          <td class="actions"><button class="btn btn-sm" data-info="${s.id}">${icon('eye')}${tr("Check")}</button>
            ${canOperate() ? html`<button class="btn btn-sm btn-ghost btn-icon" data-edit="${s.id}" title="${tr("Edit")}">${icon('edit')}</button><button class="btn btn-sm btn-ghost btn-icon" data-del="${s.id}" title="${tr("Delete")}">${icon('trash')}</button>` : ''}</td></tr>`)}
      </tbody></table>` : empty(tr("No servers yet. Add your first MySQL, MariaDB, PostgreSQL or SQL Server server."), 'database')}</div></div>`);
  };
  draw();
  const reload = async () => {
    [list, routes] = await Promise.all([get('/servers'), loadRoutes()]);
    draw();
  };

  const openForm = (s) => openServerForm(s, reload, {}, list);

  on(el, 'click', '#add', () => openForm(null));
  on(el, 'click', '[data-edit]', async (e, b) => openForm(await get(`/servers/${b.dataset.edit}`)));
  // #/servers?edit=<id>: where an AI assistant sends the user to enter a password (MCP never takes one)
  if (query.edit && canOperate() && list.some((x) => x.id === +query.edit)) openForm(await get(`/servers/${+query.edit}`));
  on(el, 'click', '[data-del]', async (e, b) => {
    const s = list.find((x) => x.id === +b.dataset.del);
    if (!(await confirmBox({ title: tr("Delete server"), message: html`${tr("Delete server")} <b>${s.name}</b>? (Existing backups are kept.)`, danger: true, okText: tr("Delete") }))) return;
    try { await del(`/servers/${s.id}`); toast(tr("Deleted")); await reload(); } catch (er) { toastErr(er); }
  });
  on(el, 'click', '[data-info]', async (e, b) => {
    const s = list.find((x) => x.id === +b.dataset.info);
    const m = modal({ title: `Check: ${s.name}`, size: 'lg', body: html`<div class="loading-page">${icon('loader', 'spin')}${tr("Connecting…")}</div>`, footer: html`<button class="btn" data-close>${tr("Close")}</button>` });
    try { setHTML(m.body, infoView(await get(`/servers/${s.id}/info`),isMS(s.engine))); } catch (er) { setHTML(m.body, isMS(s.engine)?sqlFailure(er.message):html`<div class="alert bad">${icon('alert')}<div>${er.message}</div></div>`); }
    reload();
  });
}
