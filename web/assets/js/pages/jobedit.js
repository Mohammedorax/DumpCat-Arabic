import {bindSchedule,scheduleField} from '../schedule.js';
const tx=(ar,en)=>language==='ar'?ar:en;
import { tr, language } from '../locale.js';
import { get, post, put } from '../api.js';
import { html, raw, setHTML, icon, on, $, $$, fmtBytes, fmtDate, fmtDur, toast, busy, debounce, describeCron, validate, formError, statusBadge } from '../ui.js';
import { navigate, isAdmin, canOperate, setTitle, setLeaveGuard } from '../app.js';
import { backBtn, engines, engineOf, methodOf } from '../components.js';

export const title = tr("Backup job");

const DEFAULT_JOB = {
  name: '', server_id: 0, method: 'mysqldump', db_mode: 'all', databases: [], exclude_tables: [],
  schedule: '0 2 * * *', incr_schedule: '', compression: 'zstd', compression_level: 0,
  encrypt: false, threads: 4,
  options: {
    single_file: false, routines: true, triggers: true, events: true, include_users: true, record_binlog: false, gtid_purged: 'OFF',
    chunk_rows: 500000, long_query_guard: 60, lock_mode: '', ftwrl_wait_timeout: 60, slave_info: false, safe_slave_backup: false,
    low_priority: true, stream_upload: false, verify_after: true, verify_mode: 'one', bwlimit: '', extra_args: '', pre_command: '', post_command: '',
    binlog_archive: false, binlog_rotate_minutes: 15, max_age_hours: 0,
    copy_only: false, native_compression: '', verify_only: true, compare_content: false,
  },
  retention: { keep_last: 7, keep_days: 0, keep_daily: 0, keep_weekly: 0, keep_monthly: 0 },
  targets: [], enabled: true, notify_success: false, notify_failure: true, timeout_minutes: 0,
};


// the second schedule: incrementals (physical MySQL) or differentials (SQL Server)
const SECOND = {
  incremental: { label: tr("Incremental schedule"), help: 'Incrementals copy only the data pages changed since the previous backup — fast and small. Restore = full + incremental chain.' },
  differential: { label: tr("Differential schedule"), help: 'Differentials copy only the extents changed since the last full backup — the newer the full, the smaller. Restore = the full backup + one differential.' },
};

// The method cards of an engine (from its driver).
const methodCards = (eng, current) => html`${eng.methods.map((m) => html`<label class="radio-card ${current === m.id ? 'selected' : ''}">
  <input type="radio" name="method" value="${m.id}" ${current === m.id ? 'checked' : ''}>
  <div class="rc-title">${icon(m.icon)}${m.id==='mssql_native'?tx('نسخ SQL Server الأصلي',m.title):m.title}</div><div class="rc-desc">${m.id==='mssql_native'?tx('ينشئ الخادم نسخة كاملة أو تفاضلية بصيغة BAK، ثم يحفظها البرنامج في الوجهات المحددة.',m.description):m.description}</div><div class="rc-meta" data-support="${m.id}"></div></label>`)}`;

// What "All databases" leaves out, and how excluded tables are named, per engine.
const DB_HELP = {
  mysql: '"All" excludes system schemas (mysql, sys, information_schema, performance_schema). Users &amp; grants are backed up separately (option below).',
  postgres: '"All" excludes the template databases (template0, template1). Roles are backed up separately (option below).',
  mssql: '"All" excludes the system databases (master, model, msdb, tempdb): pick master, model or msdb under "Only selected databases" to back them up too (tempdb never). Logins are server objects, not part of a database backup.',
};
// Section 8: what archiving the server's log means per engine
const LOG_TEXT = {
  mysql: {
    label: tr("Continuous binlog archiving"),
    help: 'OraxBAK streams the server\'s binary logs (mysqlbinlog --raw --stop-never, as a replication client) and stores every closed binlog — compressed and encrypted like the backups — on this job\'s storages. A restore can then stop at any moment: a time, a binlog position or just before a GTID. Retention removes binlogs older than the oldest kept backup.',
    rotate: 'Close &amp; upload the current binlog after (minutes)',
    rotateHelp: 'Bounds how much could be lost if this server disappears: once the current binlog holds transactions this long, OraxBAK runs FLUSH BINARY LOGS (needs RELOAD) so it is uploaded. 0 = only when the server rotates it (max_binlog_size). Changes not uploaded yet are also kept in the OraxBAK staging folder.',
    reqs: 'Requirements: <code>log_bin</code> and <code>server_id</code> on the server; the backup user needs <code>REPLICATION SLAVE</code> and <code>REPLICATION CLIENT</code> (MariaDB: <code>BINLOG MONITOR</code>); <code>mysqlbinlog</code>/<code>mariadb-binlog</code> on the OraxBAK host. mysqldump jobs then always record the binlog position. Binlogs contain changes to <b>every</b> database of the server.',
  },
  postgres: {
    label: tr("Continuous WAL archiving"),
    help: 'OraxBAK streams the server\'s WAL (pg_receivewal, through a replication slot of this job) and stores every completed segment — compressed and encrypted like the backups — on this job\'s storages. A restore can then stop at any moment: a time, a restore point or a WAL position. Retention removes WAL older than the oldest kept backup.',
    rotate: 'Close &amp; upload the current WAL segment after (minutes)',
    rotateHelp: 'Bounds how much could be lost if this server disappears: once the current segment holds commits this long, OraxBAK runs pg_switch_wal() (a superuser, or GRANT EXECUTE ON FUNCTION pg_switch_wal() TO the account) so it is uploaded. 0 = only when the segment is full. Changes not uploaded yet are also kept in the OraxBAK staging folder.',
    reqs: 'Requirements: <code>wal_level</code> replica (the default) or logical; the backup account needs the <code>REPLICATION</code> attribute and a <code>replication</code> line in <code>pg_hba.conf</code>; <code>pg_receivewal</code> on the OraxBAK host. The replication slot <b>keeps WAL on the server</b> whenever OraxBAK is not receiving it: set <code>max_slot_wal_keep_size</code> to bound it. Turning archiving off, disabling or deleting the job drops the slot.',
  },
  mssql: {
    label: tr("Scheduled transaction log backups"),
    help: 'OraxBAK runs BACKUP LOG for every database of this job on a schedule and stores each log backup — compressed and encrypted like the backups — on this job\'s storages. A restore can then stop at any moment: a time, a marked transaction or an LSN (RESTORE … WITH STOPAT / STOPATMARK). Log backups also let SQL Server reuse the space of its transaction log. Retention removes log backups older than the oldest kept backup.',
    rotate: 'Back up the log every (minutes)',
    rotateHelp: 'Bounds how much could be lost if this server disappears. 0 = every 15 minutes. "Close now" on the archive page takes one at once. Keep it below the lag alert of Settings (30 minutes by default).',
    reqs: 'Requirements: the databases use the <code>FULL</code> (or <code>BULK_LOGGED</code>) recovery model and have a full backup (DumpCat\'s, or any other); the account may back up the log (<code>db_backupoperator</code>). <b>Only one tool may take log backups</b> of a database: a log backup made elsewhere (a maintenance plan, another backup tool) breaks DumpCat\'s chain — PITR stops at the gap until the next full backup. SIMPLE databases are skipped (a warning in the archive log).',
  },
};

