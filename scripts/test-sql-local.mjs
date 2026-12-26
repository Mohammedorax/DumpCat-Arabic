import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const source=readFileSync(new URL('../web/assets/js/sql-local.js',import.meta.url));
const {diagnoseSQL,localChoice,autoTarget,splitLAN,chooseLAN,lanPayload}=await import('data:text/javascript;base64,'+source.toString('base64'));
const a={name:'MSSQLSERVER',state:'listening',host:'127.0.0.1',port:1433};
const b={...a,name:'SQLEXPRESS',port:51329,dynamic:true};
const stopped={...a,state:'stopped'};
assert.equal(localChoice([]),null);
assert.equal(localChoice([a,b]),null);
assert.equal(localChoice([stopped,b]),b);
assert.equal(autoTarget(stopped),null);
assert.equal(autoTarget({...a,host:'192.0.2.10'}),null);
assert.deepEqual(autoTarget(b),{host:'127.0.0.1\\SQLEXPRESS',port:0});
assert.deepEqual(autoTarget({...b,port:50312}),autoTarget(b));
assert.equal(chooseLAN([a,b],''),null);
assert.equal(chooseLAN([a],'missing'),null);
assert.equal(chooseLAN([a,b],'sqlexpress'),b);
assert.equal(chooseLAN([b],''),b);
const saved=lanPayload('db-office',b,'');
assert.deepEqual(saved,{host:'lan:db-office\\SQLEXPRESS',port:0,tls_mode:'required'});
assert.deepEqual(splitLAN(saved.host),{host:'db-office',name:'SQLEXPRESS'});
assert.equal(splitLAN('127.0.0.1\\SQLEXPRESS'),null);
assert.equal(lanPayload('db-office',b,'verify').tls_mode,'verify');
assert.throws(()=>lanPayload('db-office',b,'disabled'));
const cases=[
 ['SQL_LAN_HOST','lan-host'],['SQL_LAN_DNS','lan-dns'],['SQL_LAN_BROWSER','lan-browser'],
 ['SQL_LAN_INSTANCE','lan-instance'],['SQL_LAN_POLICY','lan-policy'],
 ['dial tcp 127.0.0.1:1433: connectex: No connection could be made because the target machine actively refused it.','refused'],
 ['TLS Handshake failed: tls: server selected unsupported protocol version 301','version'],['SQL_LOCAL_ROUTE_CHANGED','route'],['SSPI failure','windows'],
 ['SQL_TCP_CLOSED: 127.0.0.1:51230','refused'],['SQL_SERVICE_STOPPED','service'],['SQL_TCP_DISABLED','disabled'],
 ['InitialBytes InitializeSecurityContext failed 8009030e','windows'],['SQL Server 18456','login'],['SQL Server 4060','database'],['permission denied','grants'],
 ['x509: certificate signed by unknown authority','certificate'],['TLS handshake error','tls'],
 ['SQL Server Browser did not resolve instance','browser'],['context deadline exceeded','timeout'],
 ['lookup db: no such host','dns'],['cannot open backup device','folder'],['re-enter the password','changed'],['unknown','other']
];
for(const [message,code] of cases){
 const ar=diagnoseSQL(message);
 assert.equal(ar.code,code,message);
 assert.match(ar.title,/[\u0600-\u06ff]/);
 assert.match(ar.help,/[\u0600-\u06ff]/);
 assert.equal(diagnoseSQL(message,true).code,code);
}
console.log('PASS local SQL selection and '+cases.length+' diagnostic scenarios');
