import worker, {PairRoom} from './pair.mjs';
import assert from 'node:assert/strict';
const rooms=new Map();
const env={ROOMS:{idFromName:n=>n,get(name){
 if(!rooms.has(name)){
  const values=new Map();
  const storage={get:k=>values.get(k),put:(k,v)=>values.set(k,structuredClone(v)),setAlarm:()=>{},deleteAll:()=>values.clear()};
  const room=new PairRoom({storage,blockConcurrencyWhile:fn=>fn()});
  rooms.set(name,{fetch:(url,init)=>room.fetch(new Request(url,init))});
 }
 return rooms.get(name);
}}};
const dev=c=>Array(8).fill(c.repeat(7)).join('-');
const send=(action,id,opts={},ip='10.1.1.1')=>{
 const body=JSON.stringify({action,id,...opts});
 return worker.fetch(new Request('https://test/pair',{method:'POST',headers:{'cf-connecting-ip':ip,'content-length':String(body.length),'content-type':'application/json'},body}),env);
};
const a=dev('A'),b=dev('B');
const {code,token}=await (await send('new',a)).json();
assert.match(code,/^\d{6}$/);
assert.equal((await send('join',a,{code})).status,404);
assert.equal((await (await send('poll',a,{code,token})).json()).pending,true);
assert.equal((await (await send('join',b,{code})).json()).id,a);
assert.equal((await send('join',b,{code})).status,404);
assert.equal((await send('poll',b,{code,token})).status,404);
assert.equal((await send('poll',a,{code,token:'x'.repeat(36)})).status,404);
assert.equal((await (await send('poll',a,{code,token})).json()).id,b);
assert.equal((await send('poll',a,{code,token})).status,404);
const second=await (await send('new',a)).json();
assert.equal((await send('join',b,{code:second.code})).status,429);
const now=Date.now(); Date.now=()=>now+181000;
assert.equal((await send('join',b,{code:second.code})).status,404);
assert.equal((await send('new','bad')).status,404);
console.log('PASS two-sided exchange, single claim, wrong owner, throttling and expiry');
