// Convert only expressions we can edit without changing their meaning.
export const weekdays = ['الأحد','الاثنين','الثلاثاء','الأربعاء','الخميس','الجمعة','السبت'];
const daysEN = ['Sunday','Monday','Tuesday','Wednesday','Thursday','Friday','Saturday'];
const num=(v,min,max)=>/^\d{1,2}$/.test(v)&&Number(v)>=min&&Number(v)<=max;
function expand(s,max) {
  const values = new Set();
  for(const item of s.split(',')){
    const r=item.split('-');
    if(r.length>2||r.some(n=>!num(n,0,max))||+r[0]>+r.at(-1))return null;
    for(let i=+r[0];i<=+r.at(-1);i++)values.add(i);
  }
  return [...values].sort((a,b)=>a-b);
}
export function parse(raw='',folder=false){
  raw=(raw||'').trim();
  const custom={mode:'custom',raw};
  if(!raw)return {mode:'manual'};
  if(folder&&raw==='@backup')return {mode:'backup'};
  const aliases=new Map([['@hourly','0 * * * *'],['@daily','0 0 * * *'],['@midnight','0 0 * * *'],['@weekly','0 0 * * 0'],['@monthly','0 0 1 * *']]);
  const parts=(aliases.get(raw)||raw).split(/\s+/);
  const [m,h,d,month,w]=parts;
  if(parts.length!==5||month!=='*')return custom;
  if(/^\*\/(5|10|15|20|30)$/.test(m)&&parts.slice(1).every(i=>i==='*'))return {mode:'minutes',step:+m.slice(2)};
  if(!num(m,0,59))return custom;
  const minute=+m;
  const range=h.match(/^(\*|(\d+)-(\d+)(?:\/(\d+))?|\*\/(\d+))$/);
  if(range&&d==='*'&&w==='*'){
    const start=+(range[2]??0),end=+(range[3]??23),step=+(range[4]??range[5]??1);
    if(start<end&&end<=23&&step>=1&&step<=23)return {mode:'interval',start,end,step,minute};
    return custom;
  }
  const hours=expand(h,23);
  if(!hours)return custom;
  if(d==='*'&&w==='*')return {mode:'daily',minute,hours};
  if(w==='*'&&num(d,1,31))return {mode:'monthly',minute,hours,day:+d};
  const days=expand(w,6);
  if(d==='*'&&days)return {mode:'weekly',minute,hours,days};
  return custom;
}
export function encode(s){
  if(s.mode==='manual')return '';
  if(s.mode==='backup')return '@backup';
  if(s.mode==='custom')return s.raw.trim();
  if(s.mode==='minutes')return '*/'+s.step+' * * * *';
  if(s.mode==='interval'){
    if(s.start>=s.end)throw Error('range');
    const hours=s.start===0&&s.end===23?'*':s.start+'-'+s.end;
    return s.minute+' '+hours+(s.step===1?'':'/'+s.step)+' * * *';
  }
  if(s.mode==='weekly'&&!s.days?.length)throw Error('days');
  if(!s.hours?.length)throw Error('hours');
  return [s.minute,[...new Set(s.hours)].sort((a,b)=>a-b).join(','),s.mode==='monthly'?s.day:'*','*',s.mode==='weekly'?s.days.join(','):'*'].join(' ');
}
export const two=n=>String(n).padStart(2,'0');
export function clock(h,m,ar){
  return ar?'\u2066'+(h%12||12)+':'+two(m)+'\u2069 '+(h<12?'ص':'م'):two(h)+':'+two(m);
}
export function describe(expr,ar){
  const s=parse(expr,true),t=(a,b)=>ar?a:b;
  const at=s.hours?.map(h=>clock(h,s.minute,ar)).join(t('، ', ', '));
  switch(s.mode){
    case 'manual':return t('تشغيل يدوي فقط','Manual only');
    case 'backup':return t('بعد نجاح نسخ قاعدة بيانات','After a successful database backup');
    case 'daily':return t('يوميًا عند ','Daily at ')+at;
    case 'weekly':return s.days.map(i=>(ar?weekdays:daysEN)[i]).join(t('، ', ', '))+t(' عند ',' at ')+at;
    case 'monthly':return t('يوم '+s.day+' من كل شهر عند ','Day '+s.day+' of each month at ')+at;
    case 'minutes':return t('كل '+s.step+' دقيقة','Every '+s.step+' minutes');
    case 'interval':{
      const span=t(s.step===1?'كل ساعة':s.step===2?'كل ساعتين':'كل '+s.step+(s.step<=10?' ساعات':' ساعة'),s.step===1?'Every hour':'Every '+s.step+' hours');
      const last=s.start+Math.floor((s.end-s.start)/s.step)*s.step;
      return span+t(' من ',' from ')+clock(s.start,s.minute,ar)+t(' حتى ',' to ')+clock(last,s.minute,ar);
    }
    default:{
      const r=s.raw.match(/^@every (\d+)([hms])$/);
      if(r)return t('بفاصل زمني قدره '+r[1]+' '+({h:+r[1]<=10?'ساعات':'ساعة',m:'دقيقة',s:'ثانية'})[r[2]],'Every '+s.raw.slice(7));
      return t('جدول مخصّص',s.raw);
    }
  }
}
// The server returns RFC3339 in the scheduler's zone. Do not convert to the browser's zone.
export function appointment(value,ar){
  const x=String(value).match(/^(\d{4}-\d{2}-\d{2})T(\d{2}):(\d{2})/);
  if(!x)return '—';
  const day=new Intl.DateTimeFormat(ar?'ar-EG-u-nu-latn':'en-GB',{timeZone:'UTC',weekday:'long',day:'numeric',month:'long',year:'numeric'}).format(new Date(x[1]+'T00:00:00Z'));
  return day+' · '+clock(+x[2],+x[3],ar);
}
