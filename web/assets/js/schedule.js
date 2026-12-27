import {language} from './locale.js';
import {html,setHTML} from './ui.js';
import {post} from './api.js';
import {parse,encode,weekdays,clock,describe,appointment,two} from './timing.js';
const ar=language==='ar', t=(a,b)=>ar?a:b;
const seq=(count,start=0)=>Array.from({length:count},(_,i)=>i+start);
const dayNames=ar?weekdays:['Sunday','Monday','Tuesday','Wednesday','Thursday','Friday','Saturday'];
const field=(k,label,items,v,fmt=String)=>html`<label>${label}<select data-part="${k}">${items.map(i=>html`<option value="${i}" ${v===i?'selected':''}>${fmt(i)}</option>`)}</select></label>`;
const checks=(key,list,values,fmt)=>list.map(i=>html`<label class="timer-chip"><input data-list="${key}" type="checkbox" value="${i}" ${values.includes(i)?'checked':''}><span>${fmt(i)}</span></label>`);

export function scheduleField(name,value,label){
  return html`<div class="timer-editor">
    <label for="repeat-${name}" class="timer-label">${label}</label>
    <input type="hidden" name="${name}" value="${value}">
    <select id="repeat-${name}" data-mode></select>
    <div data-options></div>
    <div class="timer-summary" aria-live="polite"></div>
    <div data-preview class="help"></div>
  </div>`;
}

