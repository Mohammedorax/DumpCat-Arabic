import { tr } from '../locale.js';
import { healthCounts } from '../recovery.js';
import { get, post } from '../api.js';
import { html, setHTML, patch, on, icon, fmtBytes, fmtAgo, fmtDate, statusBadge, empty, debounce } from '../ui.js';
import { poll, canOperate, isAdmin } from '../app.js';
import { taskList, methodBadge, locationChips } from '../components.js';

const label=(a,e)=>document.documentElement.lang==='en'?e:a;
function coverageTable(jobs,drills) {
 if(!jobs.length)return '';
 const rows=jobs.flatMap(j=>(j.coverage?.length?j.coverage:[null]).map(db=>({j,db})));
 return html`<div class="table-wrap"><table class="table" id="db-coverage">
 <thead><tr><th>${label('القاعدة والمهمة','Database and job')}</th><th>${label('حالة النسخ','Backup status')}</th><th>${label('آخر نسخة / الموعد التالي','Last backup / next run')}</th><th>${label('آخر نسخة كاملة متحقّق منها','Last verified full')}</th><th>${label('آخر استعادة ناجحة','Last passed drill')}</th><th>${label('إجراءات المهمة','Job actions')}</th></tr></thead>
 <tbody>${rows.map(({j,db})=>{
   const plans=drills.filter(x=>x.drill.job_id===j.id&&(!x.drill.databases?.length||x.drill.databases.includes(db?.name)));
   const plan=plans.length===1?plans[0]:null;
   const error=j.coverage_error||db?.last_failed||db?.missing||db?.partial||db?.verification==='failed'||j.stale||['partial','failed'].includes(j.last_status);
   const verified=!error&&db?.verification==='ok';
   const status=j.coverage_error?label('تعذّرت قراءة النتائج','Results unavailable'):db?.missing?label('غائبة عن آخر نسخة','Absent from last backup'):
     db?.verification==='failed'?label('فشل التحقق','Verification failed'):j.stale?label('نسخة متأخرة','Overdue'):
     j.last_status==='failed'?label('فشلت آخر محاولة','Last attempt failed'):db?.last_failed?label('فشل آخر اختبار','Last drill failed'):error?label('نسخة جزئية','Partial backup'):
     db?.verification==='partial'?label('تحقق جزئي','Partially verified'):verified?label('تم فحص الملف','File verified'):db?label('بانتظار التحقق','Not verified'):label('لا توجد تفاصيل','No details yet');
   return html`<tr>
    <td><bdi><b>${db?.name||j.name}</b></bdi><div class="sub">${j.server_name} · ${j.name}</div></td>
    <td><span class="badge ${error?'bad':verified?'good':'warn'}">${status}</span>${!j.enabled?html`<div class="sub">${tr('disabled')}</div>`:''}</td>
    <td>${db?.backup_id?html`<a href="#/runs/${db.backup_id}">${fmtDate(db.backup_at)}</a>`:'—'}
     <div class="sub">${!j.enabled?tr('disabled'):j.next_at?fmtDate(j.next_at):tr('manual')}</div></td>
    <td>${db?.good_id?html`<a href="#/runs/${db.good_id}">${fmtDate(db.good_at)}</a>`:html`<span class="badge warn">${label('لا توجد نسخة مؤكدة','None verified')}</span>`}</td>
    <td>${db?.drill_id?html`<a href="#/drill-runs/${db.drill_id}">${fmtDate(db.drill_at)}</a>`:'—'}
     ${db?.last_failed?html`<div class="badge bad">${label('فشل آخر اختبار','Last drill failed')}</div>`:
     db?.tested_current?html`<div class="badge good">${label('اختُبرت هذه النسخة','This backup tested')}</div>`:
     html`<div class="sub">${db?.drill_id?label('نسخة أخرى','Different backup'):label('لم يثبت نجاح الاستعادة','No passed drill')}</div>`}</td>
    <td>${canOperate()?html`<button class="btn btn-sm" data-v2-run="/jobs/${j.id}/run" ${j.running?'disabled':''}>${label('نسخ المهمة','Back up job')}</button>
     ${plan?html`<button class="btn btn-sm" data-v2-run="/drills/${plan.drill.id}/run" data-backup="${db?.backup_id}" ${plan.running||plan.problem||!db?.backup_id?'disabled':''} title="${plan.problem||plan.drill.name}">${label('اختبار الاستعادة','Test restore')}</button>`:
     plans.length?html`<a class="btn btn-sm" href="#/drills?job_id=${j.id}">${label('اختيار الاختبار','Choose drill')}</a>`:html`<a class="btn btn-sm" href="#/drills/new?job=${j.id}">${label('إعداد الاختبار','Set up drill')}</a>`}`:'—'}</td>
   </tr>`;
 })}</tbody></table></div>`;
}
function progress(tasks){
 return html`${taskList(tasks)}${tasks.filter(t=>t.rate>0 && t.estimate_bytes>t.raw_bytes).map(t=>html`<p class="small">${t.title} · ${label('المتبقي تقديريًا','Estimated remaining')} ${Math.ceil((t.estimate_bytes-t.raw_bytes)/t.rate/60)} ${label('دقيقة','min')}</p>`)}`;
}
export const title = tr("Dashboard");

