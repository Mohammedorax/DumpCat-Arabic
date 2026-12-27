// A recovery profile contains portable preferences only, never credentials,
// executables, destinations, accounts or device-specific paths.
const keys={
  timezone:'string', max_concurrent:'number', engine_cpu:'number', busy_percent:'number',
  work_hours:'boolean',work_from:'number',work_until:'number',work_up:'number',work_down:'number',
  freshness_alerts:'boolean',stale_grace_minutes:'number',digest_weekday:'number',digest_hour:'number',
  binlog_lag_minutes:'number'
};
export function preferences(source){
  const values={};
  for(const [key,type] of Object.entries(keys)){
    const value=source[key];
    if(typeof value!==type || (type==='number'&&!Number.isSafeInteger(value)) ||
       (type==='string'&&value.length>128))throw Error(key);
    values[key]=value;
  }
  return {format:'OraxBAK-preferences-v1',values};
}
export function readProfile(raw){
  const data=JSON.parse(raw);
  if(data?.format!=='OraxBAK-preferences-v1'||!data.values)throw Error('format');
  return preferences(data.values).values;
}
export function healthCounts(jobs){
  const h={checked:0,restored:0,count:0,attention:0};
  for(const job of jobs||[]){
    const rows=job.coverage||[];
    if(job.coverage_error || !rows.length){h.attention++;continue}
    for(const db of rows){
      h.count++;
      if(db.verification==='ok'&&!db.missing)h.checked++;
      if(db.tested_current&&!db.last_failed&&!db.missing)h.restored++;
      if(db.last_failed||db.missing||db.partial||job.stale||job.last_status==='failed'||db.verification!=='ok')h.attention++;
    }
  }
  return h;
}
