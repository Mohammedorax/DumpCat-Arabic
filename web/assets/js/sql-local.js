export function diagnoseSQL(message, en=false) {
 const m=String(message||'').toLowerCase();
 const result=(code,ar,fix,title,help)=>({code,title:en?title:ar,help:en?help:fix});
 if(m.includes('sql_lan_host'))return result('lan-host','أدخل عنوان خادم داخل الشبكة المحلية','اكتب اسم جهاز واحد أو عنوانه الخاص فقط، من دون اسم المثيل أو المنفذ. إذا كان الاسم يشير إلى عنوان عام، استخدم العنوان الخاص.','Use a private network host','Enter one private host name or IP without the instance or port. Public addresses are not accepted.');
 if(m.includes('sql_lan_dns'))return result('lan-dns','تعذّر العثور على الخادم','تأكّد من اسم الجهاز واتصاله بالشبكة المحلية، أو أدخل عنوانه الخاص.','Host not found','Check the server name or use its private IP.');
 if(m.includes('sql_lan_browser'))return result('lan-browser','لم يعلن الخادم عن مثيلات متاحة','تحقّق من تشغيل SQL Server Browser وإتاحة UDP 1434 داخل الشبكة الخاصة. إذا كانت الخدمة معطّلة أو كان المثيل مخفيًا، استخدم الإدخال اليدوي بمنفذ TCP المعروف.','No SQL instances advertised','Check SQL Server Browser and private UDP 1434 connectivity. For hidden instances or a disabled Browser, enter the known TCP port manually.');
 if(m.includes('sql_lan_instance'))return result('lan-instance','المثيل المختار غير متاح','حدّث القائمة واختر المثيل الصحيح. لم يغيّر البرنامج وجهة الاتصال تلقائيًا.','Selected instance unavailable','Refresh the list and select the exact instance.');
 if(m.includes('sql_lan_policy'))return result('lan-policy','راجع إعدادات الاتصال بالشبكة','اختر مثيلًا واستخدم حساب SQL Server مع التشفير. مصادقة ويندوز المدمجة والتوافق مع TLS القديم متاحان محليًا فقط.','Check LAN settings','Choose an instance and use SQL authentication with encryption. Integrated login and legacy TLS are local only.');
 if(/sql_service_stopped/.test(m))return result('service','خدمة SQL Server متوقفة','شغّل خدمة المثيل من SQL Server Configuration Manager ثم اضغط تحديث المثيلات.','SQL Server is stopped','Start the selected SQL Server service and refresh instances.');
 if(/sql_tcp_disabled/.test(m))return result('disabled','بروتوكول TCP/IP معطّل','في SQL Server Configuration Manager افتح Network Configuration ثم Protocols للمثيل وفعّل TCP/IP. أعد تشغيل خدمة المثيل في وقت مناسب ثم حدّث القائمة.','TCP/IP is disabled','Enable TCP/IP in SQL Server Configuration Manager, restart the instance during maintenance, then refresh.');
 if(/re-enter.*password/.test(m))return result('changed','تغيّرت بيانات الاتصال','أعد إدخال كلمة المرور لتأكيد الوجهة الجديدة. لا تُرسل كلمة المرور المحفوظة إلى عنوان مختلف.','Connection settings changed','Re-enter the password to confirm the new destination.');
 if(/8009030e|sec_e_no_credentials/.test(m))return result('windows','بيانات اعتماد ويندوز غير متاحة في جلسة التشغيل','شغّل التطبيق من حساب ويندوز المخوّل. إذا كان يعمل كخدمة فتحقّق من حساب الخدمة، أو اختر الدخول بحساب SQL Server.','Windows credentials are unavailable in this session','Run the app under an authorized Windows account, check the service identity or select SQL Server authentication.');
 if(/sql_local_route_changed/.test(m))return result('route','تغيّر مسار الاتصال المحلي','حدّث المثيلات وتحقّق من العنوان والمنفذ. يمنع وضع التوافق إعادة التوجيه إلى خادم آخر.','Local endpoint changed','Refresh the instance and port. Local compatibility connections cannot be redirected.');
 if(/initializesecuritycontext|sql_windows_host|acquirecredentialshandle|sspi|untrusted domain|18452/.test(m))return result('windows','تعذّرت مصادقة ويندوز','تحقّق من صلاحية حساب تشغيل البرنامج أو الخدمة. لاستخدام حساب SQL Server، أزل تحديد «استخدام حساب ويندوز» وأدخل بيانات الدخول.','Windows authentication failed','Check the engine or service account, or uncheck Windows authentication and enter a SQL login.');
 if(/\b18456\b|login failed|authentication failed|فشل تسجيل الدخول/.test(m))return result('login','تم الوصول إلى SQL Server ورفض تسجيل الدخول','تحقّق من الحساب وكلمة المرور ونمط المصادقة. مع مصادقة ويندوز تأكّد من صلاحية حساب تشغيل البرنامج أو الخدمة.','SQL Server rejected the login','Check the account, password and authentication mode. Windows authentication uses the engine or service identity.');
 if(/\b4060\b|cannot open database|\b916\b/.test(m))return result('database','تعذّر فتح قاعدة البيانات','تحقّق من أن القاعدة متاحة وأن الحساب مرتبط بها وله صلاحية الاتصال.','Database unavailable','Check that the database is online and the login is mapped to it.');
 if(/x509|certificate|شهادة/.test(m))return result('certificate','تعذّر التحقق من شهادة الخادم','استخدم اسم الخادم المطابق للشهادة واختر شهادة الجهة المصدّرة الموثوقة.','Certificate validation failed','Use a host name covered by the certificate and a trusted CA.');
 if(/server selected unsupported protocol version/.test(m))return result('version','إصدار التشفير الذي يطلبه الخادم قديم','حدّث SQL Server وويندوز لدعم TLS 1.2. يقتصر التوافق التلقائي على مثيلات ويندوز القديمة المسجّلة محليًا عند اختيار «تلقائي».','Server requires an older TLS version','Update SQL Server and Windows for TLS 1.2. Auto compatibility is limited to registered legacy loopback instances.');
 if(/tls|ssl|prelogin|pre-login|handshake|encryption/.test(m))return result('tls','تعذّر التفاوض على التشفير','راجع تحديثات SQL Server وويندوز لدعم TLS 1.2 وصحة الشهادة. لم يغيّر البرنامج إعداد التشفير.','Encryption handshake failed','Check SQL Server and Windows TLS 1.2 support and certificate settings. Encryption settings were not changed.');
 if(/sql_tcp_closed|\b10061\b|actively refused|connection refused|رفض.*الاتصال/.test(m))return result('refused','رُفض الاتصال قبل فحص كلمة المرور','حدّث المثيلات واختر المنفذ المعروض. تأكد من تشغيل خدمة المثيل وتفعيل TCP/IP. للخادم البعيد راجع عنوانه والمنفذ وقواعد الشبكة الخاصة.','TCP connection refused before login','Refresh instances and check the SQL service, TCP/IP and port. For remote hosts, check private network access.');
 if(/sql server browser|instance.*(not found|resolve|lookup)|querying.*instance|\b1434\b|getting port/.test(m))return result('browser','تعذّر تحديد منفذ المثيل','اختر المثيل المحلي من القائمة، أو أدخل منفذه الفعلي يدويًا. يتطلب البحث بالاسم على خادم بعيد خدمة SQL Server Browser.','Instance port not found','Select a local instance or enter its actual TCP port. Remote discovery needs SQL Server Browser.');
 if(/no such host|11001|name resolution|server misbehaving/.test(m))return result('dns','تعذّر العثور على اسم الخادم','راجع اسم الجهاز أو عنوانه داخل الشبكة. استخدم المثيلات المحلية فقط إذا كانت القاعدة على جهاز البرنامج نفسه.','Host name not found','Check DNS and the server name, or select an instance on this computer.');
 if(/timeout|timed out|deadline exceeded|10060|unreachable|no route/.test(m))return result('timeout','انتهت مهلة الاتصال أو تعذّر الوصول','راجع العنوان والمنفذ ومسار الشبكة الخاصة وقواعد الجدار الناري. لا يلزم فتح المنفذ للإنترنت.','Server unreachable or timed out','Check the address, port, private network route and firewall rules.');
 if(/backup folder|access is denied|operating system error|cannot open backup device|directory|permission denied.*path/.test(m))return result('folder','تعذّر الوصول إلى مجلد النسخ','راجع مسار المجلد لدى SQL Server ولدى البرنامج وصلاحيات حسابَي الخدمتين عليه.','Backup folder inaccessible','Check both folder paths and permissions for the SQL Server and backup service accounts.');
 if(/permission|denied|229\b|262\b|does not have access|db_backupoperator/.test(m))return result('grants','صلاحيات الحساب غير كافية','راجع صلاحية BACKUP DATABASE على القواعد المطلوبة. قد تتطلّب قراءة ترويسات النسخ أو التحقق منها صلاحيات إضافية.','Insufficient permissions','Review BACKUP DATABASE permissions and any additional rights required to read or verify backup headers.');
 return result('other','لم يكتمل اختبار الاتصال','راجع التفاصيل أدناه وسجل أخطاء SQL Server وتحقق من المثيل المحدد.','Connection check failed','Review the details and SQL Server error log for this instance.');
}

export function localChoice(list) {
 const ready=list.filter(v=>v.state==='listening' && v.port>0);
 return ready.length===1?ready[0]:null;
}

export function autoTarget(v){
 return v && v.state==='listening' && (v.host==='127.0.0.1'||v.host==='::1') ? {host:v.host+'\\'+v.name,port:0} : null;
}

export function splitLAN(value){
 const m=/^lan:([^\\]+)\\([A-Za-z_][A-Za-z0-9_$]{0,15})$/.exec(value||'');
 return m?{host:m[1],name:m[2]}:null;
}

export function chooseLAN(list,expected){
 if(expected)return list.find(x=>x.name.toLowerCase()===expected.toLowerCase())||null;
 return list.length===1?list[0]:null;
}

export function lanPayload(host,instance,mode){
 if(!host||!instance||!instance.port||mode==='disabled')throw new Error('SQL_LAN_POLICY');
 return {host:'lan:'+host+'\\'+instance.name,port:0,tls_mode:mode==='verify'?'verify':'required'};
}