function roundedTop(x, y, w, h, r) {
  r = Math.min(r, h, w / 2);
  return `M${x},${y + h}V${y + r}Q${x},${y} ${x + r},${y}H${x + w - r}Q${x + w},${y} ${x + w},${y + r}V${y + h}Z`;
}

function niceMax(v) {
  if (v <= 4) return 4;
  const step = Math.pow(10, Math.floor(Math.log10(v)));
  for (const m of [1, 2, 2.5, 5, 10]) if (m * step >= v) return m * step;
  return 10 * step;
}

function chart(daily, W = 680) {
  const H = 190, pl = 30, pr = 6, pt = 8, pb = 24;
  const n = daily.length;
  const max = niceMax(Math.max(1, ...daily.map((d) => d.success + d.failed)));
  const slot = (W - pl - pr) / n;
  const bw = Math.min(26, slot * 0.62);
  const y = (v) => pt + (H - pt - pb) * (1 - v / max);
  const ticks = [0, max / 2, max];
  const parts = [];
  for (const t of ticks) {
    parts.push(`<line class="${t === 0 ? 'axis-line' : 'grid-line'}" x1="${pl}" x2="${W - pr}" y1="${y(t)}" y2="${y(t)}"/>`);
    parts.push(`<text class="tick" x="${pl - 6}" y="${y(t) + 4}" text-anchor="end">${Math.round(t)}</text>`);
  }
  daily.forEach((d, i) => {
    const cx = pl + slot * i + slot / 2;
    const x = cx - bw / 2;
    const base = y(0);
    const hs = (H - pt - pb) * (d.success / max);
    const hf = (H - pt - pb) * (d.failed / max);
    const gap = d.success > 0 && d.failed > 0 ? 2 : 0;
    let g = `<g class="col" data-i="${i}">`;
    g += `<rect class="hit" x="${pl + slot * i}" y="${pt}" width="${slot}" height="${H - pt - pb}"/>`;
    if (d.success > 0) {
      g += d.failed > 0
        ? `<rect class="bar bar-good" x="${x}" y="${base - hs}" width="${bw}" height="${hs}"/>`
        : `<path class="bar bar-good" d="${roundedTop(x, base - hs, bw, hs, 4)}"/>`;
    }
    if (d.failed > 0) {
      g += `<path class="bar bar-bad" d="${roundedTop(x, base - hs - gap - hf, bw, hf, 4)}"/>`;
    }
    g += '</g>';
    parts.push(g);
    if (i % (W < 420 ? 3 : 2) === (n - 1) % (W < 420 ? 3 : 2)) {
      const [, m, dd] = d.day.split('-');
      parts.push(`<text class="tick" x="${cx}" y="${H - 6}" text-anchor="middle">${m}-${dd}</text>`);
    }
  });
  return `<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="Successful and failed backups over the last 14 days">${parts.join('')}</svg>`;
}

