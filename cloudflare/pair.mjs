// Only opaque Syncthing identifiers enter this short-lived rendezvous.
// No file transfer, connection credentials, routing commands or account records.
const ttl=180000;
const valid=id=>typeof id==='string'&&/^[A-Z2-7]{7}(?:-[A-Z2-7]{7}){7}$/.test(id);
const reply=(data,status=200)=>Response.json(data,{status,headers:{'cache-control':'no-store'}});
const denied=()=>reply({error:'unavailable'},404);
const maxBytes=512;

// Count bytes as they arrive. Some clients stream the body without a length.
async function readMessage(req) {
  const length=req.headers.get('content-length');
  if (!req.body || (length!==null && (!/^\d+$/.test(length) || Number(length)>maxBytes))) return null;
  const reader=req.body.getReader();
  const bytes=new Uint8Array(maxBytes);
  let used=0;
  try {
    for (;;) {
      const {done,value}=await reader.read();
      if (done) break;
      if (value.byteLength>maxBytes-used) {
        await reader.cancel();
        return null;
      }
      bytes.set(value,used);
      used+=value.byteLength;
    }
    if (length!==null && used!==Number(length)) return null;
    return JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(bytes.subarray(0,used)));
  } catch {
    return null;
  } finally {
    reader.releaseLock();
  }
}

export class PairRoom {
  constructor(ctx){ this.ctx=ctx }
  async alarm(){
    const storage=this.ctx.storage;
    const v=await storage.get('value');
    if(v&&v.until>Date.now())await storage.setAlarm(v.until);
    else await storage.deleteAll();
  }
  async fetch(req){
    const msg=await req.json();
    const storage=this.ctx.storage;
    return this.ctx.blockConcurrencyWhile(async()=>{
      const now=Date.now();
      let v=await storage.get('value');
      if(v&&v.until<=now)v=null;
      const save=async x=>{
        await storage.setAlarm(x.until);
        await storage.put('value',x);
      };
      if(msg.action==='limit'){
        const rate=v||{until:now+60000,count:0};
        if(++rate.count>msg.max)return reply({error:'rate'},429);
        await save(rate);return reply({ok:true});
      }
      if(msg.action==='new'){
        if(v)return reply({},409);
        const token=crypto.randomUUID();
        await save({id:msg.id,until:now+ttl,token});
        return reply({code:msg.code,token});
      }
      if(!v)return denied();
      if(msg.action==='join'){
        if(v.peer||msg.id===v.id)return denied();
        v.peer=msg.id;
        await save(v);
        return reply({id:v.id});
      }
      if(msg.action==='poll'&&msg.id===v.id&&v.token===msg.token){
        if(!v.peer)return reply({pending:true});
        await storage.deleteAll();
        return reply({id:v.peer});
      }
      return denied();
    });
  }
}

export default {
 async fetch(req,env){
   if(req.method!=='POST'||new URL(req.url).pathname!=='/pair'||req.headers.has('origin')||
      req.headers.get('content-type')?.split(';',1)[0].trim().toLowerCase()!=='application/json')return denied();
   const m=await readMessage(req);
   if(!m||!['new','join','poll'].includes(m.action)||!valid(m.id))return denied();
   const call=(name,v)=>env.ROOMS.get(env.ROOMS.idFromName(name)).fetch('https://internal/',{method:'POST',body:JSON.stringify(v)});
   {
     const ip=req.headers.get('cf-connecting-ip');
     if(!ip)return denied();
     const limit=await call('rate:'+(m.action==='poll'?'poll:':'')+ip,{action:'limit',max:m.action==='poll'?20:5});
     if(!limit.ok)return limit;
   }
   if(m.action==='poll'&&(typeof m.token!=='string'||m.token.length!==36))return denied();
   if(m.action==='new'){
     for(let i=0;i<4;i++){
       const code=String(100000+crypto.getRandomValues(new Uint32Array(1))[0]%900000);
       const r=await call('room:'+code,{action:'new',id:m.id,code});
       if(r.status!==409)return r;
     }
     return denied();
   }
   if(typeof m.code!=='string'||!/^\d{6}$/.test(m.code))return denied();
   return call('room:'+m.code,{action:m.action,id:m.id,token:m.token});
 }
};
