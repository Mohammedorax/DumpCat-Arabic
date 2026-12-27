import { tr } from '../locale.js';
import { phoneForm, phoneSummary, phoneText as t } from '../ntfy.js';
import { get, post, put, del } from '../api.js';
import { html, setHTML, icon, on, toast, toastErr, confirmBox, modal, busy, empty, fieldsHTML, readFields, bindShowIf, bindModalForm } from '../ui.js';

export const title = tr("Notifications");

export async function render(ctx) {
  const { el } = ctx;
  const [types, initial] = await Promise.all([get('/notify-types'), get('/notifications')]);
  let list = initial;
  const typeDef = (t) => types.find((x) => x.type === t);
  const draw = () => {
    setHTML(el, html`
      <div class="page-head"><div><h1>${tr("Notification channels")}</h1><div class="sub">${tr("Get reports when backups/restores succeed or fail")}</div></div>
        <button class="btn" id="more-channels">${icon('plus')}${t('قنوات أخرى', 'Other channels')}</button>
        <button class="btn btn-primary" id="add">${icon('link')}${t('ربط الهاتف عبر ntfy', 'Pair phone via ntfy')}</button></div>
      <div class="card"><div class="table-wrap">${list.length ? html`<table class="table"><thead><tr><th>${tr("Name")}</th><th>${tr("Type")}</th><th>${tr("Send on")}</th><th>${tr("Status")}</th><th></th></tr></thead><tbody>
        ${list.map((c) => html`<tr><td><b>${c.name}</b></td><td>${typeDef(c.type)?.label || c.type}</td>
          <td><span class="chips">${c.type === 'ntfy' ? phoneSummary(c, typeDef(c.type).fields) : html`${c.on_failure ? html`<span class="badge outline">${icon('alert')}${t("الفشل", "Failure")}</span>` : ''}${c.on_success ? html`<span class="badge outline">${icon('check')}${tr("Success")}</span>` : ''}${c.config?.digest === 'true' ? html`<span class="badge outline">${icon('list')}${t("ملخص أسبوعي", "Weekly digest")}</span>` : ''}${c.config?.daily_ar === 'true'?html`<span class="badge outline">${icon('list')}تقرير يومي</span>`:''}${c.config?.daily_ar !== 'true' && !c.on_failure && !c.on_success && c.config?.digest !== 'true' ? html`<span class="muted">${t("متوقف", "Off")}</span>` : ''}`}</span></td>
          <td>${c.enabled ? html`<span class="badge good">${icon('check')}${tr("Enabled")}</span>` : html`<span class="badge">${icon('stop')}${tr("Disabled")}</span>`}</td>
          <td class="actions"><button class="btn btn-sm" data-test="${c.id}">${icon('zap')}${tr("Send test")}</button>
            <button class="btn btn-sm btn-ghost btn-icon" data-edit="${c.id}" title="${tr("Edit")}">${icon('edit')}</button>
            <button class="btn btn-sm btn-ghost btn-icon" data-del="${c.id}" title="${tr("Delete")}">${icon('trash')}</button></td></tr>`)}
      </tbody></table>` : empty(tr("No notification channels yet"), 'bell')}</div></div>
      <div class="alert info" style="margin-top:16px">${icon('info')}<div>${t('اربط هاتفك عبر ntfy، ثم اختر التنبيهات وأولوياتها من تعديل القناة. لتلقّي تنبيهات النسخ الناجح فعّلها في المهمة أيضًا. حدّد مواعيد التقارير من', 'Pair your phone via ntfy and edit its alerts and priorities. Enable success notices in the backup job too. Set report times in')} <a href="#/settings">${tr("Settings")}</a>.</div></div>`);
  };
  draw();
  const reload = async () => { list = await get('/notifications'); draw(); };

  const showForm = (c) => {
    const td = typeDef(c.type);
    if (c.type === 'ntfy') return phoneForm(c, td, reload);
    const m = modal({
      title: `${c.id ? tr("Edit") : tr("Add")} channel: ${td.label}`, size: 'lg',
      body: html`<form id="ch-form" autocomplete="off">
        <div class="field" style="margin-bottom:14px"><label class="req">${tr("Name")}</label><input type="text" name="__name" value="${c.name || td.label}" required></div>
        <p class="muted small" style="margin-top:0">${td.description}</p>
        <div class="form-grid">${fieldsHTML(td.fields, c.config || {})}</div>
        <div class="checks" style="margin-top:14px">
          <label class="check"><input type="checkbox" name="__fail" ${c.on_failure !== false ? 'checked' : ''}><span>Send on failure / partial, and alerts</span></label>
          <label class="check"><input type="checkbox" name="__ok" ${c.on_success ? 'checked' : ''}><span>${tr("Send on success")}</span></label>
          <label class="check"><input type="checkbox" name="__en" ${c.enabled !== false ? 'checked' : ''}><span>${tr("Channel enabled")}</span></label>
        </div></form>`,
      footer: html`<button class="btn" id="test">${icon('zap')}${tr("Send test")}</button>${c.type === 'email' ? html`<button class="btn" id="digest" title="Email the digest of the last 7 days now">${icon('list')}Send digest now</button>` : ''}<span style="flex:1"></span><button class="btn" data-close>${tr("Cancel")}</button><button class="btn btn-primary" id="save">${icon('check')}${tr("Save")}</button>`,
    });
    const form = m.el.querySelector('#ch-form');
    bindShowIf(form, td.fields);
    const payload = () => ({ id: c.id || 0, type: c.type, name: form.__name.value, config: readFields(form, td.fields), on_failure: form.__fail.checked, on_success: form.__ok.checked, enabled: form.__en.checked });
    m.el.querySelector('#test').onclick = (e) => busy(e.currentTarget, async () => {
      try { const r = await post('/notifications/test', payload()); if (r.ok) toast(tr("Test notification sent")); else toast(r.error, 'bad', 9000); } catch (er) { toastErr(er); }
    });
    m.el.querySelector('#digest')?.addEventListener('click', (e) => busy(e.currentTarget, async () => {
      try { const r = await post('/notifications/digest', payload()); if (r.ok) toast('Weekly digest sent'); else toast(r.error, 'bad', 9000); } catch (er) { toastErr(er); }
    }));
    bindModalForm(form, m.el.querySelector('#save'), async () => {
      if (c.id) await put(`/notifications/${c.id}`, payload()); else await post('/notifications', payload());
      m.close();
      toast(tr("Saved"));
      await reload();
    });
  };

  const pairPhone = () => showForm({ type: 'ntfy', config: {} });
  on(el, 'click', '#add', pairPhone);
  if (ctx.query?.phone === '1') {
    const phones = list.filter(c => c.type === 'ntfy');
    if (!phones.length) pairPhone();
    else if (phones.length === 1) showForm(phones[0]);
  }
  on(el, 'click', '#more-channels', () => {
    const pick = modal({ title: tr("Choose channel type"), body: html`<div class="type-pick">${types.filter(t => t.type !== 'ntfy').map((t) => html`<button data-type="${t.type}"><b>${t.label}</b><span>${t.description}</span></button>`)}</div>` });
    on(pick.el, 'click', '[data-type]', (e, b) => { pick.close(); showForm({ type: b.dataset.type, config: {} }); });
  });
  on(el, 'click', '[data-edit]', (e, b) => showForm(list.find((x) => x.id === +b.dataset.edit)));
  on(el, 'click', '[data-test]', (e, b) => busy(b, async () => {
    try { const r = await post(`/notifications/${b.dataset.test}/test`); if (r.ok) toast(tr("Test notification sent")); else toast(r.error, 'bad', 9000); } catch (er) { toastErr(er); }
  }));
  on(el, 'click', '[data-del]', async (e, b) => {
    const c = list.find((x) => x.id === +b.dataset.del);
    if (!(await confirmBox({ title: tr("Delete channel"), message: html`${tr("Delete channel")} <b>${c.name}</b>?`, danger: true, okText: tr("Delete") }))) return;
    try { await del(`/notifications/${c.id}`); toast(tr("Deleted")); await reload(); } catch (er) { toastErr(er); }
  });
}