function chartTable(daily) {
  return html`<div class="table-wrap"><table class="table"><thead><tr><th>${tr("Date")}</th><th class="right">${tr("Success")}</th><th class="right">${tr("Failed / partial")}</th><th class="right">${tr("Size")}</th></tr></thead>
    <tbody>${daily.slice().reverse().map((d) => html`<tr><td>${d.day}</td><td class="right num">${d.success}</td><td class="right num">${d.failed}</td><td class="right num">${fmtBytes(d.bytes)}</td></tr>`)}</tbody></table></div>`;
}

const ONBOARD_KEY = 'dumpcat-onboarding-dismissed';

function onboardingCard(s, restores) {
  const steps = [
    { done: s.servers > 0, text: tr("Add a database server"), href: '#/servers', cta: tr("Add server") },
    { done: s.storages > 0, text: tr("Add a storage (local folder, S3, Google Drive, OneDrive, FTP…)"), href: '#/storages', cta: tr("Add storage") },
    { done: s.jobs > 0, text: tr("Create a backup job with a schedule"), href: '#/jobs/new', cta: tr("New job") },
    { done: s.last_success_at > 0, text: tr("Run the first successful backup"), href: '#/jobs', cta: tr("Run a job") },
    { done: restores > 0, text: tr("Test a restore (into a new database name)"), href: '#/runs', cta: tr("Pick a backup") },
  ];
  const left = steps.filter((x) => !x.done).length;
  let dismissed = false;
  try { dismissed = localStorage.getItem(ONBOARD_KEY) === '1'; } catch { /* ignore */ }
  if (!left || dismissed) return '';
  const next = steps.find((x) => !x.done);
  return html`<div class="card" style="margin-bottom:16px"><div class="card-head">${icon('rocket')}<h2>${tr("Getting started")}</h2>
      <span class="muted small">${steps.length - left}/${steps.length} ${tr("done")}</span>
      <button class="btn btn-sm btn-ghost" id="onboard-hide" title="${tr("Hide this checklist")}">${tr("Hide")}</button></div>
    <div class="card-body"><ol class="steps">${steps.map((x, i) => html`<li class="${x.done ? 'done' : ''}">
      <span class="step-dot" aria-hidden="true">${x.done ? icon('check') : i + 1}</span>
      <span class="step-text">${x.text}${x.done ? html`<span class="sr-only"> ${tr("(done)")}</span>` : ''}</span>
      ${!x.done && x === next && (canOperate() || i >= 3) ? html`<a class="btn btn-sm btn-primary" href="${x.href}">${x.cta}</a>` : ''}</li>`)}</ol></div></div>`;
}

