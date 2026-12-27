import { language, tr } from './locale.js';
import { post, put } from './api.js';
import { html, setHTML, modal, icon, fieldsHTML, readFields, busy, toast, toastErr, copyText, bindModalForm, confirmBox } from './ui.js';

export const phoneText = (ar, en) => language === 'ar' ? ar : en;

const english = {
  backup_recovered: 'Database backups recovered', backup_failed: 'Database backup failed', backup_partial: 'Partial database backup',
  restore_failed: 'Database restore failed', verify_failed: 'Verification failed',
  drill_failed: 'Restore drill failed', files_failed: 'File backup failed',
  file_restore_failed: 'File restore failed', transfer_failed: 'Transfer failed',
  low_disk_failed: 'Low disk space', stale_failed: 'Overdue backup', binlog_failed: 'Log archive failed',
  binlog_lag_failed: 'Log archive lag', update_failed: 'Update failed',
  low_disk_recovered: 'Disk space recovered', stale_recovered: 'Backups up to date again',
  binlog_lag_recovered: 'Log archive caught up', backup_success: 'Database backup complete',
  restore_success: 'Database restore complete', drill_success: 'Restore drill passed',
  files_success: 'File backup complete', file_restore_success: 'File restore complete',
  transfer_success: 'Remote receipt confirmed', receive_success: 'Received and verified',
  update_success: 'Update complete', daily_ar: 'Daily summary', digest: 'Weekly summary',
};
const levels = ['Off', 'Minimum', 'Low', 'Normal', 'High', 'Urgent'];
const isReport = k => k === 'daily_ar' || k === 'digest';

export function phoneSummary(c, fields) {
  const count = fields.filter(f => f.type === 'select' && Number(c.config[f.key] ?? f.default) > 0).length;
  return html`<span class="badge outline">${phoneText('التنبيهات المفعّلة', 'Active alerts')} · ${count}</span>`;
}

