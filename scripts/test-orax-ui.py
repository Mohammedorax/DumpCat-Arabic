from playwright.sync_api import sync_playwright
import json
from pathlib import Path
with sync_playwright() as pw:
 b=pw.chromium.launch(channel='msedge',headless=True)
 page=b.new_page(timezone_id="America/Los_Angeles",viewport={"width":1280,"height":950})
 errors=[]
 page.on("pageerror",lambda e:errors.append(e.stack or str(e)))
 page.set_default_timeout(15000)
 def handle(route):
  from urllib.parse import urlparse
  url=urlparse(route.request.url).path
  if url.startswith('/api/'):
   data={'/auth/status':{'authenticated':True,'version':Path('VERSION').read_text().strip(),'platform':'windows','user':{'role':'admin','username':'test','id':1}},'/engines':[{'engine':'mssql','methods':[{'id':'mssql_native','title':'SQL','differential':True,'log_archive':True,'icon':'database'}]}],'/servers':[{'engine':'mssql','id':1,'name':'Local'}],'/servers/1/info':{'ok':True,'info':{'engine':'mssql','databases':[]},'support':[]},'/storages':[{'id':1,'name':'local'}],'/cron/preview':{'valid':True,'next':['2026-12-28T02:00:00+03:00','2026-12-29T02:00:00+03:00'],'timezone':'Asia/Aden'},'/settings':{'default_threads':4,'max_concurrent':1,'tool_paths':{},'load_state':{'supported':True}},'/settings/sso':{},'/vault':{'enabled':True,'device_id':'A'*63,'devices':[{'id':'B'*63,'name':'الفرع','online':True,'remote':[{'id':'d'*32,'name':'ملفات','status':'success','history':[{'at':1798455600,'status':'success','verified':True}]}]}]}}.get(url[4:],[])
   route.fulfill(json=data)
  elif url=='/':route.fulfill(path='web/index.html')
  elif Path('web'+url).is_file():route.fulfill(path='web'+url)
  else:route.fulfill(status=404)
 page.route('**/*',handle)
 page.on("dialog", lambda d:d.accept())
 page.goto('http://localhost/?lang=ar#/jobs/new')
 page.locator('#suggest-times').wait_for(state='visible')
 print(page.locator('body').inner_text()[:245])
 page.locator('#suggest-times').click()
 page.wait_for_function("""() => document.querySelector('input[name=incr_schedule]')?.value === '0 8,14,20 * * *' &&
                              document.querySelector('#sec-schedule')?.innerText.includes('الموعد التالي')""")
 sec=page.locator('#sec-schedule')
 print(sec.inner_text()[:390])
 assert page.locator('input[name=incr_schedule]').input_value()=='0 8,14,20 * * *'
 assert 'الاثنين' in sec.inner_text()
 assert 'يوميًا' in sec.inner_text() and 'الموعد التالي' in sec.inner_text()
 assert all(s not in sec.inner_text() for s in ['Next runs', 'presets','Daily at','5-field','08:00, 14:00','FULL backup'])
 assert not sec.locator('[data-part=raw]').count()
 assert 'عدد قواعد البيانات' in page.locator('#threads-help').inner_text()
 bundle=page.locator('#sql-archive')
 assert bundle.is_visible() and bundle.input_value()==''
 assert not page.locator('#bundle-options').is_visible()
 bundle.select_option('zip')
 assert page.locator('[name=sql_cleanup]').is_checked()
 assert page.locator('[name=verify_only]').is_checked() and page.locator('[name=verify_only]').is_disabled()
 assert page.locator('[name=verify_mode]').input_value()=='all'
 assert page.locator('[name=native_compression]').input_value()=='off'
 assert not page.locator('[name=stream_upload]').is_checked()
 assert 'manifest.json' in page.locator('#bundle-options').inner_text()
 page.locator('[name=sql_cleanup]').uncheck()
 bundle.select_option('7z')
 assert not page.locator('[name=sql_cleanup]').is_checked()
 bundle.select_option('')
 assert page.locator('[name=verify_only]').is_enabled()
 assert page.locator('[name=verify_mode]').input_value()=='one'
 print('PASS SQL archive options, cleanup and mandatory verification')
 assert 'أحدث النسخ' in page.locator('#ret-summary').inner_text()
 page.locator('#sec-advanced summary').first.click()
 assert 'نسخة واحدة' in page.locator('[name=verify_mode] option[value=one]').text_content()
 page.locator('#sec-advanced summary').first.click()
 sec.screenshot(path='time.png')
 page.select_option('#repeat-schedule','weekly')
 page.locator('#main-time [data-list=days][value="2"] + span').click()
 assert page.locator('input[name=schedule]').input_value()=='0 2 * * 0,2'
 page.select_option('#repeat-schedule','interval')
 page.select_option('#main-time [data-part=step]','2')
 page.select_option('#main-time [data-part=start]','8')
 page.select_option('#main-time [data-part=end]','20')
 assert page.locator('input[name=schedule]').input_value()=='0 8-20/2 * * *'
 page.select_option('#repeat-schedule','custom')
 assert page.locator('#main-time [data-part=raw]').input_value()=='0 8-20/2 * * *'
 page.set_viewport_size({"width":390,"height":820})
 assert sec.evaluate('e=>e.scrollWidth<=e.offsetWidth')
 for url in ['settings','recovery','vault/files','vault/devices','drills/new']:
  page.goto("http://localhost/?lang=ar&case="+url+"#/"+url)
  ready={'recovery':'#maintenance-state','settings':'#digest_weekday','vault/files':'[data-action=new]','vault/devices':'summary','drills/new':'#add-assert'}
  page.locator(ready[url]).first.wait_for(state='attached')
  print(url,page.locator('body').inner_text()[-105:])
  if url=='recovery':
   page.locator('#maintenance-state').wait_for(state='visible')
   assert 'جاهزية الاستعادة' in page.locator('body').inner_text()
   assert page.locator('[data-scan="1"]').is_visible()
   assert page.locator('#resume').is_disabled()
   assert page.locator('#export-profile').is_visible()
  if url=='drills/new':
   assert 'إضافة شرط' in page.locator('#add-assert').inner_text()
   assert 'DBCC CHECKDB' in page.locator('#checks-help').inner_text()
   assert 'Notify when' not in page.locator('#drill-form').inner_text()
  if url=='settings':
   assert 'الخميس' in page.locator('#digest_weekday option[value="4"]').text_content()
   assert 'رفع الشعار' in page.locator('#logo-upload').inner_text()
   assert 'رمز وصول' in page.locator('#metrics_access option[value=token]').text_content()
   assert 'توقيت الخادم' in page.locator('[name=timezone]').get_attribute('placeholder')
   page.locator('[data-budget="25"]').evaluate('b=>b.click()')
   assert page.locator('[name=engine_cpu]').input_value()=='25'
  if url=='vault/devices':
   page.locator('summary').filter(has_text='سجل آخر عمليات النسخ').click()
   assert 'اجتاز اختبار الاستعادة' in page.locator('body').inner_text()
   assert not page.locator('[data-action=remote_run]').count()
  if url=='vault/files':
   page.locator('[data-action=new]').first.click(timeout=15000)
   page.select_option('#repeat-schedule','backup',timeout=15000)
   assert page.locator('[data-db]').is_visible()
   page.locator('details summary').filter(has_text='تخصيص الضغط').click()
   assert page.locator('[name=threads]').input_value()=='0'
   assert not page.locator('[name=split_mb]').is_visible()
   page.select_option('[name=format]','zip')
   page.select_option('[name=split_mb]','1024')
   assert page.locator('[name=threads]').is_disabled()
   assert page.locator('[data-volume-note]').is_visible()
   page.select_option('[name=format]','7z')
   assert page.locator('[name=threads]').is_enabled()
   page.keyboard.press("Escape")
   page.wait_for_timeout(150)
 page.goto('http://localhost/?lang=en#/jobs/new')
 page.locator('#suggest-times').click()
 assert page.locator('#main-time .timer-summary').inner_text()=='Daily at 02:00'
 assert page.locator('input[name=incr_schedule]').input_value()=='0 8,14,20 * * *'
 assert not errors,errors
 print('PASS Arabic UI')
 b.close()
