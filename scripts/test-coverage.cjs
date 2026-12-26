const {readFileSync}=require("fs"), assert=require("assert/strict");
const source=f=>readFileSync('web/assets/js/'+f,'utf8');
const helpers=source('ui.js').split("class Raw")[1].split("export function setHTML")[0].replaceAll('export ','');
const page=source('pages/dashboard.js').split('const label=')[1].split('function progress')[0];
const render=Function('document','tr','canOperate','fmtDate','class Raw'+helpers+'const label='+page+';return coverageTable;');
const a={id:2,enabled:true,name:"Nightly",server_name:"local",coverage:[{name:"طلب",backup_id:12,backup_at:"today",verification:"ok",drill_id:19,drill_at:"12:00",tested_current:true},{name:"<No test>",backup_id:12,verification:"ok",drill_id:4,drill_at:"yesterday",last_failed:true},{name:"Missing",missing:true}],next_at:"tomorrow"};
const plan=[{drill:{id:7,job_id:2,databases:["طلب"]}}];
for(const lang of ["ar","en"]){
 const r=String(render({documentElement:{lang}},x=>x,()=>true,x=>x)([a],plan));
 assert.equal((r.match(/data-v2-run="\/drills\/7\/run"/g)||[]).length,1);
 assert.ok(r.includes('data-v2-run="/drills/7/run" data-backup="12"'));
 assert.ok(r.includes('href="#/drill-runs/19"')&&r.includes('href="#/runs/12"')&&r.includes("tomorrow"));
 assert.ok(r.includes("&lt;No test&gt;")&&!r.includes("<No test>"));
 for (const label of lang==="ar"?["فشل آخر اختبار","غائبة عن آخر نسخة","اختُبرت هذه النسخة"]:["Last drill failed","Absent from last backup","This backup tested"])assert.ok(r.includes(label),label);
 const v=String(render({documentElement:{lang}},x=>x,()=>false,x=>x)([a],plan));assert.ok(!v.includes("data-v2-run"));
 console.log("PASS dashboard coverage, links, viewer permissions, escaped names",lang);
}
