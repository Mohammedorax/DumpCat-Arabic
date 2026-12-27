import { tr, language } from '../locale.js';
import { get, post, put, del } from '../api.js';
import { html, setHTML, icon, toast, toastErr, busy, validate, formError, modal, confirmBox, copyText, SECRET_MASK } from '../ui.js';
import { setLeaveGuard, app, setBrand } from '../app.js';

const tx=(ar,en)=>language==='ar'?ar:en;
const loadText=s=>!s.load_state?.supported?tx("ضبط المعالج متاح في ويندوز فقط.","CPU control is Windows-only."):s.load_state.limited?tx("حد المحرك الحالي ","Engine cap ")+s.load_state.target+'%':s.engine_cpu?tx("لم يثبت تطبيق الحد في ويندوز. قد يقتصر التحكم على تقليل التوازي.","Windows cap not confirmed. Only worker limits may apply."):tx("حد المعالج معطّل.","CPU limit off.");
export const title = tr("Settings");

const TZ = ['Asia/Aden','Asia/Riyadh','Asia/Dubai','Asia/Ho_Chi_Minh', 'Asia/Bangkok', 'Asia/Singapore', 'Asia/Tokyo', 'UTC', 'Europe/London', 'Europe/Berlin', 'America/New_York', 'America/Los_Angeles'];
const DAYS = language==='ar'?['الأحد','الاثنين','الثلاثاء','الأربعاء','الخميس','الجمعة','السبت']:['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
const TOOLS = ['mysqldump', 'mariadb-dump', 'mysql', 'mariadb', 'mydumper', 'myloader', 'xtrabackup', 'xbstream', 'mariabackup', 'mbstream', 'mysqlbinlog', 'mariadb-binlog', 'pg_dump', 'pg_restore', 'pg_dumpall', 'pg_basebackup', 'pg_receivewal', 'postgres', 'pg_ctl', 'rclone'];
const changes = (before, after) => Object.fromEntries(Object.entries(after).filter(([k, v]) => !Object.is(before[k], v)));

export async function render(ctx) {
  const { el } = ctx;
  const [s, sso] = await Promise.all([get('/settings'), get('/settings/sso')]);
  let ssoSaved = sso.client_secret === SECRET_MASK;
  const roleOpts = (v) => [['viewer', tr("Viewer")], ['operator', tr("Operator")], ['admin', tx("مدير","Admin")]].map(([r, n]) => html`<option value="${r}" ${v === r ? 'selected' : ''}>${n}</option>`);
  const metricsURL = (s.base_url || location.origin) + '/metrics';
  const tokenState = (prefix) => (prefix ? html`<code>${prefix}…</code>` : html`<span class="muted">${tr("none yet")}</span>`);
  setHTML(el, html`
    <div class="page-head"><div><h1>${tr("System settings")}</h1></div></div>
    <div class="card" id="sec-phone"><div class="card-head"><h2>${icon('bell')} ${document.documentElement.lang === 'en' ? 'Phone alerts' : 'تنبيهات الهاتف'}</h2></div>
      <div class="card-body"><div class="inline" style="flex-wrap:wrap">
        <a class="btn btn-primary" href="#/notifications?phone=1">${icon('link')}${document.documentElement.lang === 'en' ? 'ntfy pairing and priorities' : 'ربط الهاتف وتخصيص الأولويات عبر ntfy'}</a>
        <a class="btn" href="#/notifications">${document.documentElement.lang === 'en' ? 'All notification channels' : 'جميع قنوات التنبيه'}</a>
      </div></div></div>
    <form id="set-form" autocomplete="off">
    <div class="card" id="sec-branding"><div class="card-head"><h2>${tr("Branding")}</h2></div><div class="card-body"><div class="form-grid">
      <div class="field"><label for="instance_name">${tr("Instance name")}</label><input type="text" id="instance_name" name="instance_name" value="${s.instance_name || ''}" maxlength="60" placeholder="OraxBAK">
        <div class="help">${tx("يظهر في الواجهة والتنبيهات. اتركه فارغًا لاستخدام OraxBAK.","Shown in the interface and notifications. Leave blank for OraxBAK.")}</div></div>
      <div class="field"><label>${tr("Logo")}</label>
        <div class="inline"><img class="logo-preview" id="logo-preview" src="${app.brand.logo || '/assets/favicon.svg'}" alt="${tx("الشعار الحالي","Current logo")}" width="40" height="40">
          <button type="button" class="btn" id="logo-upload">${icon('upload')}${tx("رفع الشعار","Upload logo")}</button>
          <button type="button" class="btn btn-ghost" id="brand-reset">${icon('refresh')}${tr("Reset to default")}</button>
          <input type="file" id="logo-file" class="hidden" accept="image/png,image/svg+xml,image/webp,.png,.svg,.webp" aria-label="${tx("ملف الشعار","Logo file")}"></div>
        <div class="help">${tx("اختر شعارًا مربعًا بصيغة PNG أو SVG أو WebP بحجم لا يتجاوز ٢٥٦ كيلوبايت. للبريد استخدم PNG. تُرفض ملفات SVG ذات الأوامر أو الروابط الخارجية. إعادة الضبط تعيد اسم OraxBAK وشعاره الأصلي.","Use a square PNG, SVG or WebP up to 256 KB. Choose PNG for email. SVGs with scripts or external references are rejected. Reset restores the original OraxBAK name and logo.")}</div></div>
    </div></div></div>
    <div class="card"><div class="card-head"><h2>${tr("General")}</h2></div><div class="card-body"><div class="form-grid">
      <div class="field"><label>${tr("Time zone (schedules & backup directory names)")}</label><input type="text" name="timezone" value="${s.timezone}" list="tz-list" placeholder="${tx("توقيت الخادم تلقائيًا","default: the server's time zone")}">
        <datalist id="tz-list">${TZ.map((t) => html`<option value="${t}">`)}</datalist></div>
      <div class="field"><label>${tr("Base URL (the address OraxBAK is reached at)")}</label><input type="text" name="base_url" value="${s.base_url}" placeholder="https://backup.example.com">
        <div class="help">${tx("عنوان البرنامج المستخدم في التنبيهات والعودة بعد تسجيل الدخول الخارجي.","Used for notifications and OAuth callbacks.")}</div></div>
      <div class="field"><label>${tr("Max concurrent backup jobs")}</label><input type="number" name="max_concurrent" value="${s.max_concurrent}" min="1" max="32"><div class="help">${tx("عدد مهام النسخ التي يمكن تشغيلها في وقت واحد. اختر ١ على الخادم المشغول.","How many jobs can run at once. Use 1 on a busy server.")}</div></div>
      <div class="field"><label>${tr("Default threads for new jobs")}</label><input type="number" name="default_threads" value="${s.default_threads}" min="1" max="64"><div class="help">${tx("عدد الأعمال المتزامنة داخل المهمة. مثلًا، ٢ يعني نسخ قاعدتين معًا في مهمة SQL Server واحدة.","Parallel work inside one job. For SQL Server, 2 means two databases at once.")}</div></div>
      <details class="field full"><summary>${tx("الأداء وسرعة النقل · إعدادات متقدمة","Performance and bandwidth · advanced")}</summary>
        <div class="form-grid" style="margin-top:14px">
          <div class="field"><label>${tx("حد استخدام المعالج للمحرك (%)","Engine CPU limit (%)")}</label>
            <input type="number" name="engine_cpu" min="0" max="100" value="${s.engine_cpu||0}">
            <div class="help">${tx("اكتب 25 لتخصيص ربع قدرة المعالج للمحرك، أو صفر لإلغاء الحد. النطاق 5 إلى 100. لا يشمل خدمة SQL Server المنفصلة.","Use 5–100 or 0 for no cap. Does not limit the separate SQL Server service.")}</div></div>
          <div class="field"><label>${tx("خفّض الحمل عند بلوغ استخدام المعالج أو الذاكرة (%)","Reduce load when system CPU or RAM reaches (%)")}</label>
            <input type="number" name="busy_percent" min="50" max="99" value="${s.busy_percent||90}">
            <div class="help">${tx("عند تفعيل الحد وبلوغ العتبة يقلّ الحد إلى النصف بحد أدنى 5%، وتبدأ المهام الجديدة بمسار واحد. يعود عند انخفاض المؤشرين بأكثر من خمس نقاط.","Halves the active limit to a minimum of 5% and starts new jobs with one worker. Recovers after a 5-point drop.")}</div></div>
          <div class="field full"><label>${tx("مضيف الربط المؤقت عبر Cloudflare · اختياري","Optional Cloudflare pairing host")}</label>
            <input dir="ltr" name="pair_worker" value="${s.pair_worker||''}" placeholder="oraxbak-pair-dev.example.workers.dev" autocomplete="off">
            <div class="help">${tx("أدخل اسم مضيف موثوق فقط على الجهازين. يتبادل معرّفات الأجهزة لمدة ثلاث دقائق. لا تُرسل الملفات أو كلمات المرور إليه. اتركه فارغًا لتعطيله.","Use the same trusted host on both devices. Device IDs expire after 3 minutes. Leave blank to disable.")}</div></div>
          <a href="#/vault/devices" class="full">${tx("إدارة الأجهزة وصلاحيات الفروع","Devices and branch permissions")}</a>
          <div class="help full" id="engine-state">${loadText(s)}</div>
          <div class="full btn-group">${[[10,1,1,tx("اقتصادي","Light")],[25,1,2,tx("متوازن","Balanced")],[60,2,4,tx("أداء مرتفع","Performance")]].map(([cpu,jobs,workers,label])=>html`<button type="button" class="btn btn-sm" data-budget="${cpu}" data-jobs="${jobs}" data-workers="${workers}">${label} · ${cpu}%</button>`)}</div>
          <div class="help full">${tx("تعدّل الأوضاع حد المعالج وعدد المهام والتوازي الافتراضي للمهام الجديدة. راجع القيم ثم احفظ.","Presets set the CPU budget, job count and default workers. Review and save.")}</div>
          <label class="check full"><input type="checkbox" name="work_hours" ${s.work_hours?'checked':''}>${tx("تقليل سرعة النقل بين الأجهزة خلال ساعات العمل","Lower transfer speed during business hours")}</label>
          ${[['work_from',tx('من الساعة','From hour'),s.work_from||s.work_until?s.work_from:8,23],['work_until',tx('حتى الساعة، دون احتسابها','Until hour, exclusive'),s.work_from||s.work_until?s.work_until:17,23],['work_up',tx('الرفع (كيلوبايت/ثانية)','Upload KB/s'),s.work_up,100000000],['work_down',tx('التنزيل (كيلوبايت/ثانية)','Download KB/s'),s.work_down,100000000]].map(([key,label,n,max])=>html`<div class="field"><label>${label}</label><input type="number" name="${key}" min="0" max="${max}" value="${n||0}"></div>`)}
          <div class="help full">${tx("استخدم نظام 24 ساعة. يمكن أن تمتد الفترة بعد منتصف الليل. الصفر للسرعة يُبقي الحد العادي، ويسري دائمًا الحد الأقل.","24-hour clock. Overnight ranges supported. Zero keeps the normal speed limit. The lower limit wins.")}</div>
        </div></details>
      <div class="field full"><label>${tr("Staging directory")}</label><input type="text" name="staging_dir" value="${s.staging_dir}" placeholder="${tx("تلقائيًا داخل مجلد بيانات التطبيق","default: <data dir>/staging")}">
        <div class="help">${tx("مجلد مؤقت قبل الرفع وعند فك نسخ mydumper. ينشئ البرنامج مجلد dumpcat-staging داخله. اختر قرصًا واسعًا ويفضّل فصله عن قرص البيانات.","Temporary storage for uploads and mydumper restores. Reserve space for dumpcat-staging, preferably off the database volume.")}</div></div>
      <div class="field"><label>${tr("Keep failed/deleted history (days)")}</label><input type="number" name="history_days" value="${s.history_days}" min="0"><div class="help">${tx("الصفر يحتفظ بالسجل دائمًا.","0 = keep forever.")}</div></div>
      <div class="field"><label>${tx("خيارات أداة نقل الملفات rclone الإضافية","Extra rclone flags")}</label><input type="text" name="rclone_flags" value="${s.rclone_flags}" placeholder="${tx("مثل ‎--transfers 8","e.g. --transfers 8 --s3-upload-concurrency 8")}"></div>
    </div></div></div>
    <div class="card" id="sec-monitoring"><div class="card-head"><h2>${tr("Monitoring")}</h2></div><div class="card-body"><div class="form-grid">
      <div class="field full"><label class="check"><input type="checkbox" name="freshness_alerts" ${s.freshness_alerts ? 'checked' : ''}><span>${tr("Alert when a job has no recent successful backup")}<span class="help">${tx("للمهمة اليومية يصلك تنبيه بعد ٣٦ ساعة من آخر نجاح مضافًا إليها مهلة السماح، أو بعد المدة التي حددتها للمهمة. يصلك إشعار آخر عند عودة النسخ للعمل.","A job is overdue when its newest successful backup is older than 1.5 × the time between two of its scheduled runs plus the grace period (a daily job: 36 hours + grace), or than the max age set on the job. The alert goes once to the channels that send failures, and a second message follows when a backup succeeds again. The dashboard uses the same rule.")}</span></span></label></div>
      <div class="field"><label for="stale_grace_minutes">${tr("Grace period (minutes)")}</label><input type="number" id="stale_grace_minutes" name="stale_grace_minutes" value="${s.stale_grace_minutes}" min="0" max="10080"></div>
      <div class="field"><label for="binlog_lag_minutes">${tx("التنبيه عند تأخّر أرشفة سجلات التغييرات (binlog أو WAL) بالدقائق","Alert when log archiving (binlog / WAL) is behind by (minutes)")}</label><input type="number" id="binlog_lag_minutes" name="binlog_lag_minutes" value="${s.binlog_lag_minutes}" min="0" max="10080">
        <div class="help">${tx("إذا انقطع تدفق السجلات أو تأخر رفعها أكثر من هذه المدة، يصلك تنبيه. الصفر يوقف التنبيه.","How long the archive may trail the server — the stream is down, or closed binlogs or WAL segments wait for upload. 0 = no alerts.")}</div></div>
      <div class="field"><label for="digest_weekday">${tr("Weekly digest: day")}</label><select id="digest_weekday" name="digest_weekday">${DAYS.map((d, i) => html`<option value="${i}" ${s.digest_weekday === i ? 'selected' : ''}>${d}</option>`)}</select></div>
      <div class="field"><label for="digest_hour">${document.documentElement.lang==='en'?'Report hour (daily and weekly)':'ساعة التقرير اليومي والأسبوعي'}</label><select id="digest_hour" name="digest_hour">${Array.from({ length: 24 }, (_, h) => html`<option value="${h}" ${s.digest_hour === h ? 'selected' : ''}>${String(h).padStart(2, '0')}:00</option>`)}</select></div>
      <div class="field full"><div class="help"><button type="button" class="btn btn-sm" id="daily-preview">${icon('eye')}${document.documentElement.lang==='en'?'Arabic daily report':'التقرير اليومي بالعربية'}</button> ${document.documentElement.lang==='en'?'Review the last 24 hours. Enable the ntfy summary or daily email in Notifications.':'راجع آخر ٢٤ ساعة. للإرسال التلقائي فعّل الملخص اليومي في ntfy أو تقرير البريد ضمن الإشعارات.'}</div></div>
      <div class="field full"><div class="help" style="margin-top:0">${tx("يعرض ملخص الأسبوع عدد النسخ وحجمها ونموها ونتائج التحقق والتأخير والمساحة المستخدمة. فعّل الإرسال بالبريد أو ntfy من ","The digest covers the last 7 days: backups per job, sizes and growth, integrity checks, overdue jobs and storage use. Email and ntfy channels opt in on the ")}<a href="#/notifications">${tr("Notifications")}</a>${tx("."," page.")} <button type="button" class="btn btn-sm" id="digest-preview">${icon('eye')}${tr("Preview")}</button></div></div>
    </div>
    <div class="section-title" style="margin-top:18px">${tx("متابعة أداء المهام عبر Prometheus","Prometheus metrics")}</div>
    <div class="form-grid">
      <div class="field"><label for="metrics_access">${tx("إتاحة بيانات الأداء على ","Serve ")}<code>/metrics</code></label><select id="metrics_access" name="metrics_access">
        <option value="" ${!s.metrics_access ? 'selected' : ''}>${tr("Off")}</option>
        <option value="token" ${s.metrics_access === 'token' ? 'selected' : ''}>${tx("باستخدام رمز وصول","With a bearer token")}</option>
        <option value="localhost" ${s.metrics_access === 'localhost' ? 'selected' : ''}>${tx("على هذا الجهاز فقط","Only to this machine")}</option></select>
        <div class="help">${tx("تشمل حالة المهام وأحجامها ومدتها وآخر نجاح ونتائج التحقق والتأخير والتخزين والأجهزة المتصلة والإصدار. ","Last success, status, duration and size per job, integrity checks, overdue jobs, binlog lag, storage use, agents and WireGuard peers, version. ")}<span class="mono">${metricsURL}</span></div></div>
      <div class="field" id="metrics-token-field"><label>${tx("رمز الوصول (Bearer)","Bearer token")}</label>
        <div class="inline"><span id="mt-state">${tokenState(s.metrics_token_prefix)}</span><button type="button" class="btn" id="mt-new">${icon('key')}${s.metrics_token_prefix ? tx("استبدال الرمز","Replace token") : tx("إنشاء رمز","Create token")}</button></div>
        <div class="help">${tx("يُعرض الرمز مرة واحدة وتُحفظ بصمته. يرسله Prometheus بهذا الشكل ","Stored as a hash and shown once. Prometheus sends it as ")}<code>Authorization: Bearer …</code>.</div></div>
      <div class="field" id="metrics-local-help"><div class="alert info">${icon('info')}<div>${tx("شغّل Prometheus أو وكيله على الجهاز نفسه. تُقبل الطلبات المحلية المباشرة فقط.","Only requests from this machine (127.0.0.1, ::1) that did not pass a reverse proxy are answered — run Prometheus or its agent on the OraxBAK host.")}</div></div></div>
    </div></div></div>
    <div class="card"><div class="card-head"><h2>${tr("Updates")}</h2></div><div class="card-body"><div class="form-grid">
      <div class="field full"><label for="update_url">${tr("Release server")}</label><input type="url" id="update_url" name="update_url" value="${s.update_url || ''}" placeholder="https://downloads.dumpcat.cc">
        <div class="help">${tx("يقرأ البرنامج ملف latest.json من عنوان HTTPS. اتركه فارغًا لاستخدام DUMPCAT_UPDATE_URL أو العنوان الافتراضي. لتثبيت التحديثات افتح ","The program reads latest.json over HTTPS. Leave blank to use DUMPCAT_UPDATE_URL or the built-in address. Install updates in ")}<a href="#/system">${tr("System")}</a>${tx("."," page.")}</div></div>
      <div class="field full"><label class="check"><input type="checkbox" name="update_auto_check" ${s.update_auto_check || s.update_auto_install ? 'checked' : ''}><span>${tr("Check for a new version once a day")}<span class="help">${tx("يظهر تنبيه للمدير عند توفر إصدار جديد.","Shows a notice to admins when a new version is out.")}</span></span></label></div>
      <div class="field full"><label class="check"><input type="checkbox" name="update_auto_install" ${s.update_auto_install ? 'checked' : ''}><span>${tr("Install new versions automatically")}<span class="help">${tx("يقبل البرنامج الإصدارات الموقّعة بمفتاح موثوق فقط. ينتظر اكتمال النسخ والاستعادة ثم يحفظ قاعدة إعداداته ويفحص التحديث ويعيد التشغيل. إذا فشل التشغيل يستعيد النسخة السابقة وقاعدتها ويرسل إشعارًا.","Over the air from the release server, between the hours below (time zone above), and only releases signed with a trusted key. OraxBAK waits for running backups and restores, backs up its own database, verifies the download and restarts; if the new version does not start, the previous one and its database come back by themselves. Your notification channels hear about every update.")}</span></span></label></div>
      <div class="field" id="update-hours-from"><label for="update_from_hour">${tx("بدء فترة التثبيت","Install between")}</label><select id="update_from_hour" name="update_from_hour">${Array.from({ length: 24 }, (_, h) => html`<option value="${h}" ${s.update_from_hour === h ? 'selected' : ''}>${String(h).padStart(2, '0')}:00</option>`)}</select></div>
      <div class="field" id="update-hours-to"><label for="update_to_hour">${tx("نهاية فترة التثبيت","and")}</label><select id="update_to_hour" name="update_to_hour">${Array.from({ length: 24 }, (_, h) => html`<option value="${h}" ${s.update_to_hour === h ? 'selected' : ''}>${String(h).padStart(2, '0')}:00</option>`)}</select>
        <div class="help">${tx("عند انشغال البرنامج حتى نهاية الفترة يحاول في اليوم التالي. اختر الساعة نفسها للبداية والنهاية للسماح بالتحديث في أي وقت.","An update that waits for running tasks gives up at the end and tries again the next day. The same hour twice: any time.")}</div></div>
    </div></div></div>
    <div class="card"><div class="card-head"><h2>${tr("Security")}</h2></div><div class="card-body"><div class="form-grid">
      <div class="field"><label>${tr("Idle session timeout (hours)")}</label><input type="number" name="session_hours" value="${s.session_hours}" min="1" max="720"></div>
      <div class="field"><label class="check" style="margin-top:26px"><input type="checkbox" name="require_2fa_admins" ${s.require_2fa_admins ? 'checked' : ''}><span>${tx("تذكير المديرين بتفعيل التحقق بخطوتين عند الدخول","Remind admins to enable two-factor authentication at sign-in")}</span></label></div>
      <div class="field full"><label class="check"><input type="checkbox" name="allow_indexing" ${s.allow_indexing ? 'checked' : ''}><span>${tr("Let search engines index this instance")}<span class="help">${tx("يُفضّل تركه معطّلًا لمنع محركات البحث المتعاونة من فهرسة صفحة الدخول. فعّله فقط للعرض التجريبي العام.","Keep off to request no indexing of the sign-in page. Enable for public demos only.")}</span></span></label></div>
    </div></div></div>
    <div class="card" id="sec-sso"><div class="card-head"><h2>${tr("Authentication: single sign-on (OpenID Connect)")}</h2></div><div class="card-body">
      <div class="help" style="margin:0 0 12px">${tx("الدخول بحساب Google أو Microsoft Entra ID أو مزوّد يدعم OpenID Connect. يرتبط الحساب بالبريد الموثّق عند أول دخول. يبقى التحقق بخطوتين فعالًا لمن يستخدمه.","Sign in with Google, Microsoft Entra ID, Keycloak, Authentik or any OpenID Connect provider. Users are found by their email address (verified at the provider) and linked to their provider account at the first sign-in. Password sign-in stays available as the fallback, and accounts with two-factor authentication still enter their code after SSO.")}</div>
      <div class="form-grid">
      <div class="field full"><label class="check"><input type="checkbox" name="sso_enabled" ${sso.enabled ? 'checked' : ''}><span>${tr("Allow single sign-on")}<span class="help">${tx("يعرض زر الدخول الموحّد ويتحقق من استجابة المزوّد عند الحفظ.","Shows the SSO button on the sign-in page. Saving checks that the provider answers.")}</span></span></label></div>
      <div class="field full"><label for="sso_issuer">${tx("عنوان مزوّد الهوية (Issuer URL)","Issuer URL")}</label><input type="url" id="sso_issuer" name="sso_issuer" value="${sso.issuer || ''}" placeholder="https://accounts.google.com" spellcheck="false">
        <div class="help">Google: <code>https://accounts.google.com</code> · Microsoft Entra ID: <code>https://login.microsoftonline.com/&lt;tenant-id&gt;/v2.0</code> · Keycloak: <code>https://&lt;host&gt;/realms/&lt;realm&gt;</code> · Authentik: <code>https://&lt;host&gt;/application/o/&lt;slug&gt;/</code>${tx(". يقرأ البرنامج ملف ",". OraxBAK reads ")}<code>/.well-known/openid-configuration</code>${tx(" من عنوان المزوّد."," from it.")}</div></div>
      <div class="field"><label for="sso_client_id">${tr("Client ID")}</label><input type="text" id="sso_client_id" name="sso_client_id" value="${sso.client_id || ''}" autocomplete="off" spellcheck="false"></div>
      <div class="field"><label for="sso_client_secret">${tr("Client secret")}</label><input type="password" id="sso_client_secret" name="sso_client_secret" value="" placeholder="${ssoSaved ? tx("محفوظ، اترك الحقل فارغًا للاحتفاظ به","•••••• saved — leave blank to keep") : ''}" autocomplete="new-password">
        <div class="help">${tx("يُحفظ مشفّرًا بالمفتاح الرئيسي.","Stored encrypted with the master key, like other secrets.")}</div></div>
      <div class="field full"><label>${tr("Redirect URL")}</label><div class="copy-box"><code id="sso-redirect">${sso.redirect_url}</code><button type="button" class="btn" id="sso-copy" title="${tr("Copy")}">${icon('copy')}</button></div>
        <div class="help">${tx("سجّل عنوان العودة لدى مزوّد الهوية كتطبيق ويب. يعتمد العنوان على ","Register it at the provider as the redirect (callback) URL of a web application. It follows the ")}<b>${tr("Base URL")}</b>${tx(" أعلاه. اضبطه عند استخدام وكيل عكسي."," above: set that when OraxBAK is behind a reverse proxy.")}</div></div>
      <div class="field"><label for="sso_scopes">${tx("نطاقات الوصول المطلوبة (Scopes)","Scopes")}</label><input type="text" id="sso_scopes" name="sso_scopes" value="${sso.scopes || 'openid email profile'}" spellcheck="false"></div>
      <div class="field"><label for="sso_button_label">${tr("Button label")}</label><input type="text" id="sso_button_label" name="sso_button_label" value="${sso.button_label || ''}" maxlength="60" placeholder="${tx("الدخول الموحّد","Sign in with SSO")}"></div>
      <div class="field"><label for="sso_email_claim">${tx("اسم حقل البريد لدى المزوّد","Email claim")}</label><input type="text" id="sso_email_claim" name="sso_email_claim" value="${sso.email_claim || ''}" placeholder="email" spellcheck="false">
        <div class="help">${tx("في Entra ID إذا لم يتوفر الحقل ","Where the email address is. Entra ID without the optional ")}<code>email</code>${tx(" فاستخدم "," claim: ")}<code>preferred_username</code>.</div></div>
      <div class="field"><label for="sso_allowed_domains">${tr("Allowed email domains")}</label><input type="text" id="sso_allowed_domains" name="sso_allowed_domains" value="${sso.allowed_domains || ''}" placeholder="${tx("كل النطاقات، مثل example.com","any — e.g. example.com, example.org")}" spellcheck="false">
        <div class="help">${tx("تقتصر صلاحية الدخول الموحّد على عناوين هذه النطاقات.","Only these addresses may sign in with SSO.")}</div></div>
      <div class="field"><label class="check" style="margin-top:26px"><input type="checkbox" name="sso_auto_create" ${sso.auto_create ? 'checked' : ''}><span>${tr("Create accounts for new users")}<span class="help">${tx("إذا عُطّل هذا الخيار، ينشئ المدير الحساب مسبقًا من صفحة المستخدمين. يمكن ترك كلمة المرور فارغة.","Without it, an admin adds the user in Users first (a password is optional then).")}</span></span></label></div>
      <div class="field"><label for="sso_default_role">${tr("Role of new accounts")}</label><select id="sso_default_role" name="sso_default_role">${roleOpts(sso.default_role || 'viewer')}</select></div>
      <div class="field"><label for="sso_role_claim">${tx("حقل تحديد الصلاحيات من المزوّد (اختياري)","Role from a claim (optional)")}</label><input type="text" id="sso_role_claim" name="sso_role_claim" value="${sso.role_claim || ''}" placeholder="groups, roles, realm_access.roles" spellcheck="false">
        <div class="help">${tx("عند كل دخول يمنح البرنامج أعلى صلاحية تطابق المجموعات أدناه. من لا ينتمي إلى أي منها يتعذّر عليه الدخول الموحّد.","When set, every SSO sign-in takes the role from this claim: the highest that matches below. Users in none of these groups cannot sign in with SSO.")}</div></div>
      <div class="field"><label for="sso_admin_values">${tx("مجموعات المديرين","Admin values")}</label><input type="text" id="sso_admin_values" name="sso_admin_values" value="${sso.admin_values || ''}" placeholder="${tx("مثل oraxbak-admins","e.g. dumpcat-admins")}" spellcheck="false"></div>
      <div class="field"><label for="sso_operator_values">${tx("مجموعات المشغّلين","Operator values")}</label><input type="text" id="sso_operator_values" name="sso_operator_values" value="${sso.operator_values || ''}" placeholder="${tx("افصل بينها بفاصلة إنجليزية","comma-separated")}" spellcheck="false"></div>
      <div class="field"><label for="sso_viewer_values">${tx("مجموعات المشاهدين","Viewer values")}</label><input type="text" id="sso_viewer_values" name="sso_viewer_values" value="${sso.viewer_values || ''}" placeholder="${tx("افصل بينها بفاصلة إنجليزية","comma-separated")}" spellcheck="false"></div>
      <div class="field"><label for="sso_password_admins_only">${tr("Password sign-in")}</label><select id="sso_password_admins_only" name="sso_password_admins_only">
        <option value="all" ${!sso.password_admins_only ? 'selected' : ''}>${tx("السماح للجميع باستخدام كلمة المرور","Everyone may still use a password")}</option>
        <option value="admins" ${sso.password_admins_only ? 'selected' : ''}>${tx("كلمة المرور للمديرين فقط، وبقية المستخدمين بالدخول الموحّد","Admins only: everyone else uses SSO")}</option></select>
        <div class="help">${tx("يستطيع المدير الدخول بكلمة المرور عند تعذّر الوصول إلى مزوّد الهوية.","Admins can always sign in with their password: the way in when the provider is down.")}</div></div>
      <div class="field full"><div class="inline"><button type="button" class="btn" id="sso-test">${icon('play')}${tr("Test SSO")}</button><span class="help" style="margin:0">${tx("يفتح صفحة المزوّد في تبويب جديد لاختبار الإعدادات الحالية حتى قبل حفظها. يعرض نتيجة الاختبار دون بدء جلسة دخول.","Opens the provider in a new tab with the settings above (saved or not) and shows what it sent and what a sign-in would do. Nobody is signed in.")}</span></div></div>
    </div></div></div>
    <div class="card"><div class="card-head"><h2>${tr("Tool paths (optional)")}</h2></div><div class="card-body">
      <div class="help" style="margin-bottom:12px">${tx("اترك المسار فارغًا للبحث تلقائيًا في PATH. حدّده يدويًا عند وجود أكثر من إصدار للأداة.","Leave blank to search PATH. Set these when several versions are installed (e.g. xtrabackup 8.0 and 8.4).")}</div>
      <div class="form-grid">${TOOLS.map((t) => html`<div class="field"><label class="mono">${t}</label><input type="text" data-tool="${t}" value="${(s.tool_paths || {})[t] || ''}" placeholder="/usr/bin/${t}"></div>`)}</div>
    </div></div>
    <div class="sticky-actions"><span class="dirty-note" id="dirty-note" aria-live="polite"></span><button class="btn btn-primary" type="submit">${icon('check')}${tr("Save settings")}</button></div>
    </form>`);
  const form = el.querySelector('#set-form');
  const showMetrics = () => {
    el.querySelector('#metrics-token-field').classList.toggle('hidden', form.metrics_access.value !== 'token');
    el.querySelector('#metrics-local-help').classList.toggle('hidden', form.metrics_access.value !== 'localhost');
  };
  form.metrics_access.addEventListener('change', showMetrics);
  showMetrics();
  // installing automatically needs the daily check; the hours only matter then
  const showUpdates = () => {
    const auto = form.update_auto_install.checked;
    if (auto) form.update_auto_check.checked = true;
    form.update_auto_check.disabled = auto;
    el.querySelector('#update-hours-from').classList.toggle('hidden', !auto);
    el.querySelector('#update-hours-to').classList.toggle('hidden', !auto);
  };
  form.update_auto_install.addEventListener('change', showUpdates);
  showUpdates();
  el.querySelector('#mt-new').onclick = async (e) => {
    const btn = e.currentTarget;
    if (s.metrics_token_prefix && !(await confirmBox({ title: tx("استبدال رمز مراقبة الأداء","Replace the metrics token"), message: tx("سيتوقف جمع بيانات الأداء حتى تضبط الرمز الجديد في Prometheus.","Prometheus gets no metrics until it uses the new token."), okText: tx("استبدال","Replace"), danger: true }))) return;
    await busy(btn, async () => {
      try {
        const r = await post('/settings/metrics-token');
        s.metrics_token_prefix = r.prefix;
        setHTML(el.querySelector('#mt-state'), tokenState(r.prefix));
        const u = new URL(metricsURL);
        const scrape = ['scrape_configs:', '  - job_name: dumpcat', `    scheme: ${u.protocol.replace(':', '')}`, '    metrics_path: /metrics', '    authorization:',
          `      credentials: ${r.token}`, '    static_configs:', `      - targets: ['${u.host}']`, ''].join('\n');
        const m = modal({
          title: tx("تم إنشاء رمز مراقبة الأداء","Metrics token created"), size: 'lg',
          body: html`<div class="alert warn" style="margin-bottom:12px">${icon('alert')}<div>${tx("انسخ الرمز الآن. لن يظهر مرة أخرى.","Copy the token now. It is shown only once.")}</div></div>
            <div class="copy-box"><code>${r.token}</code><button type="button" class="btn" id="cpt">${icon('copy')}</button></div>
            <div class="section-title" style="margin-top:16px">prometheus.yml</div><pre class="code" style="white-space:pre-wrap">${scrape}</pre>
            ${form.metrics_access.value !== 'token' ? html`<p class="muted small">${tx("اختر إتاحة بيانات الأداء باستخدام رمز وصول ثم احفظ الإعدادات.","Choose bearer token access for /metrics and save settings.")}</p>` : ''}`,
          footer: html`<button type="button" class="btn" id="cps">${icon('copy')}${tx("نسخ ملف prometheus.yml","Copy prometheus.yml")}</button><span style="flex:1"></span><button class="btn btn-primary" data-close>${tr("Done")}</button>`,
        });
        m.el.querySelector('#cpt').onclick = () => copyText(r.token);
        m.el.querySelector('#cps').onclick = () => copyText(scrape);
      } catch (er) { toastErr(er); }
    });
    setHTML(btn, html`${icon('key')}${s.metrics_token_prefix ? tx("استبدال الرمز","Replace token") : tx("إنشاء رمز","Create token")}`);
  };
  for(const daily of [false,true])el.querySelector(daily?'#daily-preview':'#digest-preview').onclick = (e) => busy(e.currentTarget, async () => {
    try {
      const r = await get(daily?'/digest/preview?period=day':'/digest/preview');
      const m = modal({ title: daily?'تقرير النسخ والأخطاء خلال آخر ٢٤ ساعة':'Weekly digest — the last 7 days', size: 'lg', body: html`<iframe class="digest-frame" sandbox title="Report preview"></iframe>`, footer: html`<button class="btn btn-primary" data-close>${tr("Close")}</button>` });
      m.el.querySelector('iframe').srcdoc = r.html;
    } catch (er) { toastErr(er); }
  });
  const ssoBody = () => ({
    enabled: form.sso_enabled.checked, issuer: form.sso_issuer.value.trim(), client_id: form.sso_client_id.value.trim(),
    client_secret: form.sso_client_secret.value === '' && ssoSaved ? SECRET_MASK : form.sso_client_secret.value,
    scopes: form.sso_scopes.value.trim(), button_label: form.sso_button_label.value.trim(), email_claim: form.sso_email_claim.value.trim(),
    allowed_domains: form.sso_allowed_domains.value.trim(), auto_create: form.sso_auto_create.checked, default_role: form.sso_default_role.value,
    role_claim: form.sso_role_claim.value.trim(), admin_values: form.sso_admin_values.value.trim(), operator_values: form.sso_operator_values.value.trim(),
    viewer_values: form.sso_viewer_values.value.trim(), password_admins_only: form.sso_password_admins_only.value === 'admins',
  });
  el.querySelector('#sso-copy').onclick = () => copyText(el.querySelector('#sso-redirect').textContent);
  el.querySelector('#sso-test').onclick = async (e) => {
    // the tab opens during the click (popup blockers), then goes to the provider
    const win = window.open('', '_blank');
    if (win) win.opener = null;
    await busy(e.currentTarget, async () => {
      try {
        const r = await post('/settings/sso/test', ssoBody());
        if (!win) {
          // pop-ups blocked: a link the admin clicks opens it
          modal({ title: tr("Test SSO"), body: html`<p style="margin-top:0">${tx("منع المتصفح فتح التبويب. افتح صفحة المزوّد لعرض نتيجة اختبار الدخول.","The browser blocked the new tab. Open the provider's sign-in page: after signing in, it shows what the provider sent and what a sign-in would do.")}</p>
            <a class="btn btn-primary" href="${r.url}" target="_blank" rel="noopener" data-close>${icon('play')}${tx("فتح اختبار الدخول","Open the test sign-in")}</a>`, footer: html`<button class="btn" data-close>${tr("Close")}</button>` });
          return;
        }
        win.location.href = r.url;
        toast(tx("سجّل الدخول في التبويب الجديد لعرض النتيجة","Sign in at the provider in the new tab: it shows the result"), 'info', 8000);
      } catch (er) {
        if (win) win.close();
        toastErr(er);
      }
    });
  };
  const preview = el.querySelector('#logo-preview');
  const fileInput = el.querySelector('#logo-file');
  // the logo is saved at once: picking a file does not leave the form with unsaved changes
  ['input', 'change'].forEach((t) => fileInput.addEventListener(t, (e) => e.stopPropagation()));
  el.querySelector('#logo-upload').onclick = () => fileInput.click();
  fileInput.addEventListener('change', async () => {
    const f = fileInput.files[0];
    fileInput.value = '';
    if (!f) return;
    if (f.size > 256 * 1024) { toast(tx("حجم الشعار يجب ألا يتجاوز ٢٥٦ كيلوبايت","The logo must be at most 256 KB"), 'bad'); return; }
    const data = await new Promise((res, rej) => { const rd = new FileReader(); rd.onload = () => res(rd.result); rd.onerror = () => rej(rd.error); rd.readAsDataURL(f); });
    await busy(el.querySelector('#logo-upload'), async () => {
      try {
        const b = await put('/branding/logo', { data });
        setBrand(b);
        preview.src = b.logo;
        toast(tr("Logo updated"));
      } catch (er) { toastErr(er); }
    });
  });
  el.querySelector('#brand-reset').onclick = async (e) => {
    const btn = e.currentTarget;
    if (!(await confirmBox({ title: tr("Reset branding"), message: tx("هل تريد استعادة اسم OraxBAK وشعاره الأصلي؟","Go back to the name OraxBAK and the cat logo?"), okText: tr("Reset") }))) return;
    await busy(btn, async () => {
      try {
        await put('/settings', { instance_name: '' });
        form.instance_name.value = '';
        initial.instance_name = '';
        const b = await del('/branding/logo');
        setBrand(b);
        preview.src = '/assets/favicon.svg';
        toast(tx("تمت استعادة الاسم والشعار الأصليين","Branding reset to default"));
      } catch (er) { toastErr(er); }
    });
  };
  let dirty = false;
  const setDirty = (v) => { dirty = v; el.querySelector('#dirty-note').textContent = v ? tx("تغييرات لم تُحفظ","Unsaved changes") : ''; };
  form.addEventListener('input', () => setDirty(true));
  form.addEventListener('change', () => setDirty(true));
  for(const b of form.querySelectorAll('[data-budget]'))b.onclick=()=>{
    form.engine_cpu.value=b.dataset.budget;
    form.max_concurrent.value=b.dataset.jobs;
    form.default_threads.value=b.dataset.workers;
    setDirty(true);
  };
  setLeaveGuard(() => (dirty ? tx("هناك تغييرات لم تُحفظ. هل تريد المغادرة دون حفظها؟","Settings have unsaved changes. Leave without saving?") : null));
  // Compare normalized controls, so defaults rendered by the form are not saved as user edits.
  const settingsBody = () => ({
    instance_name: form.instance_name.value.trim(),
    timezone: form.timezone.value.trim(), base_url: form.base_url.value.trim(), max_concurrent: +form.max_concurrent.value,
    pair_worker:form.pair_worker.value.trim().toLowerCase(),engine_cpu:+form.engine_cpu.value,busy_percent:+form.busy_percent.value,
    work_hours:form.work_hours.checked,work_from:+form.work_from.value,work_until:+form.work_until.value,
    work_up:+form.work_up.value,work_down:+form.work_down.value,
    default_threads: +form.default_threads.value, staging_dir: form.staging_dir.value.trim(), history_days: +form.history_days.value,
    rclone_flags: form.rclone_flags.value.trim(), session_hours: +form.session_hours.value, require_2fa_admins: form.require_2fa_admins.checked,
    allow_indexing: form.allow_indexing.checked,
    update_url: form.update_url.value.trim(), update_auto_check: form.update_auto_check.checked,
    update_auto_install: form.update_auto_install.checked, update_from_hour: +form.update_from_hour.value, update_to_hour: +form.update_to_hour.value,
    freshness_alerts: form.freshness_alerts.checked, stale_grace_minutes: +form.stale_grace_minutes.value, binlog_lag_minutes: +form.binlog_lag_minutes.value,
    digest_weekday: +form.digest_weekday.value, digest_hour: +form.digest_hour.value, metrics_access: form.metrics_access.value,
  });
  const toolPaths = () => Object.fromEntries(Array.from(form.querySelectorAll('[data-tool]'), i => [i.dataset.tool, i.value.trim()]));
  let initial = settingsBody(), initialTools = toolPaths(), initialSSO = ssoBody();
  const hasChanges = () => Object.keys(changes(initial, settingsBody())).length > 0 ||
    Object.keys(changes(initialTools, toolPaths())).length > 0 || Object.keys(changes(initialSSO, ssoBody())).length > 0;
  form.addEventListener('submit', (e) => {
    e.preventDefault();
    formError(form, null);
    if (!validate(form)) return;
    busy(form.querySelector('button[type=submit]'), async () => {
      const settings = settingsBody(), tools = toolPaths(), auth = ssoBody();
      const body = changes(initial, settings), paths = changes(initialTools, tools), authChanges = changes(initialSSO, auth);
      // Existing profiles with both hours at zero display 08–17 until a window is set.
      if (body.work_hours || 'work_from' in body || 'work_until' in body) {
        body.work_from = settings.work_from;
        body.work_until = settings.work_until;
      }
      try {
        if (Object.keys(paths).length) body.tool_path_changes = paths;
        if (Object.keys(authChanges).length) try {
          const sv = await put('/settings/sso', authChanges);
          if (ssoBody().client_secret === auth.client_secret) form.sso_client_secret.value = '';
          ssoSaved = sv.client_secret === SECRET_MASK;
          initialSSO = {...auth, client_secret: ssoSaved ? SECRET_MASK : ''};
          app.sso = sv.enabled ? { enabled: true, label: sv.button_label || tx("الدخول الموحّد","Sign in with SSO") } : null;
          form.sso_client_secret.placeholder = ssoSaved ? tx("محفوظ، اترك الحقل فارغًا للاحتفاظ به","•••••• saved — leave blank to keep") : '';
        } catch (er) { formError(form, tx("الدخول الموحّد — ","Single sign-on: ") + er.message); return; }
        if (Object.keys(body).length) {
          const saved = await put('/settings', body);
          initial = settings;
          initialTools = tools;
          const status=form.querySelector('#engine-state');
          status.textContent=tx("جاري التحقق من الحد المطبّق…","Checking budget…");
          setTimeout(async()=>{if(status.isConnected)try{status.textContent=loadText(await get('/settings'))}catch{status.textContent=tx("تعذّر جلب حالة المحرك.","Status unavailable.")}},5000);
          setBrand({ name: saved.instance_name || 'OraxBAK' });
        }
        setDirty(hasChanges());
        toast(tr("Settings saved"));
      } catch (er) { formError(form, er.message); }
    });
  });
}
