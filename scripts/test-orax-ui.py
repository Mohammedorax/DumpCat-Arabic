from playwright.sync_api import sync_playwright
import json
from pathlib import Path
import sys
with sync_playwright() as pw:
 b=pw.chromium.launch(channel='msedge',headless=True)
 page=b.new_page(timezone_id="America/Los_Angeles",viewport={"width":1280,"height":950})
 errors=[]
 page.on("pageerror",lambda e:errors.append(e.stack or str(e)))
 page.set_default_timeout(4000)
 def handle(route):
  from urllib.parse import urlparse
  url=urlparse(route.request.url).path
  if url.startswith('/api/'):
   data={'/auth/status':{'authenticated':True,'version':'2.6-dev','platform':'windows','user':{'role':'admin','username':'test','id':1}},'/engines':[{'engine':'mssql','methods':[{'id':'mssql_native','title':'SQL','differential':True,'log_archive':True,'icon':'database'}]}],'/servers':[{'engine':'mssql','id':1,'name':'Local'}],'/servers/1/info':{'ok':True,'info':{'engine':'mssql','databases':[]},'support':[]},'/storages':[{'id':1,'name':'local'}],'/cron/preview':{'valid':True,'next':['2026-12-28T02:00:00+03:00','2026-12-29T02:00:00+03:00'],'timezone':'Asia/Aden'},'/settings':{'default_threads':4,'max_concurrent':1,'tool_paths':{},'load_state':{'supported':True}},'/settings/sso':{},'/vault':{'enabled':True,'device_id':'A'*63}}.get(url[4:],[])
   route.fulfill(json=data)
  elif url=='/':route.fulfill(path='web/index.html')
  elif Path('web'+url).is_file():route.fulfill(path='web'+url)
  else:route.fulfill(status=404)
 page.route('**/*',handle)
 page.on("dialog", lambda d:d.accept())
 page.goto('http://localhost/?lang=ar#/jobs/new')
 page.wait_for_timeout(780)
 print(page.locator('body').inner_text()[:245])
 if not page.locator('#suggest-times').count():sys.exit(2)
 page.locator('#suggest-times').click()
 page.wait_for_timeout(550)
 sec=page.locator('#sec-schedule')
 print(sec.inner_text()[:390])
 assert page.locator('input[name=incr_schedule]').input_value()=='0 8,14,20 * * *'
 assert 'الاثنين' in sec.inner_text()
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
 for url in ['settings','vault/files','vault/devices','drills/new']:
  page.goto("http://localhost/?lang=ar&case="+url+"#/"+url)
  page.wait_for_timeout(440)
  print(url,page.locator('body').inner_text()[-105:])
  if url=='settings':
   page.locator('[data-budget="25"]').evaluate('b=>b.click()')
   assert page.locator('[name=engine_cpu]').input_value()=='25'
  if url=='vault/files':
   page.locator('[data-action=new]').first.click(timeout=2000)
   page.select_option('#repeat-schedule','backup',timeout=2000)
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
 assert not errors,errors
 print('PASS Arabic UI')
 b.close()
