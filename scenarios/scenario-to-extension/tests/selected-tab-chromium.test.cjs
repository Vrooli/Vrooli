// CHROMIUM_BIN=/path/to/chromium node --test selected-tab-chromium.test.cjs
// Exercise actual MV3 background grouping and capture in a disposable profile.
// Only the loopback fixture and a synthetic grant are available to this test.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const http = require('node:http');
const { spawn } = require('node:child_process');
const { once } = require('node:events');

test('Chromium keeps the foreground tab active through agent navigation and preview', {
  skip: !process.env.CHROMIUM_BIN, timeout: 30000,
}, async t => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'agent-tabs-'));
  const dir = path.join(root,'bridge');
  fs.cpSync(path.join(__dirname,'../templates/selected-tab-bridge'),dir,{recursive:true});
  const manifest = require(path.join(dir,'manifest.json'));
  manifest.permissions.push('tabGroups');
  manifest.host_permissions = manifest.optional_host_permissions;
  delete manifest.optional_host_permissions;
  manifest.optional_permissions = ['management'];
  manifest.background.service_worker = 'fixture.js';
  fs.writeFileSync(path.join(dir,'manifest.json'),JSON.stringify(manifest));
  let report;
  const result = new Promise(resolve => {report = resolve;});
  const server = http.createServer((req,res) => {
    if (req.url === '/report') {
      let json = '';
      req.on('data', chunk => {json+=chunk;});
      req.on('end',()=>{report(JSON.parse(json));res.end();});
    } else if (req.url.endsWith('/pair')) {
      res.end(JSON.stringify({session_id:'test',lease_receipt:'test',websocket_url:origin.replace('http','ws')+'/socket',
        expires_at:new Date(Date.now()+60000),permission_profile:{view:true,control:true,effect:'act',url_allow:[origin+'/*']}}));
    } else {
      res.setHeader('Content-Type','text/html');
      res.end('<h1>Test page</h1>');
    }
  });
  server.listen(0,'127.0.0.1');
  await once(server,'listening');
  const origin = 'http://127.0.0.1:'+server.address().port;
  fs.writeFileSync(path.join(dir,'fixture.js'),`
    const base = '${origin}';
    let frame;
    self.WebSocket = class extends EventTarget {
      static OPEN=1;
      constructor(){super();this.readyState=1;setTimeout(()=>this.dispatchEvent(new Event('open')),1);}
      send(raw){
        const msg = JSON.parse(raw);
        if (msg.type==='lease') setTimeout(()=>this.dispatchEvent(new MessageEvent('message',{data:'{"type":"lease_accepted"}'})),5);
        if (msg.type==='previewed') frame=msg.selected_tab.screenshot.width;
      }
      close(){}
    };
    importScripts('service-worker.js');
    chrome.runtime.onInstalled.addListener(async () => {
      let result;
      try {
        const before=await chrome.tabs.create({url:base+'/foreground',active:true});
        await deliverRequest({request_id:'test',destination:'agent-tab',pairing_code:'fixture',bridge_origin:base,
          expires_at:new Date(Date.now()+60000).toISOString()}, {source:base,api:base,agentTabs:true,token:'a'.repeat(64)});
        if (!active) throw Error(lastFailure || 'No active lease');
        const group=await chrome.tabGroups.get(active.groupId);
        await act({request_id:'nav',action:{type:'navigate',url:base+'/next'}},active);
        // Follow the real BAS preview cadence and four-miss limit. A frame
        // overlapping navigation may be discarded by the document guard.
        for (let attempt=0; attempt<4 && !frame; attempt++) {
          await new Promise(resolve=>setTimeout(resolve,500));
          await preview('preview',active);
        }
        const selected=await sharedTab(active);
        result={foreground:(await chrome.tabs.get(before.id)).active,group:group.title,url:selected.url,frame};
        await revoke();
      }catch(err){result={error:String(err)};}
      await fetch(base+'/report',{method:'POST',body:JSON.stringify(result)});
    });`);
  const chrome = spawn(process.env.CHROMIUM_BIN, ['--headless=new','--no-first-run','--disable-background-networking',
    '--user-data-dir='+path.join(root,'profile'),'--disable-extensions-except='+dir,'--load-extension='+dir,'about:blank']);
  let stderr = '';
  chrome.stderr.on('data',chunk=>{stderr=(stderr+chunk).slice(-1200);});
  t.after(async ()=>{
    if(chrome.exitCode===null && chrome.signalCode===null){chrome.kill();await once(chrome,'exit');}
    server.close();
    fs.rmSync(root,{recursive:true,force:true,maxRetries:5});
  });
  const outcome = await Promise.race([result,once(chrome,'exit').then(()=>({error:stderr}))]);
  assert.equal(outcome.error,undefined,outcome.error);
  assert.equal(outcome.group,'Vrooli');
  assert.equal(outcome.foreground,true);
  assert.equal(outcome.url,origin+'/next');
  assert.ok(outcome.frame>0,'no preview returned');
});