export function phoneForm(c, td, reload) {
  const t = phoneText;
  const rules = td.fields.filter(f => f.type === 'select').map(f => language === 'ar' ? f : {
    ...f, label: english[f.key] || f.label, options: f.options.map(o => ({...o, label: levels[o.value]})),
  });
  const group = (title, include, open = false) => {
    const fields = rules.filter(f => include(f.key));
    return fields.length ? html`<details ${open ? 'open' : ''} style="padding:12px 0;border-top:1px solid var(--border)">
      <summary style="cursor:pointer"><b>${title}</b></summary>
      <div class="form-grid" style="margin-top:12px">${fieldsHTML(fields, c.config)}</div>
    </details>` : '';
  };
  const m = modal({
    title: t('تنبيهات الهاتف عبر ntfy', 'Phone alerts via ntfy'), size: 'lg',
    body: html`<form id="phone-form" autocomplete="off">
      <div class="form-grid">
        <div class="field"><label for="phone-name">${tr("Name")}</label>
          <input id="phone-name" name="__name" required value="${c.name || t('تنبيهات الهاتف', 'Phone alerts')}"></div>
        <label class="check"><input name="__en" type="checkbox" ${c.enabled !== false ? 'checked' : ''}>${tr("Channel enabled")}</label>
      </div>
      <div style="margin-block:14px">
        <button type="button" class="btn btn-sm" id="ntfy-show">${icon('link')}${t('عرض رمز ربط الهاتف', 'Show pairing QR')}</button>
        <div id="ntfy-qr" aria-live="polite"></div>
      </div>
      <h3>${t('التنبيهات والأولويات', 'Alerts and priorities')}</h3>
      <p class="help">${t('اختر أولوية كل تنبيه أو اختر «متوقف». تراعي تنبيهات قواعد البيانات خيارات الإشعار في المهمة. يُرسل الملخص في ساعة التقرير المحددة بالإعدادات.', 'Choose a priority or Off for each event. Database jobs also use their own notification switches. Summaries follow the report time in Settings.')}</p>
      ${group(t('الأخطاء والتحذيرات', 'Failures and warnings'), k => k.endsWith('_failed') || k.endsWith('_partial'), true)}
      ${group(t('النجاح وعودة الخدمة', 'Success and recovery'), k => k.endsWith('_success') || k.endsWith('_recovered'))}
      ${group(t('التقارير الموجزة', 'Summaries'), isReport)}
    </form>`,
    footer: html`<button class="btn" id="test">${icon('zap')}${tr("Send test")}</button>
      <span style="flex:1"></span><button class="btn" data-close>${tr("Cancel")}</button>
      <button class="btn btn-primary" id="save">${icon('check')}${tr("Save")}</button>`,
  });
  const form = m.el.querySelector('form');
  const qr = form.querySelector('#ntfy-qr'), show = form.querySelector('#ntfy-show');
  const save = m.el.querySelector('#save'), test = m.el.querySelector('#test');
  // For an existing channel, send the mask back until an explicit rotation.
  let topic = c.config.topic;
  const pair = async id => {
    show.disabled = save.disabled = test.disabled = true;
    try {
      const info = await post('/notifications/ntfy-pair', { id });
      if (!m.el.isConnected) return;
      if (!id) topic = info.topic;
      show.classList.add('hidden');
      setHTML(qr, html`<div class="inline" style="flex-wrap:wrap;gap:16px">
        <img width="180" height="180" src="${info.qr}" alt="${t('رمز الاشتراك في ntfy', 'ntfy subscription QR')}" style="image-rendering:pixelated">
        <div style="flex:1 1 242px;min-width:0">
          <b>${t('امسح الرمز بكاميرا الهاتف', 'Scan with your phone camera')}</b>
          <p>${t('ثبّت تطبيق ntfy وافتح الرابط على أندرويد للاشتراك تلقائيًا. أرسل إشعارًا تجريبيًا، ثم احفظ القناة.', 'Install ntfy and open the link on Android to subscribe. Send a test, then save.')}</p>
          <details><summary style="cursor:pointer">${t('آيفون أو تعذّر فتح الرابط؟', 'iPhone or link not opening?')}</summary>
            <p>${t('في تطبيق ntfy اختر إضافة اشتراك على ntfy.sh وأدخل هذا المعرّف.', 'Add a subscription on ntfy.sh in the ntfy app using this topic.')}</p>
            <code dir="ltr" style="overflow-wrap:anywhere">${info.topic}</code>
            <button type="button" id="copy-topic" class="btn btn-sm">${tr("Copy")}</button>
          </details>
          <p class="help">${t('القناة عامة. من يعرف المعرّف يستطيع قراءة الرسائل وإرسالها. احتفظ بالرمز لنفسك.', 'Anyone with this topic can read and post alerts. Keep the QR and topic private.')}</p>
          <button type="button" id="rotate-topic" class="btn btn-sm">${t('تغيير المعرّف', 'Change topic')}</button>
        </div></div>`);
      qr.querySelector('#copy-topic').onclick = () => copyText(info.topic);
      qr.querySelector('#rotate-topic').onclick = async () => {
        if (await confirmBox({ title: t('تغيير معرّف القناة', 'Change topic'),
          message: t('بعد الحفظ سيتوقف الإرسال للمعرّف السابق. أعد مسح الرمز على كل هاتف.', 'Saving will stop delivery to the old topic. Scan the new code on all phones.'),
          okText: t('إنشاء رمز جديد', 'New QR') })) await pair(0);
      };
    } catch (err) {
      toastErr(err);
    } finally {
      show.disabled = false;
      test.disabled = save.disabled = !topic;
    }
  };
  show.onclick = () => pair(c.id || 0);
  if (!c.id) pair(0);
  const payload = () => ({ type: 'ntfy', id: c.id || 0, name: form.__name.value, enabled: form.__en.checked,
    config: { topic, ...readFields(form, rules) } });
  test.onclick = () => busy(test, async () => {
    try {
      const r = await post('/notifications/test', payload());
      if (r.ok) toast(t('قبلت ntfy الإشعار. تحقّق من وصوله على الهاتف.', 'ntfy accepted the test. Check your phone.'));
      else toast(r.error, 'bad', 9000);
    } catch (err) { toastErr(err); }
  });
  bindModalForm(form, save, async () => {
    if (c.id) await put('/notifications/' + c.id, payload());
    else await post('/notifications', payload());
    m.close();
    toast(tr("Saved"));
    await reload();
  });
}