export function bindSchedule(input,onPreview=()=>{},folder=false){
  const root=input.closest('.timer-editor'), mode=root.querySelector('[data-mode]');
  const options=root.querySelector('[data-options]'), desc=root.querySelector('.timer-summary'), next=root.querySelector('[data-preview]');
  const modes={manual:t('تشغيل يدوي فقط','Manual only'),daily:t('كل يوم','Every day'),weekly:t('أيام محددة من الأسبوع','Selected weekdays'),monthly:t('كل شهر','Monthly'),interval:t('كل عدد من الساعات','Hourly interval'),minutes:t('كل عدد من الدقائق','Minute interval')};
  if(folder)modes.backup=t('بعد نجاح نسخ قاعدة بيانات','After a successful database backup');
  modes.custom=t('متقدم · تعبير مخصّص (cron)','Advanced · custom expression (cron)');
  setHTML(mode,Object.entries(modes).map(([k,v])=>html`<option value="${k}">${v}</option>`));
  let timer,rev=0,s;
  function preview(){
    const expr=input.value, mine=++rev;
    clearTimeout(timer);
    mode.setCustomValidity('');
    desc.textContent=describe(expr,ar);
    next.textContent='';
    if(!expr||expr==='@backup'){onPreview(null);return}
    timer=setTimeout(async()=>{
      try{
        const r=await post('/cron/preview',{expr});
        if(mine!==rev||!root.isConnected)return;
        if(!r.valid||!r.next?.length){
          const msg=t('تعذّر تحديد موعد. راجع الجدول أو اختر التكرار من القائمة.',r.error||'No upcoming date. Check your schedule.');
          mode.setCustomValidity(msg);next.textContent=msg;onPreview({});return;
        }
        const dates=r.next.slice(0,3).map(v=>appointment(v,ar));
        setHTML(next,html`<details><summary>${t('الموعد التالي · ','Next run · ')}${dates[0]}</summary>
          ${dates.slice(1).map(d=>html`<div>${d}</div>`)}
          <div>${t('حسب المنطقة الزمنية في الإعدادات','Time zone in Settings')} <bdi>${r.timezone==='Local'?t('توقيت الخادم','Server time'):r.timezone}</bdi></div></details>`);
        onPreview(r);
      }catch{if(mine===rev)next.textContent=t('تعذّر جلب المواعيد من الخادم.','Preview unavailable.')}
    },280);
  }
  function draw(){
    const m=s.mode;
    mode.value=m;
    const minute=field('minute',t('الدقيقة','Minute'),seq(60),s.minute,two);
    const hour=h=>clock(h,0,ar);
    if(m==='custom')setHTML(options,html`<label>${t('صيغة الجدول المتقدّم','Advanced schedule')}<input data-part="raw" dir="ltr" type="text" required value="${s.raw}"></label>
      <div class="help">${t('للمختصين فقط. من اليسار إلى اليمين، الدقيقة ثم الساعة ثم يوم الشهر ثم الشهر ثم يوم الأسبوع. النجمة تعني كل القيم والأحد رقمه صفر.','Minute, hour, day of month, month, weekday (0 = Sunday). * means any value.')}</div>`);
    else if(m==='minutes')setHTML(options,field('step',t('عدد الدقائق','Minutes'),[5,10,15,20,30],s.step));
    else if(m==='interval')setHTML(options,html`<div class="timer-grid">${field('step',t('كل كم ساعة؟','Every N hours'),seq(23,1),s.step)}
      ${minute}${field('start',t('من الساعة','From hour'),seq(24),s.start,hour)}${field('end',t('حتى الساعة','Through hour'),seq(24),s.end,hour)}</div>`);
    else if(['daily','weekly','monthly'].includes(m))setHTML(options,html`
      ${m==='weekly'?html`<fieldset><legend>${t('أيام النسخ','Weekdays')}</legend>${checks('days',seq(7),s.days,i=>dayNames[i])}</fieldset>`:''}
      ${m==='monthly'?html`${field('day',t('اليوم من الشهر','Day of month'),seq(31,1),s.day)}
        <div class="help">${t('يتخطى الأشهر التي لا يوجد فيها اليوم المحدد.','Months without that date are skipped.')}</div>`:''}
      <div class="timer-grid">${field('hour',t('الساعة','Hour'),seq(24),s.hours[0],hour)}${minute}</div>
      <details ${s.hours.length>1?'open':''}><summary>${t('اختيار أكثر من ساعة في اليوم','Multiple times a day')}</summary>
        <div class="help">${t('حدّد الساعات المطلوبة. تُطبّق الدقيقة نفسها على كل ساعة.','Select hours. The same minute applies to all hours.')}</div>
        <fieldset>${checks('hours',seq(24),s.hours,h=>ar?(h%12||12)+(h<12?' ص':' م'):two(h))}</fieldset></details>`);
    else options.replaceChildren();
  }
  function save(){
    try{
      const value=encode(s);
      if(s.mode==='custom'&&!value)throw Error('custom');
      input.value=value;preview();
      input.dispatchEvent(new Event('change',{bubbles:true}));
    }catch(e){
      clearTimeout(timer);rev++;
      const msg=t(({hours:'حدّد ساعة واحدة على الأقل.',days:'حدّد يومًا واحدًا على الأقل.',range:'يجب أن تكون ساعة النهاية بعد ساعة البداية.'})[e.message]||'اكتب تعبيرًا أو اختر التشغيل اليدوي.','Check selected times and days.');
      mode.setCustomValidity(msg);desc.textContent=msg;next.textContent='';
    }
  }
  mode.onchange=()=>{
    const step=mode.value==='minutes'?15:4;
    s={hours:s.hours?.length?s.hours:[folder?23:2],minute:s.minute??0,days:s.days||[0],day:s.day||1,step,start:0,end:23,raw:input.value==='@backup'?'':input.value,mode:mode.value};
    draw();save();
  };
  options.oninput=e=>{
    const el=e.target,k=el.dataset.part,list=el.dataset.list;
    if(list){
      s[list]=Array.from(options.querySelectorAll('[data-list="'+list+'"]:checked'),x=>+x.value);
      if(list==='hours')options.querySelector('[data-part=hour]').value=s.hours[0]??'';
    }else if(k==='hour'){
      s.hours=[...new Set([+el.value,...s.hours.slice(1)])].sort((a,b)=>a-b);
      for(const box of options.querySelectorAll('[data-list=hours]'))box.checked=s.hours.includes(+box.value);
      el.value=s.hours[0];
    }else if(k)s[k]=k==='raw'?el.value:+el.value;
    else return;
    save();
  };
  function sync(){s=parse(input.value,folder);draw();preview()}
  input.addEventListener('input',sync);sync();
}
