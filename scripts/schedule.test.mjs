import assert from 'node:assert/strict';
import {parse,encode,describe,appointment} from '../web/assets/js/timing.js';
const samples=['0 2 * * *','0 8,14,20 * * *','15 8-20/2 * * *','30 3 * * 0','0 8,14 * * 1,4','0 11 5 * *','*/15 * * * *','0 */6 * * *','@every 6h','0 1 * * MON-FRI','@backup','','0 4 1 1 * *'];
for(const str of samples)assert.equal(encode(parse(str,true)),str);
for(let h=0;h<24;h++)for(let minute=0;minute<60;minute++){
 const str=minute+' '+h+' * * *';
 assert.equal(encode(parse(str)),str);
}
assert.equal(parse('0 2 * * 1-6').days.join(','),'1,2,3,4,5,6');
assert.equal(parse('0 8-20/2 * * *').step,2);
for(const step of [1,2,3,6,12,23]){
 const hourly={mode:'interval',start:8,end:20,step,minute:15};
 assert.deepEqual(parse(encode(hourly)),hourly);
}
assert.equal(parse('15 8-20 * * 1').mode,'weekly');
assert.equal(parse('15 8-20 5 * *').mode,'monthly');
assert.equal(describe('15 8-20 * * *',false),'Every hour from 08:15 to 20:15');
assert.equal(parse('0 8-20/2 * 2 *').mode,'custom');
assert.equal(parse('0 1 1 * 3').mode,'custom');
assert.equal(parse('0 25 * * *').mode,'custom');
assert.equal(parse('@every 6h').mode,'custom');
assert.equal(parse('@backup').mode,'custom');
assert.equal(describe('0 8,14,20 * * *',true).replace(/[\u2066\u2069]/g,''),'يوميًا عند 8:00 ص، 2:00 م، 8:00 م');
assert.equal(appointment('2026-12-28T02:00:00+03:00',true).includes('2:00'),true);
assert.equal(appointment('2026-12-28T02:00:00+03:00',true).includes('الاثنين'),true);
assert.throws(()=>encode({mode:'weekly',days:[]}));
assert.throws(()=>encode({mode:'interval',start:19,end:8}));
assert.throws(()=>encode({mode:'daily',hours:[]}));
console.log('PASS schedule model, time zone, labels and validation');