if(language==='ar'){
 DB_HELP.mssql='يتجاوز خيار «الكل» قواعد النظام. أضف master وmodel وmsdb يدويًا عند الحاجة. لا يمكن نسخ tempdb. حسابات الدخول على مستوى الخادم لا تدخل في نسخة القاعدة.';
 DB_HELP.mysql='اختر القواعد المطلوب نسخها. يمكنك استثناء جداول محددة.';
 DB_HELP.postgres='اختر القواعد المطلوبة وحدّد الجداول المستثناة عند الحاجة.';
}
const EXCL_HELP = {
  mssql: html`Exclude tables`,
  mysql: html`${tx("الجداول المستثناة، جدول في كل سطر بصيغة ","Exclude tables (one per line, as ")}<code>database.table</code>${tx(" ",")")}`,
  postgres: html`${tx("الجداول المستثناة، جدول في كل سطر بصيغة ","Exclude tables (one per line, as ")}<code>database.table</code> ${tr("or")} <code>database.schema.table</code>${tx(" ",")")}`,
};

export async function render(ctx) {
  const { el, params, query } = ctx;
  if (!canOperate()) { setHTML(el, html`<div class="alert warn">${icon('lock')}<div>${tr("You have read-only access.")}</div></div>`); return; }
  const editing = params.id ? +params.id : 0;
  const [servers, storages, engs] = await Promise.all([get('/servers'), get('/storages'), engines()]);
  let job = structuredClone(DEFAULT_JOB);
  if(!editing&&!query.clone)job.threads=0;
  let hasPass = false;
  if (editing || query.clone) {
    const src = (await get(`/jobs/${editing || query.clone}`)).job;
    job = { ...job, ...src, options: { ...job.options, ...src.options }, retention: { ...job.retention, ...src.retention } };
    hasPass = !!src.has_passphrase;
    if (!editing) { job.name = src.name + ' (copy)'; delete job.id; hasPass = false; job.encrypt = false; }
  }
  if (!job.server_id && servers.length) job.server_id = servers[0].id;
  const engineOfServer = (id) => engineOf(engs, (servers.find((s) => s.id === id) || {}).engine);
  let eng = engineOfServer(job.server_id);
  // a new job on a server of another engine starts with that engine's first method
  if (!eng.methods.some((m) => m.id === job.method)) job.method = eng.methods[0].id;
  if (!job.targets.length && storages.length === 1) job.targets = [{ storage_id: storages[0].id, retention: null }];
  const infoCache = {};

  const titleText = editing ? `Edit job: ${job.name}` : tr("New backup job");
  setTitle([{ label: tr("Backup jobs"), href: '#/jobs' }, titleText]);
  const SECTIONS = [['sec-general', tr("General")], ['sec-db', tr("Databases")], ['sec-schedule', tr("Schedule")], ['sec-compress', tr("Compression")],
    ['sec-storage', tr("Storage")], ['sec-retention', tr("Retention")], ['sec-advanced', tr("Advanced")], ['sec-binlog', tx('السجلات والاستعادة إلى وقت محدد','Log & PITR')], ['sec-notify', tr("Notifications")]];
  const tgt = (id) => job.targets.find((t) => t.storage_id === id);
  const o = job.options;
  // jobs saved before verify_mode only have verify_after (it checked every copy)
  const verifyMode = ['off', 'one', 'all'].includes(o.verify_mode) ? o.verify_mode : (o.verify_after ? 'all' : 'off');
  const r = job.retention;
  const num = (name, value, attrs = '') => html`<input type="number" name="${name}" value="${value}" ${raw(attrs)}>`;
  const checksAr={
  "stream_upload": [
    "الإرسال مباشرة إلى التخزين البعيد",
    "يقلّل الحاجة إلى مساحة مؤقتة. تأكد من استقرار الشبكة."
  ],
  "verify_only": [
    "فحص النسخة على SQL Server قبل نقلها (VERIFYONLY)",
    "يفحص قابلية قراءة النسخة مع التحقق من بصمتها. يظل اختبار الاستعادة الكامل مهمًا."
  ],
  "copy_only": [
    "نسخة كاملة مستقلة (COPY_ONLY)",
    "لا تغيّر أساس النسخ التفاضلية لخطة أخرى. سيُعطّل جدول النسخ التفاضلي لهذه المهمة."
  ],
  "notify_failure": [
    "تنبيه عند الفشل"
  ],
  "notify_success": [
    "تنبيه عند النجاح"
  ],
  "slave_info": [
    "حفظ بيانات مزامنة الخادم التابع"
  ],
  "safe_slave_backup": [
    "إيقاف تطبيق التغييرات على الخادم التابع مؤقتًا أثناء النسخ"
  ],
  "low_priority": [
    "أولوية منخفضة",
    "يخفّف تأثير النسخ على الخادم عندما يدعم النظام ذلك."
  ],
  "triggers": [
    "مشغّلات الجداول"
  ],
  "routines": [
    "الإجراءات المخزنة والدوال"
  ],
  "single_file": [
    "ملف واحد لكل قواعد البيانات",
    "يضمن أخذ لقطة متّسقة عبر القواعد."
  ],
  "record_binlog": [
    "حفظ موضع سجل التغييرات (binlog / GTID)",
    "يُستخدم عند استعادة التغييرات التي حدثت بعد النسخة."
  ]
};
  const chk = (name, checked, label, help = '') => html`<label class="check"><input type="checkbox" name="${name}" ${checked ? 'checked' : ''}><span>${tx(checksAr[name]?.[0]??label,label)}${help ? html`<span class="help">${tx(checksAr[name]?.[1]??help,help)}</span>` : ''}</span></label>`;

  setHTML(el, html`
    <div class="page-head">${backBtn('#/jobs')}<div><h1>${titleText}</h1></div></div>
    <nav class="jump" aria-label="Form sections">${SECTIONS.map(([id, l]) => html`<button type="button" class="jump-link" data-jump="${id}">${l}</button>`)}</nav>
    ${!servers.length || !storages.length ? html`<div class="alert warn" style="margin-bottom:16px">${icon('alert')}<div>${tr("You need at least one")} <a href="#/servers">${tr("database server")}</a> ${tr("and one")} <a href="#/storages">${tr("storage")}</a> ${tr("before creating a job.")}</div></div>` : ''}
    <form id="job-form" autocomplete="off">
      <div class="card" id="sec-general"><div class="card-head"><h2>${tx("1. عام","1. General")}</h2></div><div class="card-body">
        <div class="form-grid">
          <div class="field"><label class="req">${tr("Job name")}</label><input type="text" name="name" value="${job.name}" required placeholder="e.g. shop-prod nightly"></div>
          <div class="field"><label class="req">${tr("Database server")}</label>
            <div class="inline"><select name="server_id">${servers.map((s) => html`<option value="${s.id}" ${s.id === job.server_id ? 'selected' : ''}>${s.name} (${s.engine === 'postgres' ? 'PostgreSQL · ' : s.engine === 'mssql' ? 'SQL Server · ' : ''}${s.host || s.socket}${s.agent_id ? ' via agent' : s.wg_peer_id ? ' via WireGuard' : ''}${s.version ? ' · ' + s.version : ''})</option>`)}</select>
            <button type="button" class="btn" id="load-info" title="Check server">${icon('refresh')}</button></div>
            <div class="help" id="server-msg"></div></div>
        </div>
        <div class="section-title" style="margin-top:18px">${tr("Backup method")}</div>
        <div class="radio-cards" id="methods">${methodCards(eng, job.method)}</div>
      </div></div>

      <div class="card" id="sec-db"><div class="card-head"><h2>${tx("2. قواعد البيانات المطلوب نسخها","2. Databases to back up")}</h2></div><div class="card-body">
        <div class="btn-group" style="margin-bottom:12px">
          ${[['all', tr("All databases")], ['include', tr("Only selected databases")], ['exclude', tx('كل القواعد عدا المحددة','All except selected databases')]].map(([v, l]) => html`<label class="check" style="margin-right:16px"><input type="radio" name="db_mode" value="${v}" ${job.db_mode === v ? 'checked' : ''}><span>${l}</span></label>`)}
        </div>
        <div class="help" style="margin-bottom:10px" id="db-help">${raw(DB_HELP[eng.engine] || DB_HELP.mysql)}</div>
        <div id="db-list" class="db-pick hidden"></div>
        <div class="field ${eng.engine === 'mssql' ? 'hidden' : ''}" style="margin-top:14px" id="excl-field"><label id="excl-label">${EXCL_HELP[eng.engine] || EXCL_HELP.mysql}</label>
          <textarea name="exclude_tables" rows="3" placeholder="shop.audit_log&#10;shop.sessions">${job.exclude_tables.join('\n')}</textarea>
          <div class="help">${tx('يمكن استثناء جداول التخزين المؤقت والسجلات الكبيرة عند عدم الحاجة إليها.',"Useful for skipping very large log/cache tables that don't need backing up.")}</div></div>
      </div></div>

      <div class="card" id="sec-schedule"><div class="card-head"><h2>${tx('٣. مواعيد النسخ','3. Schedule')}</h2>
        <button id="suggest-times" type="button" class="btn btn-sm">${tx('استخدام المواعيد المقترحة','Use suggested times')}</button></div><div class="card-body">
        <div class="form-grid">
          <div class="field" id="main-time">${scheduleField('schedule',job.schedule,tr('Backup'))}
            <div class="help">${tx('اختر وقتًا يقلّ فيه استخدام الخادم. تتبع المواعيد توقيت الإعدادات.','Choose a quiet time. Times use the zone in Settings.')}</div></div>
          <div class="field" id="incr-field">${scheduleField('incr_schedule',job.incr_schedule,tr('Differential schedule'))}
            <div class="help" id="incr-desc"></div></div>
        </div>
      </div></div>

      <div class="card" id="sec-compress"><div class="card-head"><h2>${tx("4. الضغط والتشفير","4. Compression & encryption")}</h2></div><div class="card-body">
        <div class="form-grid">
          <div class="field full" data-for="mssql_native">
            <label for="sql-archive">${tx('بعد اكتمال نسخ القواعد','When all database backups finish')}</label>
            <select id="sql-archive" name="sql_bundle">
              <option value="">${tx('حفظ كل قاعدة في ملف مستقل','Keep a separate file per database')}</option>
              <option value="zip" ${o.sql_bundle==='zip'?'selected':''}>${tx('أرشيف ZIP واحد لكل القواعد المحددة','One ZIP for all selected databases')}</option>
              <option value="7z" ${o.sql_bundle==='7z'?'selected':''}>${tx('أرشيف 7z واحد لكل القواعد المحددة','One 7z for all selected databases')}</option>
            </select>
            <div id="bundle-options" class="hidden" style="margin-top:12px">
              ${chk('sql_cleanup', o.sql_bundle ? o.sql_cleanup : true, tx('حذف ملفات BAK المؤقتة بعد التحقق من جميع الوجهات','Delete temporary BAKs after verifying every destination'))}
              <div class="help">${tx('يقرأ البرنامج النسخة من كل وجهة ويفحص بصمة كل ملف قبل الحذف. يحتاج ذلك مساحة مؤقتة وقد يستهلك بيانات عند التخزين السحابي. احتفظ بملف manifest.json بجانب الأرشيف للاستعادة.', 'Every destination is read back and each file checked. Allow temporary space and cloud traffic. Keep manifest.json with the archive for restore.')}</div>
              <div class="help">${tx('عند الفشل أو تعطيل الحذف تبقى ملفات BAK في مجلد SQL Server. كلمة المرور تحمي الأرشيف النهائي فقط.', 'On failure or with cleanup off, native BAKs remain in the SQL Server backup folder. The password protects only the final archive.')}</div>
              <button type="button" class="btn btn-sm" data-jump="sec-notify">${tx('تخصيص إشعارات النتيجة','Configure result notifications')}</button>
            </div>
          </div>
          <div class="field" id="single-compression"><label>${tr("Compression")}</label><select name="compression">
            <option value="zstd" ${job.compression === 'zstd' ? 'selected' : ''}>${tx('Zstandard · سريع وموصى به','zstd (recommended — fast, good ratio)')}</option>
            <option value="gzip" ${job.compression === 'gzip' ? 'selected' : ''}>${tx('Gzip · متوافق مع معظم الأنظمة','gzip (multi-threaded, widely compatible)')}</option>
            <option value="none" ${job.compression === 'none' ? 'selected' : ''}>${tr("No compression")}</option></select></div>
          <div class="field"><label>${tr("Compression level")}</label><select name="compression_level">
            ${[[0, tx('تلقائي · متوازن','Default (balanced)')], [1, tx('الأسرع','Fastest')], [3, tx('ضغط أعلى','Better compression')], [4, tx('أقصى ضغط · أبطأ','Maximum (slow)')]].map(([v, l]) => html`<option value="${v}" ${job.compression_level === v ? 'selected' : ''}>${l}</option>`)}</select></div>
          <div class="field"><label>${tr("Threads")}</label>${num('threads', job.threads, 'min="0" max="64"')}<div class="help" id="threads-help"></div></div>
          <div class="field"><label>${tr("Timeout (minutes, 0 = no limit)")}</label>${num('timeout_minutes', job.timeout_minutes, 'min="0"')}</div>
          <div class="field full">${chk('encrypt', job.encrypt, tx('تشفير النسخ بكلمة مرور باستخدام age','Encrypt backups (age / ChaCha20-Poly1305, key derived from a passphrase)'), tx('يتم التشفير قبل الإرسال. احتفظ بكلمة المرور لاستعادة البيانات.','Encrypted before leaving the server: not even the cloud provider can read the data.'))}</div>
          <div class="field full" id="pass-field"><label>${tx('كلمة مرور التشفير ','Encryption passphrase ')}${hasPass ? html`<span class="badge good">${icon('check')}${tx("محفوظة","set")}</span>` : ''}</label>
            <input type="password" name="passphrase" placeholder="${hasPass ? tx("اتركها فارغة للاحتفاظ بكلمة المرور الحالية","leave blank to keep the current passphrase") : tx("٨ أحرف على الأقل","at least 8 characters")}" autocomplete="new-password">
            <div class="alert warn" style="margin-top:8px">${icon('alert')}<div>${tx("احفظ كلمة المرور في مكان آمن. فقدانها يمنع الاستعادة. تغييرها يؤثر على النسخ الجديدة فقط. لفك التشفير يدويًا استخدم ","Keep the passphrase safe. Without it you cannot restore. Changes affect only new backups. Manual decryption with ")}<code>dumpcat decode -in file.sql.zst.age</code> ${tr("or")} <code>age -d</code>.</div></div></div>
        </div>
      </div></div>

      <div class="card" id="sec-storage"><div class="card-head"><h2>${tx("5. وجهة الحفظ","5. Storage")}</h2></div><div class="card-body">
        ${storages.length ? html`<div class="help" style="margin-bottom:10px">${tx('اختر وجهة واحدة أو أكثر. يُفضّل حفظ نسخة إضافية خارج الموقع.','Pick one or more (3-2-1 recommended: a local copy for fast restores + a cloud/offsite copy). If a ')}${tx(" عند اختيار مجلد محلي تُحفظ النسخة فيه أولًا ثم تُرفع إلى بقية الوجهات.","local destination is selected, the backup is written there first, then uploaded to the others.")}</div>
        <div class="table-wrap"><table class="table"><thead><tr><th>${tr("Storage")}</th><th>${tr("Retention here (overrides the job policy)")}</th></tr></thead><tbody>
        ${storages.map((s) => { const t = tgt(s.id); const rr = (t && t.retention) || {}; return html`<tr>
          <td><label class="check"><input type="checkbox" name="target" value="${s.id}" ${t ? 'checked' : ''}><span><b>${s.name}</b><span class="help">${s.type_label} · ${s.describe}</span></span></label></td>
          <td><div class="inline" style="gap:6px;max-width:420px"><input type="number" min="0" data-tret="${s.id}" data-k="keep_last" value="${rr.keep_last || ''}" placeholder="${tx("عدد النسخ","last N backups")}" aria-label="${tx("عدد النسخ المحتفظ بها في ","Keep the last N backups on ")}${s.name}" ${t ? '' : 'disabled'}><input type="number" min="0" data-tret="${s.id}" data-k="keep_days" value="${rr.keep_days || ''}" placeholder="${tx("عدد الأيام","N days")}" aria-label="${tx("أيام الاحتفاظ في ","Keep N days on ")}${s.name}" ${t ? '' : 'disabled'}></div></td></tr>`; })}
        </tbody></table></div>` : html`<div class="alert warn">${icon('alert')}<div>${tr("No storage configured yet.")} <a href="#/storages">${tr("Add storage")}</a></div></div>`}
        <div style="margin-top:12px">${chk('stream_upload', o.stream_upload, 'Stream directly to remote storage (no temporary disk writes)', 'Use when the server is short on disk space. Only applies when no local storage is selected. Note: slow uploads keep the snapshot open longer.')}</div>
        <div class="field" style="margin-top:12px;max-width:320px"><label>${tr("Upload bandwidth limit")}</label><input type="text" name="bwlimit" value="${o.bwlimit}" placeholder="${tx("مثل ‎50M، اتركه فارغًا لسرعة غير محدودة","e.g. 50M (50 MiB/s), blank = unlimited")}"></div>
      </div></div>

      <div class="card" id="sec-retention"><div class="card-head"><h2>${tx("6. الاحتفاظ بالنسخ","6. Retention policy")}</h2></div><div class="card-body">
        <div class="help" style="margin-bottom:12px">${tr("A backup is kept if it matches")} <b>${tr("any")}</b>${tx(" قاعدة. إذا كانت جميع القيم صفرًا تبقى النسخ دائمًا. يحتفظ البرنامج بأحدث نسخة وبالأجزاء اللازمة لاستعادتها."," rule. All 0 → keep forever. The newest backup is always kept; incrementals follow their base full backup.")}</div>
        <div class="grid grid-5">
          <div class="field"><label>${tr("Keep last N backups")}</label>${num('keep_last', r.keep_last, 'min="0"')}</div>
          <div class="field"><label>${tr("Keep for N days")}</label>${num('keep_days', r.keep_days, 'min="0"')}</div>
          <div class="field"><label>${tr("Last backup of each day")}</label>${num('keep_daily', r.keep_daily, 'min="0"')}</div>
          <div class="field"><label>${tr("Last backup of each week")}</label>${num('keep_weekly', r.keep_weekly, 'min="0"')}</div>
          <div class="field"><label>${tr("Last backup of each month")}</label>${num('keep_monthly', r.keep_monthly, 'min="0"')}</div>
        </div>
        <div class="help" id="ret-summary" style="margin-top:10px" aria-live="polite"></div>
      </div></div>

      <details class="card adv-card" id="sec-advanced"><summary class="card-head"><h2>${tx("7. خيارات متقدمة","7. Advanced options")}</h2><span class="muted small">${tx("عناصر النسخة وأدواتها وأولويتها والأوامر المرافقة","objects, tool options, priority, hooks")}</span></summary><div class="card-body">
        <div data-users>
          <div class="section-title">${tr("Objects")}</div>
          <div class="checks">
            <div data-for="mysqldump mydumper" style="display:contents">
            ${chk('routines', o.routines, 'Stored procedures & functions')}
            ${chk('triggers', o.triggers, 'Triggers')}
            ${chk('events', o.events, tr("Events"))}
            </div>
            <label class="check"><input type="checkbox" name="include_users" ${o.include_users ? 'checked' : ''}><span id="users-label">${tr("Users & grants (GRANT)")}<span class="help">${tx("تُحفظ في ملف مستقل اسمه ‎_users.sql ويمكن استعادته اختياريًا.","Saved as a separate _users.sql file; restoring it is optional.")}</span></span></label>
          </div>
          <div class="help" data-for="${tx("تتضمن نسخة pg_dump الدوال والمشغلات والعروض والتسلسلات والإضافات.","pg_dump\" style=\"margin-top:6px\">pg_dump always includes functions, triggers, views, sequences and extensions of each database.")}</div>
        </div>
        <div data-for="mysqldump" style="margin-top:14px">
          <div class="section-title">mysqldump</div>
          <div class="checks">
            ${chk('single_file', o.single_file, 'One file for all databases (consistent snapshot across databases)', 'Default is one file per database: restore databases individually, rename them, dump in parallel.')}
            ${chk('record_binlog', o.record_binlog, 'Record binlog/GTID position (--source-data=2)', 'MySQL: needs a very brief FLUSH TABLES WITH READ LOCK at the start. MariaDB: no locking.')}
          </div>
          <div class="field" style="max-width:260px;margin-top:10px"><label>--set-gtid-purged (MySQL)</label><select name="gtid_purged">${['OFF', 'AUTO', 'ON'].map((v) => html`<option ${o.gtid_purged === v ? 'selected' : ''}>${v}</option>`)}</select></div>
        </div>
        <div data-for="mydumper" style="margin-top:14px">
          <div class="section-title">mydumper</div>
          <div class="form-grid">
            <div class="field"><label>${tr("Split tables into chunks of N rows (--rows)")}</label>${num('chunk_rows', o.chunk_rows, 'min="0"')}<div class="help">${tr("Allows parallel dump/restore within a single large table.")}</div></div>
            <div class="field"><label>${tr("Long query guard (seconds)")}</label>${num('long_query_guard', o.long_query_guard, 'min="0"')}<div class="help">${tx("يوقف النسخ عند تجاوز الاستعلام المدة المحدّدة لتجنب استمرار القفل العام.","Abort if a query runs longer than this, so the global lock never hangs.")}</div></div>
            <div class="field full"><label>${tr("Snapshot sync between threads (--sync-thread-lock-mode)")}</label><select name="lock_mode">
              ${[['', tx("AUTO · تلقائي، اختيار وضع القفل المناسب","AUTO — pick the best mode (FTWRL/backup lock held for milliseconds, combined with --trx-tables)")], ['SAFE_NO_LOCK', tx("SAFE_NO_LOCK · دون قفل مع التوقف عند اختلاف اللقطات","SAFE_NO_LOCK — no locking; stops if threads get inconsistent snapshots")], ['GTID', tx("GTID · نسخ دون قفل على Percona Server","GTID — no locking (Percona Server)")], ['NO_LOCK', tx("NO_LOCK · دون قفل، اتساق البيانات غير مضمون","NO_LOCK — no locking, consistency not guaranteed")], ['FTWRL', 'FTWRL'], ['LOCK_ALL', 'LOCK_ALL']].map(([v, l]) => html`<option value="${v}" ${o.lock_mode === v ? 'selected' : ''}>${l}</option>`)}</select>
              <div class="help">${tx("من الإصدار 0.15 فما فوق، يُستخدم القفل في الوضع التلقائي لحظة بدء المعاملات فقط، ثم يجري نسخ InnoDB دون قفل.","Only applies to mydumper ≥ 0.15. By default the lock is held only for the instant the snapshot transactions start; the dump itself runs lock-free (InnoDB).")}</div></div>
          </div>
        </div>
        <div data-for="mssql_native" style="margin-top:14px">
          <div class="section-title">SQL Server</div>
          <div class="checks">
            ${chk('verify_only', o.verify_only, 'Check each backup on the server (RESTORE VERIFYONLY WITH CHECKSUM)', 'SQL Server reads the new file once more before OraxBAK copies it: a backup that would not restore fails the job.')}
            ${chk('compare_content', o.compare_content, language === 'ar' ? 'مقارنة محتوى الجداول في اختبارات الاستعادة' : 'Compare table contents during restore drills', language === 'ar' ? 'يسجّل بصمة بعد النسخ ويقارنها في كل اختبار استعادة. يتطلب قراءة الجداول وصلاحية VIEW DEFINITION. اختر وقتًا هادئًا لأن تعديل البيانات قد يسبب اختلافًا.' : 'Reads every visible row after backup. Requires SELECT and VIEW DEFINITION. Schedule during a quiet period because concurrent changes may cause mismatches.')}
            ${chk('copy_only', o.copy_only, 'Copy-only backups (COPY_ONLY)', 'Leaves the server\'s own backup chain alone, e.g. next to a maintenance plan that takes the differentials. Copy-only jobs take full backups only.')}
          </div>
          <div class="field" style="max-width:420px;margin-top:10px"><label>${tr("Compression by SQL Server")}</label><select name="native_compression">
            ${[['', tx('تلقائي إذا كان الإصدار يدعم الضغط','When the edition has it (Standard, Enterprise, Developer)')], ['on', tx('فرض ضغط SQL Server','Always (WITH COMPRESSION)')], ['off', tx('تولّي البرنامج عملية الضغط','Never: OraxBAK compresses instead')]].map(([v, l]) => html`<option value="${v}" ${(o.native_compression || '') === v ? 'selected' : ''}>${l}</option>`)}</select>
            <div class="help">${tx('لا يعيد البرنامج ضغط ملف ضغطه SQL Server بالفعل. عند عدم توفر ضغط الخادم، يُستخدم إعداد الضغط في هذه المهمة.',"A file SQL Server compressed is stored as it is (OraxBAK does not compress it twice); Express and Web cannot compress, so OraxBAK's compression above applies.")}</div></div>
        </div>
        <div data-for="physical" style="margin-top:14px">
          <div class="section-title">${tr("Physical backup")}</div>
          <div class="form-grid">
            <div class="field"><label>${tr("Max wait for long queries (seconds, --ftwrl-wait-timeout)")}</label>${num('ftwrl_wait_timeout', o.ftwrl_wait_timeout, 'min="0"')}<div class="help">${tx("مهلة انتظار اكتمال الاستعلامات الطويلة لتفادي حجب الكتابة. الصفر يعطّل الانتظار.","During the final brief lock, wait for long queries to finish instead of blocking writes. 0 = off.")}</div></div>
            <div class="field"><div class="checks" style="grid-template-columns:1fr">
              ${chk('slave_info', o.slave_info, 'Record replication info (--slave-info)', 'Use when backing up from a replica to build a new replica.')}
              ${chk('safe_slave_backup', o.safe_slave_backup, 'Pause the SQL thread on the replica (--safe-slave-backup)')}
            </div></div>
          </div>
        </div>
        <div style="margin-top:16px" class="section-title">${tr("General")}</div>
        <div class="checks" data-not="mssql_native">
          ${chk('low_priority', o.low_priority, 'Low priority (nice + ionice)', 'Reduces the impact on the running database.')}
        </div>
        <div class="form-grid" style="margin-top:14px">
          <div class="field full"><label>${tr("Verify integrity after each backup")}</label>
            <select name="verify_mode">${[['one', tx("نسخة واحدة من أقل الوجهات تكلفة، مع تفضيل المجلد المحلي","One copy — the cheapest to read back (a local directory first)")], ['all', tx("جميع النسخ في كل الوجهات، وقد تُحتسب تكلفة تنزيل سحابية","Every copy — reads each storage again (cloud download costs)")], ['off', tx("يدويًا من صفحة النسخ الاحتياطية","Off — verify by hand from the backup page")]]
    .map(([v, l]) => html`<option value="${v}" ${verifyMode === v ? 'selected' : ''}>${l}</option>`)}</select>
            <div class="help">${tx('يقرأ البرنامج الملفات من الوجهة، ويفك التشفير والضغط ثم يفحص بصمة SHA-256 لاكتشاف أي نقص أو تلف.','Reads the files back from storage, decrypts and decompresses them and checks their SHA-256, so a broken or incomplete copy is reported right away instead of at restore time.')}</div></div>
        </div>
        <div class="form-grid" style="margin-top:14px">
          <div class="field full"><label>${tx('خيارات إضافية لأداة النسخ ','Extra arguments for the dump tool ')}${!isAdmin() ? html`<span class="muted">${tx('للمدير فقط','— admin only')}</span>` : ''}</label><input type="text" name="extra_args" value="${o.extra_args}" ${!isAdmin() ? 'disabled' : ''} placeholder="e.g. --skip-definer"><div class="help" id="extra-help">${tx("خيارات خاصة بأداة النسخ للمستخدمين المتقدمين.","Advanced — appended verbatim to the mysqldump/mydumper/xtrabackup/pg_dump command.")}</div></div>
          <div class="field"><label>${tx('أمر قبل بدء النسخ ','Pre-command ')}${!isAdmin() ? html`<span class="muted">${tx('للمدير فقط','— admin only')}</span>` : ''}</label><input type="text" name="pre_command" value="${o.pre_command}" ${!isAdmin() ? 'disabled' : ''} placeholder="/usr/local/bin/before-backup.sh"></div>
          <div class="field"><label>${tr("Post-command")}</label><input type="text" name="post_command" value="${o.post_command}" ${!isAdmin() ? 'disabled' : ''} placeholder="receives DUMPCAT_STATUS, DUMPCAT_DIR..."></div>
        </div>
      </div></details>

      <div class="card" id="sec-binlog"><div class="card-head"><h2>${tx("8. أرشفة السجل والاستعادة إلى وقت محدد","8. Log archiving & point-in-time recovery")}</h2><span class="muted small hidden" id="binlog-na"></span></div><div class="card-body" id="binlog-body">
        <label class="check"><input type="checkbox" name="binlog_archive" ${o.binlog_archive ? 'checked' : ''}><span id="log-label"></span></label>
        <div id="binlog-opts" class="${o.binlog_archive ? '' : 'hidden'}" style="margin-top:12px">
          <div class="form-grid">
            <div class="field"><label for="binlog_rotate_minutes" id="log-rotate"></label>${num('binlog_rotate_minutes', o.binlog_rotate_minutes, 'id="binlog_rotate_minutes" min="0" max="1440"')}
              <div class="help" id="log-rotate-help"></div></div>
            <div class="field"><div class="alert info">${icon('info')}<div id="log-reqs"></div></div></div>
          </div>
        </div>
      </div></div>

      <div class="card" id="sec-notify"><div class="card-head"><h2>${tx("9. التنبيهات والحالة","9. Notifications & status")}</h2></div><div class="card-body">
        <div class="checks">
          ${chk('notify_failure', job.notify_failure, 'Notify on failure')}
          ${chk('notify_success', job.notify_success, 'Notify on success')}
          <div class="help" data-for="mssql_native">${tx('لتلقّي النتيجة على الهاتف، فعّل تنبيهات النسخ المطلوبة في المهمة وقناة ntfy ضمن الإعدادات.', 'For phone delivery, enable the relevant backup events both here and in the ntfy channel settings.')}</div>
          ${chk('enabled', job.enabled, tr("Enable scheduled runs"))}
        </div>
        <div class="form-grid" style="margin-top:14px">
          <div class="field"><label for="max_age_hours">${tr("Max age of the newest backup (hours)")}</label>${num('max_age_hours', o.max_age_hours || 0, 'id="max_age_hours" min="0" max="8784"')}
            <div class="help" id="max-age-help">${tx("الصفر يضبط المهلة تلقائيًا من الجدول.","0 = automatic from the schedule.")}</div></div>
        </div>
        <div class="help" style="margin-top:8px">${tx('اضبط قنوات التنبيه مثل البريد وتيليجرام من قسم التنبيهات.','Notification channels (Email, Telegram, Slack...) are configured on the ')}<a href="#/notifications">${tr("Notifications")}</a>${tx("."," page.")}</div>
      </div></div>

      ${editing ? html`<div class="card" id="sec-drills"><div class="card-head"><h2>${tr("Restore drills")}</h2><a class="btn btn-sm" href="#/drills/new?job=${editing}">${icon('plus')}${tr("New drill")}</a></div>
        <div id="drill-list"><div class="card-body muted small">${tr("Loading…")}</div></div></div>` : ''}

      <div class="sticky-actions">
        <span class="dirty-note" id="dirty-note" aria-live="polite"></span>
        <a class="btn" href="#/jobs">${tr("Cancel")}</a>
        <button class="btn" type="button" id="save-run">${icon('play')}${tr("Save & run now")}</button>
        <button class="btn btn-primary" type="submit">${icon('check')}${tr("Save job")}</button>
      </div>
    </form>`);

  const form = $('#job-form', el);
  const method = () => (form.querySelector('input[name=method]:checked') || {}).value || eng.methods[0].id;
  const serverId = () => +form.server_id.value;
  // another server may be another engine: its own method cards
  const switchEngine = () => {
    const next = engineOfServer(serverId());
    if (next.engine === eng.engine) return;
    eng = next;
    const keep = eng.methods.some((m) => m.id === method()) ? method() : eng.methods[0].id;
    setHTML($('#methods', el), methodCards(eng, keep));
    setHTML($('#db-help', el), raw(DB_HELP[eng.engine] || DB_HELP.mysql));
    setHTML($('#excl-label', el), EXCL_HELP[eng.engine] || EXCL_HELP.mysql);
    $('#excl-field', el).classList.toggle('hidden', eng.engine === 'mssql');
  };

  const suggest=$('#suggest-times',el);
  suggest.onclick=()=>{
    form.schedule.value='0 2 * * *';
    form.incr_schedule.value=method()==='mssql_native'&&!form.copy_only.checked?'0 8,14,20 * * *':'';
    for(const input of [form.schedule,form.incr_schedule])input.dispatchEvent(new Event('input',{bubbles:true}));
  };

  const updateVisibility = () => {
    const m = method();
    const mi = (methodOf(engs, m) || { method: {} }).method;
    $$('.radio-card', el).forEach((c) => c.classList.toggle('selected', c.querySelector('input').checked));
    $('#sec-db', el).classList.toggle('hidden', !!mi.physical);
    $('[data-jump=sec-db]', el).classList.toggle('hidden', !!mi.physical);
    const second = mi.differential ? SECOND.differential : mi.incremental ? SECOND.incremental : null;
    // copy-only backups cannot be the base of a differential
    const noSecond = mi.differential && form.copy_only.checked;
    $('#incr-field', el).classList.toggle('hidden', !second || noSecond);
    if(second){
      $('#incr-field .timer-label',el).textContent=second.label;
      $('#incr-desc',el).textContent=tx(mi.differential?'ينسخ التغييرات منذ آخر نسخة كاملة. للاستعادة تحتاج النسخة الكاملة والتفاضلية المطلوبة.':'ينسخ التغييرات منذ النسخة السابقة. احتفظ بالنسخة الكاملة وجميع الأجزاء التالية لها.',second.help);
    }
    $('#main-time .timer-label',el).textContent=second?tx('موعد النسخ الكامل','Full backup schedule'):tx('موعد النسخ','Backup schedule');
    for(const ctrl of $$('#incr-field input, #incr-field select',el))ctrl.disabled=!second||noSecond;
    $$('[data-for]', el).forEach((d) => d.classList.toggle('hidden', !d.dataset.for.split(' ').includes(m)));
    $$('[data-not]', el).forEach((d) => d.classList.toggle('hidden', d.dataset.not.split(' ').includes(m)));
    $('#extra-help', el).textContent = m === 'mssql_native'
      ? tx('خيارات SQL Server المتقدمة لأمر BACKUP WITH. اترك هذا الحقل فارغًا ما لم تكن تحتاج خيارًا محددًا.','Advanced — more BACKUP … WITH options, e.g. BUFFERCOUNT = 64, MAXTRANSFERSIZE = 4194304.')
      : tx("تُضاف هذه الخيارات كما هي إلى أمر النسخ. اتركها فارغة عند عدم الحاجة إليها.","Advanced — appended verbatim to the mysqldump/mydumper/xtrabackup/pg_dump command.");
    $('[data-users]', el).classList.toggle('hidden', !mi.users);
    if (mi.users) setHTML($('#users-label', el), html`${mi.users}<span class="help">${mi.users_help}</span>`);
    // the driver's log archiver: binlogs (MySQL), WAL (PostgreSQL pg_basebackup)
    let lt = LOG_TEXT[eng.engine] || LOG_TEXT.mysql;
    if(language==='ar'&&eng.engine==='mssql')lt={label:lt.label,help:'تتيح نسخ سجل المعاملات الاستعادة إلى وقت محدد بين النسخ الكاملة.',rotate:'الفاصل بين نسخ السجل بالدقائق',rotateHelp:'الصفر يعني كل ١٥ دقيقة. قلّل الفاصل لتقليل حجم التغييرات المعرضة للفقد.',reqs:'تحتاج إلى نسخة كاملة ونمط استرداد FULL أو BULK_LOGGED وصلاحية نسخ السجل. تُتخطّى قواعد SIMPLE. استخدم أداة واحدة لنسخ السجل حتى لا تنقطع سلسلة الاستعادة.'};
    setHTML($('#log-label', el), html`${lt.label}<span class="help">${lt.help}</span>`);
    setHTML($('#log-rotate', el), raw(lt.rotate));
    $('#log-rotate-help', el).textContent = lt.rotateHelp;
    setHTML($('#log-reqs', el), raw(lt.reqs));
    $('#binlog-body', el).classList.toggle('hidden', !mi.log_archive);
    $('#binlog-na', el).classList.toggle('hidden', !!mi.log_archive);
    $('#binlog-na', el).textContent = eng.engine === 'postgres' ? tx("أرشفة سجل WAL تتطلب طريقة pg_basebackup","WAL archiving needs the pg_basebackup method") : tx("غير متاح لطريقة النسخ المحددة","Not available for this method");
    if (!mi.log_archive) form.binlog_archive.checked = false;
    const bundle = m === 'mssql_native' && !!form.sql_bundle.value;
    $('#bundle-options', el).classList.toggle('hidden', !bundle);
    $('#single-compression', el).classList.toggle('hidden', bundle);
    for (const name of ['verify_only','native_compression','verify_mode','stream_upload']) {
      const control = form.elements.namedItem(name);
      if (!control) continue;
      if (bundle && control.dataset.beforeBundle === undefined) {
        control.dataset.beforeBundle = control.type === 'checkbox' ? String(control.checked) : control.value;
        if (control.type === 'checkbox') control.checked = name === 'verify_only';
        else control.value = name === 'verify_mode' ? 'all' : 'off';
        control.disabled = true;
      } else if (!bundle && control.dataset.beforeBundle !== undefined) {
        if (control.type === 'checkbox') control.checked = control.dataset.beforeBundle === 'true';
        else control.value = control.dataset.beforeBundle;
        delete control.dataset.beforeBundle;
        control.disabled = false;
      }
    }
    const mode = form.querySelector('input[name=db_mode]:checked').value;
    $('#db-list', el).classList.toggle('hidden', mode === 'all');
    $('#pass-field', el).classList.toggle('hidden', !form.encrypt.checked);
    $('#binlog-opts', el).classList.toggle('hidden', !form.binlog_archive.checked);
    if (form.binlog_archive.checked && m === 'mysqldump') form.record_binlog.checked = true;
    $('#threads-help', el).textContent = tx(({
      mssql_native:'عدد قواعد البيانات التي تُنسخ معًا داخل هذه المهمة. تحتاج كل قاعدة إلى مساحة مؤقتة.',
      physical:'عدد الملفات التي تُنسخ معًا داخل المهمة.',
      mydumper:'عدد مسارات قراءة الجداول في الوقت نفسه.',
      mysqldump:'عدد قواعد البيانات التي تُنسخ معًا.'
    })[m]||'عدد الأعمال المتزامنة داخل المهمة، حسب طريقة النسخ.',mi.threads||'')+tx(' الصفر يطبّق الإعداد الافتراضي عند الحفظ. ابدأ بـ ١ أو ٢ لتخفيف الحمل. هذا العدد لا يحدد نسبة المعالج.',' Zero uses the default at save time. Start with 1 or 2 on a busy server.');
  };

  const renderDBs = (info) => {
    const box = $('#db-list', el);
    const dbs = info ? info.databases.filter((d) => !d.system) : [];
    const known = new Set(dbs.map((d) => d.name));
    const extra = job.databases.filter((d) => !known.has(d));
    const sel = new Set(job.databases);
    setHTML(box, html`${!info ? html`<div class="muted small">${tr("Loading databases…")}</div>` : ''}
      ${dbs.map((d) => html`<label class="check"><input type="checkbox" name="db" value="${d.name}" ${sel.has(d.name) ? 'checked' : ''}><span><b>${d.name}</b> <span class="muted small">${fmtBytes(d.size_bytes)} · ${d.tables} tables${d.non_innodb ? html` · <span style="color:var(--warning-ink)">${d.non_innodb} non-InnoDB tables</span>` : ''}${d.recovery_model ? html` · <span title="Recovery model" style="${d.recovery_model === 'SIMPLE' ? 'color:var(--warning-ink)' : ''}">${d.recovery_model}</span>` : ''}</span></span></label>`)}
      ${extra.map((n) => html`<label class="check"><input type="checkbox" name="db" value="${n}" checked><span><b>${n}</b> <span class="muted small">${tx("غير موجودة على الخادم","(not found on server)")}</span></span></label>`)}
      ${info && !dbs.length ? html`<div class="muted">${tr("The server has no user databases.")}</div>` : ''}`);
  };

  const loadInfo = async (force) => {
    const id = serverId();
    const msg = $('#server-msg', el);
    if (!id) return;
    let res = infoCache[id];
    if (!res || force) {
      msg.textContent = tx("جارٍ فحص الاتصال…","Checking connection…");
      try { res = await get(`/servers/${id}/info`); } catch (e) { res = { ok: false, error: e.message }; }
      infoCache[id] = res;
    }
    if (serverId() !== id) return;
    if (!res.ok || !res.info) {
      setHTML(msg, html`<span style="color:var(--critical-ink)">${icon('alert')} ${res.error}</span>`);
      renderDBs({ databases: [] });
      return;
    }
    const i = res.info;
    setHTML(msg, i.engine === 'postgres'
      ? html`${icon('check')} PostgreSQL ${i.version} · ${fmtBytes(i.total_bytes)}${i.is_replica ? ' · standby' : ''}`
      : i.engine === 'mssql'
        ? html`${icon('check')} ${i.edition || 'SQL Server'} ${i.version} · ${fmtBytes(i.total_bytes)}${i.backup_dir ? html` · ${tx("مجلد النسخ","Backup folder")} <span class="mono">${i.backup_dir}</span>` : ''}`
        : html`${icon('check')} ${i.version} · ${fmtBytes(i.total_bytes)} · binlog ${i.log_bin ? 'on' : 'off'}${i.is_replica ? ' · replica' : ''}`);
    for (const s of res.support||[]) {
      const box = el.querySelector(`[data-support="${s.method}"]`);
      if (box) setHTML(box, html`<span class="badge ${s.ok ? 'good' : 'warn'}">${icon(s.ok ? 'check' : 'alert')}${s.ok ? tx('جاهز','Ready') : tx('غير جاهز','Not ready')}</span> <span class="muted">${s.message}</span>`);
    }
    renderDBs(i);
  };

  // what "0" means for the freshness alert of this job
  const maxAgeHelp = (r) => {
    const box = $('#max-age-help', el);
    if(language==='ar'){
      box.textContent=!r?'للتشغيل اليدوي، اختر المدة القصوى قبل التنبيه. الصفر يوقف التنبيه.':r.max_age_seconds?'عند اختيار صفر، يصلك تنبيه إذا مرّت '+Math.ceil(r.max_age_seconds/60)+' دقيقة دون نسخة ناجحة.':'الصفر يحسب المهلة تلقائيًا من الجدول.';return;
    }
    if (!r) box.textContent = 'This job has no schedule: set a max age to be alerted when no backup arrives (e.g. backups started through the API). 0 = no alert.';
    else if (r.max_age_seconds) box.textContent = `0 = automatic: ${fmtDur(r.max_age_seconds)} with this schedule (1.5 × the time between two runs + ${fmtDur(r.grace_seconds)} grace from Settings). Overdue jobs alert the channels that send failures.`;
    else box.textContent = '0 = automatic from the schedule.';
  };
  bindSchedule(form.schedule,maxAgeHelp);
  bindSchedule(form.incr_schedule);

  form.addEventListener('change', (e) => {
    if (e.target.name === 'server_id') { switchEngine(); loadInfo(false); }
    if (e.target.name === 'binlog_archive' && e.target.checked && !+form.binlog_rotate_minutes.value) form.binlog_rotate_minutes.value = 15;
    if (e.target.name === 'db') {
      job.databases = $$('input[name=db]:checked', el).map((x) => x.value);
    }
    updateVisibility();
  });
  $('#load-info', el).onclick = () => loadInfo(true);
  on(el, 'click', '[data-jump]', (e, b) => {
    const sec = el.querySelector('#' + b.dataset.jump);
    if (!sec) return;
    if (sec.tagName === 'DETAILS') sec.open = true;
    sec.scrollIntoView({ behavior: 'smooth', block: 'start' });
    sec.querySelector('input:not([type=hidden]):not([disabled]), select, textarea, summary')?.focus({ preventScroll: true });
  });
  // unsaved-changes guard
  let dirty = false;
  const markDirty = () => { dirty = true; $('#dirty-note', el).textContent = tx("تغييرات لم تُحفظ","Unsaved changes"); };
  form.addEventListener('input', markDirty);
  form.addEventListener('change', (e) => { if (e.isTrusted) markDirty(); });
  setLeaveGuard(() => (dirty ? tx("هناك تغييرات لم تُحفظ. هل تريد المغادرة دون حفظها؟","This job has unsaved changes. Leave without saving?") : null));
  // per-storage overrides only apply to selected storages
  on(el, 'change', 'input[name=target]', (e, c) => {
    $$(`[data-tret="${c.value}"]`, el).forEach((i) => { i.disabled = !c.checked; });
  });
  const retSummary = () => {
    const n = (k) => +form[k].value || 0;
    const parts = [];
    if (language === 'ar') {
      const rules = [
        ['keep_last','أحدث النسخ (العدد #)'],
        ['keep_days','كل النسخ خلال آخر # يومًا'],
        ['keep_daily','نسخة يومية لمدة # يومًا'],
        ['keep_weekly','نسخة أسبوعية لمدة # أسبوعًا'],
        ['keep_monthly','نسخة شهرية لمدة # شهرًا']
      ];
      for (const [key, text] of rules) if (n(key)) parts.push(text.replace('#',n(key).toLocaleString('ar')));
      $('#ret-summary', el).textContent = parts.length ? parts.join(' · ')+'. تُحذف النسخ التي لا تطابق أي قاعدة بعد نجاح النسخ.' : 'تُحفظ جميع النسخ دون حذف تلقائي.';
      return;
    }
    if (n('keep_last')) parts.push(`the last ${n('keep_last')} backup${n('keep_last') === 1 ? '' : 's'}`);
    if (n('keep_days')) parts.push(`everything from the last ${n('keep_days')} day${n('keep_days') === 1 ? '' : 's'}`);
    if (n('keep_daily')) parts.push(`one per day for ${n('keep_daily')} day${n('keep_daily') === 1 ? '' : 's'}`);
    if (n('keep_weekly')) parts.push(`one per week for ${n('keep_weekly')} week${n('keep_weekly') === 1 ? '' : 's'}`);
    if (n('keep_monthly')) parts.push(`one per month for ${n('keep_monthly')} month${n('keep_monthly') === 1 ? '' : 's'}`);
    $('#ret-summary', el).textContent = parts.length ? 'Keeps ' + parts.join(', ') + '. Older backups are deleted after each successful run.' : 'Keeps every backup forever (no automatic deletion).';
  };
  ['keep_last', 'keep_days', 'keep_daily', 'keep_weekly', 'keep_monthly'].forEach((k) => form[k].addEventListener('input', retSummary));
  retSummary();
  updateVisibility();
  renderDBs(null);
  loadInfo(false);
  if (editing) {
    get(`/drills?job_id=${editing}`).then((list) => {
      setHTML($('#drill-list', el), list.length ? html`<div class="table-wrap"><table class="table"><tbody>${list.map(({ drill: d, last_run: lr }) => html`<tr>
          <td><a href="#/drills/${d.id}/edit"><b>${d.name}</b></a><div class="sub">→ ${d.target_server_name} · ${describeCron(d.schedule)}</div></td>
          <td>${lr ? html`<a href="#/drill-runs/${lr.id}">${statusBadge(lr.status)}</a> <span class="muted small">${fmtDate(lr.started_at)}</span>` : html`<span class="muted small">${tr("never run")}</span>`}</td></tr>`)}</tbody></table></div>`
        : html`<div class="card-body help">${tx("لم تُضف اختبارًا لهذه المهمة بعد. يستعيد الاختبار أحدث نسخة على خادم منفصل، ويفحص الجداول والصفوف والشروط ثم يحذف قواعد الاختبار.","No drill tests this job's backups yet. A restore drill restores the newest backup into a sandbox server on a schedule, compares every table and its rows with the backup, runs your checks and drops the copies.")}</div>`);
    }).catch(() => {});
  }

  const collect = () => {
    const f = form;
    const targets = $$('input[name=target]:checked', el).map((c) => {
      const id = +c.value;
      const ret = {};
      $$(`[data-tret="${id}"]`, el).forEach((i) => { if (i.value !== '') ret[i.dataset.k] = +i.value; });
      return { storage_id: id, retention: Object.keys(ret).length ? { keep_last: 0, keep_days: 0, keep_daily: 0, keep_weekly: 0, keep_monthly: 0, ...ret } : null };
    });
    return {
      name: f.name.value.trim(), server_id: serverId(), method: method(),
      db_mode: f.querySelector('input[name=db_mode]:checked').value,
      databases: $$('input[name=db]:checked', el).map((x) => x.value),
      exclude_tables: f.exclude_tables.value.split('\n').map((s) => s.trim()).filter(Boolean),
      schedule: f.schedule.value.trim(), incr_schedule: f.incr_schedule.disabled?'':f.incr_schedule.value.trim(),
      compression: f.compression.value, compression_level: +f.compression_level.value,
      encrypt: f.encrypt.checked, passphrase: f.passphrase.value, threads: +f.threads.value || 0,
      options: {
        single_file: f.single_file.checked, routines: f.routines.checked, triggers: f.triggers.checked, events: f.events.checked,
        include_users: f.include_users.checked, record_binlog: f.record_binlog.checked, gtid_purged: f.gtid_purged.value,
        chunk_rows: +f.chunk_rows.value, long_query_guard: +f.long_query_guard.value, lock_mode: f.lock_mode.value, ftwrl_wait_timeout: +f.ftwrl_wait_timeout.value,
        slave_info: f.slave_info.checked, safe_slave_backup: f.safe_slave_backup.checked, low_priority: f.low_priority.checked,
        stream_upload: f.stream_upload.checked, verify_mode: f.verify_mode.value, verify_after: f.verify_mode.value !== 'off', bwlimit: f.bwlimit.value.trim(),
        extra_args: f.extra_args.value.trim(), pre_command: f.pre_command.value.trim(), post_command: f.post_command.value.trim(),
        binlog_archive: f.binlog_archive.checked, binlog_rotate_minutes: +f.binlog_rotate_minutes.value, max_age_hours: +f.max_age_hours.value || 0,
        sql_bundle: method()==='mssql_native' ? f.sql_bundle.value : '',
        sql_cleanup: method()==='mssql_native' && !!f.sql_bundle.value && f.sql_cleanup.checked,
        copy_only: f.copy_only.checked, native_compression: f.native_compression.value, verify_only: f.verify_only.checked, compare_content: f.compare_content.checked,
      },
      retention: { keep_last: +f.keep_last.value, keep_days: +f.keep_days.value, keep_daily: +f.keep_daily.value, keep_weekly: +f.keep_weekly.value, keep_monthly: +f.keep_monthly.value },
      targets, enabled: f.enabled.checked, notify_success: f.notify_success.checked, notify_failure: f.notify_failure.checked,
      timeout_minutes: +f.timeout_minutes.value,
    };
  };

  const save = async (andRun, btn) => {
    formError(form, null);
    if (!validate(form)) return;
    const data = collect();
    await busy(btn, async () => {
      try {
        const res = editing ? await put(`/jobs/${editing}`, data) : await post('/jobs', data);
        dirty = false;
        toast(editing ? tx("تم حفظ المهمة","Job saved") : tx("تم إنشاء المهمة","Job created"));
        if (andRun) {
          const run = await post(`/jobs/${res.job.id}/run`, { type: 'full' });
          navigate(`/runs/${run.id}`);
        } else navigate('/jobs');
      } catch (e) {
        formError(form, e.message);
      }
    });
  };
  form.addEventListener('submit', (e) => { e.preventDefault(); save(false, form.querySelector('button[type=submit]')); });
  $('#save-run', el).onclick = (e) => save(true, e.currentTarget);
  void on;
}