export async function render(ctx) {
  const { el } = ctx;
  let showTable = false;
  let lastDaily = null;

  setHTML(el, html`
    <div class="page-head"><div><h1>${tr("Overview")}</h1><div class="sub">${tr("Backup health across the whole system")}</div></div>
      ${isAdmin() ? html`<a class="btn" href="#/vault">${icon('folder')}${label('الملفات والنقل','Files & transfers')}</a>` : ''}
      ${canOperate() ? html`<a class="btn btn-primary" href="#/jobs/new">${icon('plus')}${tr("New backup job")}</a>` : ''}</div>
    <div id="d-warn"></div>
    <div id="d-onboard"></div><div id="v2-control"></div>
    <div class="grid grid-5 stats" id="d-stats"></div>
    <div class="grid grid-2">
      <div class="card"><div class="card-head"><h2>${tr("Running")}</h2><span class="muted small">${tr("updates every 2 seconds")}</span></div><div id="tasks"></div></div>
      <div class="card"><div class="card-head"><h2>${tr("Backups, last 14 days")}</h2>
          <button class="btn btn-sm btn-ghost" id="tbl-toggle" aria-pressed="false">${tr("Show as table")}</button></div>
        <div class="card-body"><div class="legend" style="margin-bottom:8px"><span><i style="background:var(--good)"></i>${tr("Success")}</span><span><i style="background:var(--critical)"></i>${tr("Failed / partial")}</span></div><div id="chart-box"></div></div></div>
    </div>
    <div class="card"><div class="card-head"><h2>${tr("Job status")}</h2><a class="btn btn-sm" href="#/jobs">${tr("Manage jobs")}</a></div><div class="table-wrap" id="d-jobs"></div></div>
    <div class="card"><div class="card-head"><h2>${tr("Recent activity")}</h2><a class="btn btn-sm" href="#/runs">${tr("View all")}</a></div><div class="table-wrap" id="d-recent"></div></div>`);

  let drills=[];
  if(canOperate())try{drills=await get('/drills');}catch{}
  on(el,'click','[data-v2-run]',async(e,b)=>{
    b.disabled=true;
    try{
      const action=b.dataset.v2Run, backup=action.startsWith('/jobs/');
      const runId=Number(b.dataset.backup);
      if(!backup&&(!Number.isSafeInteger(runId)||runId<1))throw new Error(label('حدّث اللوحة لاختيار نسخة صالحة','Refresh and choose a valid backup'));
      const x=await post(action,backup?{type:'full'}:{run_id:runId});
      location.hash=backup?'#/runs/'+x.id:'#/drill-runs/'+x.id;
    }
    catch(err){window.alert(err.message);b.disabled=false;}
  });
  const draw = (d, restores) => {
    const h=healthCounts(d.jobs);
    patch(el.querySelector('#v2-control'),html`
     ${d.maintenance_until>Date.now()/1000?html`<div class="alert warn">${icon('clock')}${label('الجدولة متوقفة للصيانة حتى','Scheduled jobs paused until')} ${fmtDate(d.maintenance_until*1000)}</div>`:''}
     <section class="card"><div class="card-head"><h2>${label('مركز حماية البيانات','Recovery overview')}</h2>${isAdmin()?html`<a class="btn btn-sm" href="#/recovery">${label('مركز الاستعادة','Recovery center')}</a>`:''}<a href="#/drills" class="btn btn-sm">${label('اختبارات الاستعادة','Restore drills')}</a></div>
     <div class="card-body"><p>${label('عناصر تم فحصها','Verified entries')} <bdi>${h.checked} / ${h.count}</bdi> · ${label('نجح اختبار النسخة الحالية','Current drill passed')} <bdi>${h.restored} / ${h.count}</bdi> · ${label('تحتاج مراجعة','Needs review')} <b>${h.attention}</b></p><div class="grid grid-2">${(d.capacity||[]).map(c=>html`<div>${c.low?html`<div class="alert warn">${icon('alert')}${label('مساحة منخفضة أو امتلاء متوقع خلال أقل من ٣ أيام. راجع وجهة النسخ.','Low space or less than 3 days remaining. Check backup storage.')}</div>`:''}<b>${c.name}</b> · ${fmtBytes(c.free)} ${label('متاح','free')} ${c.days>=0?html`<div class="sub">${label('تقدير قبل الامتلاء وفق آخر ٧ أيام دون الحذف','Based on 7 days, before retention')} · ${c.days} ${label('يوم','days')}</div>`:''}</div>`)}</div></div>
     ${coverageTable(d.jobs,drills)}</section>`);
    const s = d.stats;
    const lastOk = s.last_success_at ? new Date(s.last_success_at * 1000) : null;
    patch(el.querySelector('#d-warn'), d.warnings.length ? html`<div style="margin-bottom:16px">${d.warnings.map((w) => html`<div class="alert warn">${icon('alert')}<div>${w}</div></div>`)}</div>` : '');
    patch(el.querySelector('#d-onboard'), onboardingCard(s, restores));
    patch(el.querySelector('#d-stats'), html`
      <div class="card stat"><div class="label">${icon('clock')}${tr("Enabled jobs")}</div><div class="value num">${s.jobs_enabled}<span class="muted" style="font-size:15px"> / ${s.jobs}</span></div><div class="hint">${s.servers} ${tr(s.servers === 1 ? 'server' : 'servers')} · ${s.storages} ${tr(s.storages === 1 ? 'storage' : 'storages')}</div></div>
      <div class="card stat"><div class="label">${icon('archive')}${tr("Backups")}</div><div class="value num">${s.backups}</div><div class="hint">${tr("currently retained")}</div></div>
      <div class="card stat"><div class="label">${icon('hdd')}${tr("Stored size")}</div><div class="value num">${fmtBytes(s.stored_bytes)}</div><div class="hint">${tr("total across all storages")}</div></div>
      <div class="card stat"><div class="label">${icon('check')}${tr("Last 24 hours")}</div><div class="value num">${s.success_24h}<span class="muted" style="font-size:15px"> ${tr("OK")}</span></div><div class="hint">${s.failed_24h > 0 ? html`<span style="color:var(--critical-ink)">${icon('alert')} ${s.failed_24h} failed</span>` : tr("no failures")}</div></div>
      <div class="card stat"><div class="label">${icon('shield')}${tr("Last success")}</div><div class="value" style="font-size:18px;margin-top:8px">${lastOk ? fmtAgo(lastOk) : '—'}</div><div class="hint">${lastOk ? fmtDate(lastOk) : tr("none yet")}</div></div>`);
    patch(el.querySelector('#d-jobs'), d.jobs.length ? html`<table class="table"><thead><tr><th>${tr("Job")}</th><th class="hide-sm">${tr("Server")}</th><th class="hide-sm">${tr("Method")}</th><th>${tr("Last run")}</th><th class="hide-sm">${tr("Last success")}</th><th>${tr("Next run")}</th></tr></thead><tbody>
      ${d.jobs.map((j) => html`<tr class="clickable">
        <td class="nowrap"><a class="row-link" href="#/runs?job_id=${j.id}"><b>${j.name}</b></a>${!j.enabled ? html` <span class="badge">${tr("disabled")}</span>` : ''}${j.stale ? html` <span class="badge warn" title="No successful backup within the expected window — one was due by ${fmtDate(j.due_at)}">${icon('alert')}${tr("overdue")}</span>` : ''}</td>
        <td class="hide-sm">${j.server_name}</td>
        <td class="hide-sm">${methodBadge(j.method)}</td>
        <td>${j.running ? statusBadge('running') : j.last_status ? html`${statusBadge(j.last_status)} <span class="sub">${fmtAgo(j.last_at)}</span>` : html`<span class="muted">${tr("never run")}</span>`}</td>
        <td class="hide-sm">${j.last_success_at ? fmtAgo(j.last_success_at) : html`<span class="muted">—</span>`}</td>
        <td>${j.next_at ? html`${fmtDate(j.next_at)}${j.next_type === 'incremental' ? html` <span class="badge info">incr</span>` : j.next_type === 'differential' ? html` <span class="badge info">diff</span>` : ''}` : html`<span class="muted">${tr("manual")}</span>`}</td>
      </tr>`)}</tbody></table>` : empty(tr("No backup jobs yet"), 'clock', canOperate() ? { label: tr("Create a job"), href: '#/jobs/new' } : null));
    patch(el.querySelector('#d-recent'), d.recent.length ? html`<table class="table"><thead><tr><th>${tr("Backup")}</th><th>${tr("Job")}</th><th class="hide-sm">${tr("Type")}</th><th class="right hide-sm">${tr("Size")}</th><th>${tr("Status")}</th><th class="hide-md">${tr("Stored at")}</th></tr></thead><tbody>
      ${d.recent.map((r) => html`<tr class="clickable">
        <td class="nowrap"><a class="row-link" href="#/runs/${r.id}"><span class="muted num">#${r.id}</span> ${fmtDate(r.started_at)}</a></td><td class="nowrap">${r.job_name}</td>
        <td class="hide-sm">${methodBadge(r.method, r.type)}</td><td class="right num hide-sm">${r.size_bytes ? fmtBytes(r.size_bytes) : '—'}</td>
        <td>${statusBadge(r.status)}</td><td class="hide-md">${locationChips(r.locations)}</td></tr>`)}</tbody></table>` : empty(tr("No backups yet")));
    patch(el.querySelector('#tasks'), progress(d.tasks));
    const key = JSON.stringify(d.daily);
    if (key !== lastDaily) { lastDaily = key; drawChart(d.daily); }
  };

  let daily = [];
  const drawChart = (dd) => {
    if (dd) daily = dd;
    const box = el.querySelector('#chart-box');
    if (!box) return;
    if (showTable) { setHTML(box, chartTable(daily)); return; }
    // draw at the real pixel width so tick labels keep their font size
    box.innerHTML = `<div class="chart">${chart(daily, Math.max(300, box.clientWidth || 600))}<div class="tooltip hidden"></div></div>`;
    const wrap = box.querySelector('.chart');
    const tip = box.querySelector('.tooltip');
    wrap.addEventListener('mousemove', (e) => {
      const g = e.target.closest('g.col');
      if (!g) { tip.classList.add('hidden'); return; }
      const d = daily[+g.dataset.i];
      const r = g.querySelector('.hit').getBoundingClientRect();
      const wr = wrap.getBoundingClientRect();
      setHTML(tip, html`<b>${d.day}</b>
        <div class="row"><span><i class="dot good"></i> ${tr("Success")}</span><b class="num">${d.success}</b></div>
        <div class="row"><span><i class="dot bad"></i> ${tr("Failed / partial")}</span><b class="num">${d.failed}</b></div>
        <div class="row"><span>${tr("Size")}</span><b class="num">${fmtBytes(d.bytes)}</b></div>`);
      tip.style.left = (r.left - wr.left + r.width / 2) + 'px';
      tip.style.top = '24px';
      tip.classList.remove('hidden');
    });
    wrap.addEventListener('mouseleave', () => tip.classList.add('hidden'));
  };

  el.querySelector('#tbl-toggle').onclick = (e) => {
    showTable = !showTable;
    e.currentTarget.textContent = showTable ? tr("Show as chart") : tr("Show as table");
    e.currentTarget.setAttribute('aria-pressed', String(showTable));
    drawChart();
  };
  on(el, 'click', '#onboard-hide', () => {
    try { localStorage.setItem(ONBOARD_KEY, '1'); } catch { /* ignore */ }
    patch(el.querySelector('#d-onboard'), '');
  });
  const chartBox = el.querySelector('#chart-box');
  let lastW = 0;
  const ro = new ResizeObserver(debounce(() => {
    const w = chartBox.clientWidth;
    if (Math.abs(w - lastW) > 8) { lastW = w; drawChart(); }
  }, 150));
  ro.observe(chartBox);
  ctx.cleanup(() => ro.disconnect());

  const restoresCount = async (s) => {
    if (s.servers && s.storages && s.jobs && s.last_success_at) {
      try { return (await get('/restores?limit=1')).total; } catch { return 0; }
    }
    return 0;
  };
  const d = await get('/dashboard');
  draw(d, await restoresCount(d.stats));
  lastW = chartBox.clientWidth;
  poll(ctx, async () => {
    patch(el.querySelector('#tasks'), progress(await get('/activity')));
  }, 2000);
  poll(ctx, async () => {
    const nd = await get('/dashboard');
    if(canOperate())try{drills=await get('/drills');}catch{drills=[];}
    draw(nd, await restoresCount(nd.stats));
  }, 20000);
}
