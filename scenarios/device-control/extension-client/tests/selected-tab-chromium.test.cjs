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

test('Chromium keeps the foreground tab active through agent navigation, preview and trusted input', {
  skip: !process.env.CHROMIUM_BIN, timeout: 30000,
}, async t => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'agent-tabs-'));
  const dir = path.join(root,'bridge');
  fs.cpSync(path.resolve(__dirname,'../../extension'),dir,{recursive:true});
  const manifest = require(path.join(dir,'manifest.json'));
  // tabGroups and site access are required permissions now, so no runtime
  // gesture is needed; keep the fixture manifest in the required shape.
  if (!manifest.permissions.includes('tabGroups')) manifest.permissions.push('tabGroups');
  manifest.optional_permissions = (manifest.optional_permissions || []).filter(name => name !== 'tabGroups');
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
      res.end(JSON.stringify({session_id:'test',lease_receipt:'test',websocket_url:origin.replace('http','ws')+'/api/v1/browser/bridge/socket?ticket=fixture',
        expires_at:new Date(Date.now()+60000),permission_profile:{view:true,control:true,effect:'act',url_allow:[origin+'/*']}}));
    } else {
      res.setHeader('Content-Type','text/html; charset=utf-8');
      res.end(`<!doctype html><form><input type="hidden" name="csrf_token"><input id="example-field" style="position:absolute;left:0;top:0;width:160px;height:50px"></form>
        <input type="password" style="position:absolute;left:200px;top:0;width:160px;height:50px">
        <input autocomplete="cc-number" id="card" style="position:absolute;left:390px;top:0;width:130px;height:50px">
        <label for="field-a" style="position:absolute;left:544px;top:56px">Verification code</label>
        <input id="field-a" style="position:absolute;left:544px;top:0;width:140px;height:50px">
        <div style="position:absolute;left:544px;top:85px;width:180px">
          <span id="field-label">API key</span><input id="field-b" aria-labelledby="field-label">
          <label>認証コード<input id="field-c"></label>
          <label>كلمة المرور<input id="field-d"></label>
        </div>
        <input id="api_key" style="position:absolute;left:390px;top:150px;width:130px;height:50px">
        <div id="editor" contenteditable style="position:absolute;left:20px;top:205px;width:180px;height:44px">Before</div>
        <label for="card" id="card-label" style="position:absolute;left:390px;top:75px">Payment</label>
        <script>
          const shadow = document.body.appendChild(document.createElement('div')).attachShadow({mode:'open'});
          shadow.innerHTML = '<input style="position:absolute;left:0;top:80px;width:160px;height:50px"><input type="password" style="position:absolute;left:200px;top:80px;width:160px;height:50px">';
          window.events = [];
          for (const name of ['pointerdown','click','input','keydown']) {
            document.addEventListener(name, e => events.push([name,e.isTrusted,e.composedPath()[0].value]));
          }
        </script>`);
    }
  });
  server.listen(0,'127.0.0.1');
  await once(server,'listening');
  const origin = 'http://127.0.0.1:'+server.address().port;
  fs.writeFileSync(path.join(dir,'fixture.js'),`
    const base = '${origin}';
    let frame, reply, observationStart, observationStopped, observationEvents = [];
    self.WebSocket = class extends EventTarget {
      static OPEN=1;
      constructor(){super();this.readyState=1;setTimeout(()=>this.dispatchEvent(new Event('open')),1);}
      send(raw){
        const msg = JSON.parse(raw);
        if (msg.type === 'observation_started') { observationStart = msg; return; }
        if (msg.type === 'observation_stopped') { observationStopped = msg; return; }
        if (msg.type === 'observation_event') { observationEvents.push(msg); return; }
        reply=msg; if (msg.type==='lease') setTimeout(()=>this.dispatchEvent(new MessageEvent('message',{data:'{"type":"lease_accepted"}'})),5);
        if (msg.type==='previewed') frame=msg.selected_tab.screenshot.width;
      }
      close(){}
    };
    importScripts('service-worker.js');
    chrome.runtime.onInstalled.addListener(async () => {
      let result;
      try {
        const before=await chrome.tabs.create({url:base+'/foreground',active:true});
        const prior=await chrome.tabs.create({url:base+'/prior',active:false});
        const existing=await chrome.tabs.group({tabIds:[prior.id]});
        await chrome.tabGroups.update(existing,{title:'Vrooli',color:'cyan'});
        await chrome.storage.session.clear();
        await deliverRequest({request_id:'test',destination:'agent-tab',pairing_code:'fixture',bridge_origin:base,
          expires_at:new Date(Date.now()+60000).toISOString()}, {source:base,api:base,agentTabs:true,token:'a'.repeat(64)});
        if (!active) throw Error(lastFailure || 'No active lease');
        const group=await chrome.tabGroups.get(active.groupId);
        if(group.id!==existing || active.tabId===prior.id) throw Error('Expected a fresh tab in the existing group');
        if((await chrome.tabs.get(prior.id)).url!==base+'/prior') throw Error('Existing tab changed');
        await act({request_id:'nav',present:true,action:{type:'navigate',url:base+'/next'}},active);
        const contacts=[reply.activity];
        // Dedicated agent tabs and selected personal tabs have different field
        // grants. Verify explicit private regions on the dedicated tab, revoke
        // it and prove the protection on an independently paired personal tab.
        const owned = await sharedTab(active);
        if (!active.agentTab || owned.url !== base+'/next') throw Error('Dedicated navigation failed');
        await chrome.scripting.executeScript({target:{tabId:owned.id},func:()=>{
          document.querySelector('#example-field').setAttribute('data-private','');
        }});
        await act({request_id:'private',action:{type:'type',selector:'#example-field',value:'refuse'}},active);
        if (reply.reason !== 'input_unavailable') throw Error('Private agent field accepted input');
        const oldLease=active;
        await revoke();
        if (leaseIsLive(oldLease)) throw Error('Dedicated lease survived revocation');
        const personal=await chrome.tabs.create({url:base+'/next',active:false});
        for(let n=0;n<100 && (await chrome.tabs.get(personal.id)).status!=='complete';n++) {
          await new Promise(resolve=>setTimeout(resolve,25));
        }
        await pairSelectedTab({origin:base,pairingCode:'fixture',tabId:personal.id,tabURL:base+'/next',background:true});
        if (active.agentTab || active.tabId!==personal.id) throw Error('Wrong selected tab');
        // Follow the real Device Control preview cadence and four-miss limit. A frame
        // overlapping navigation may be discarded by the document guard.
        for (let attempt=0; attempt<4 && !active.previewFrame; attempt++) {
          await new Promise(resolve=>setTimeout(resolve,500));
          await preview('preview',active);
        }
        const selected=await sharedTab(active);
        const f=active.previewFrame;
        if(!f) throw Error("No stable preview after navigation: "+reply?.error);
        async function input(type,value,x=0,y=0) {
          await act({request_id:'input',action:{type,value,url:selected.url,viewport_width:f.width,
            viewport_height:f.height,x:Math.round(x*f.width/f.pageWidth),y:Math.round(y*f.height/f.pageHeight)}},active);
          return reply;
        }
        const denied=await input('pointer_click',null,220,20);
        await input('pointer_click',null,20,20);
        await input('insert_text','abc');
        await input('press_key','Backspace');
        const protectedShadow=await input('pointer_click',null,220,100);
        await input('pointer_click',null,20,100);
        await input('insert_text','xyz');
        const selector = async (type, selector, value) => {
          await act({request_id:'selector',action:{type,selector,value}},active);
          return reply;
        };
        const deniedCard=await selector('type','#card','refuse');
        const deniedLabel=await selector('click','#card-label');
        const selectorClick=await selector('click','#example-field');
        const selectorType=await selector('type','#example-field','overwrite');
        const deniedSecret=await selector('type','#api_key','refuse');
        const privateLabels=[];
        for (const id of ['a','b','c','d']) privateLabels.push((await selector('type','#field-'+id,'refuse')).reason);
        const richText=await selector('type','#editor','After');
        await handleCommand({type:'observation_start',request_id:'observation',modalities:['console','network']},active);
        await chrome.scripting.executeScript({target:{tabId:active.tabId},world:'MAIN',func:async()=>{
          console.log('observation-console-marker');
          try { await fetch('/observation-network-marker'); } catch {}
        }});
        const observationHit=modality=>observationEvents.some(event=>event.modality===modality && JSON.stringify(event).includes(modality==='console'?'observation-console-marker':'/observation-network-marker'));
        for (let i=0; i<60 && !(observationHit('console') && observationHit('network')); i++) {
          await new Promise(resolve=>setTimeout(resolve,50));
        }
        await handleCommand({type:'observation_stop',request_id:'observation'},active);
        const observation={started:observationStart,stopped:observationStopped,
          consoleHit:observationHit('console'),networkHit:observationHit('network'),
          events:observationEvents.slice(0,8)};
        const [pointer]=await chrome.scripting.executeScript({target:{tabId:active.tabId},func:()=> {
          const p=globalThis.__vrooliPointer;
          return !!p?.isConnected && getComputedStyle(p).pointerEvents==='none' && p.shadowRoot===null;
        }});
        await chrome.scripting.executeScript({target:{tabId:active.tabId},func:()=>{
          document.querySelector('#api_key').value='private-fixture';
        }});
        await preview('secret-preview', active);
        const secretFrame=reply;
        await chrome.scripting.executeScript({target:{tabId:active.tabId},func:()=>{
          document.querySelector('#api_key').value='';
          document.querySelector('#field-b').value='private-fixture';
        }});
        await preview('label-preview', active);
        const labelFrame=reply;
        await observe('label-observe',active);
        const labelText=reply;
        const [editor]=await chrome.scripting.executeScript({target:{tabId:active.tabId},func:()=>{
          document.querySelector('#field-b').value='';
          document.querySelector('input[type=password]').value='private-fixture';
          return document.querySelector('#editor').textContent;
        }});
        await preview('private-preview', active);
        const privateFrame=reply;
        await observe('private-observe',active);
        const privateText=reply;
        const [state]=await chrome.scripting.executeScript({target:{tabId:active.tabId},world:'MAIN',func:()=>window.events});
        result={contacts,events:state.result,deniedSecret,secretFrame,richText,editor:editor.result,denied,protectedShadow,deniedCard,deniedLabel,selectorClick,selectorType,pointer:pointer.result,privateFrame,privateText,foreground:(await chrome.tabs.get(before.id)).active,group:group.title,url:selected.url,frame,observation};
        result.labels={privateLabels,labelFrame,labelText};
        const tree = async () => {
          await handleCommand({type:'accessibility_tree',request_id:'controls'},active);
          return reply;
        };
        const byRef = async (type,ref,value) => {
          await handleCommand({type:'act',request_id:'semantic-input',present:true,action:{type,ref,value}},active);
          if(reply.activity) contacts.push(reply.activity);
          if(!active) throw Error('Lost control on '+type+' '+reply.type); return reply.type;
        };
        const inTab = async func => (await chrome.scripting.executeScript({target:{tabId:active.tabId},func}))[0].result;
        const protectedTree = await tree();
        await inTab(() => {
          document.querySelector('input[type=password]').value='';
          const form=document.createElement('section');
          form.style.cssText='position:fixed;top:275px;left:16px';
          form.innerHTML='<input aria-label="Project" id="project" value="must-stay-private"><button id="save">Save</button><a href="/read">Read</a><button>Duplicate</button><button>Duplicate</button>';
          form.insertAdjacentHTML('beforeend','<button disabled>Read-only profile verified</button><button aria-disabled="true">Connected</button><button disabled>Verification code</button><button disabled data-private>private-fixture</button>');
          document.body.append(form);
          const track = e => { if(e.isTrusted)e.target.setAttribute('data-'+e.type,'yes'); };
          for (const name of ['input','click','pointermove']) form.addEventListener(name,track);
        });
        if ((await tree()).reason !== 'private_content') throw Error('Private confirmation was visible');
        await inTab(()=>{document.querySelector('button[data-private]').hidden=true;});
        const first = await tree();
        const controls = first.controls?.nodes;
        if(!controls) throw Error('Controls unavailable: '+first.type+' '+first.reason);
        const reference = name => controls.find(x=>x.name===name)?.ref;
        const setPresentation = async enabled => {
          await chrome.storage.local.set({showPointer: enabled});
          for (let i=0; i<50 && active.showPointer!==enabled; i++) {
            await new Promise(resolve=>setTimeout(resolve,20));
          }
          if (active.showPointer!==enabled) throw Error('Sharing preference did not reach the current lease');
        };
        await setPresentation(false);
        result.optedOut = await byRef('focus',reference('Project'));
        await setPresentation(true);
        const actions = [
          await byRef('hover',reference('Read')),
          await byRef('focus',reference('Project')),
          await byRef('type',reference('Project'),'Typed in Chrome'),
          await byRef('click',reference('Save')),
        ];
        const trusted=await inTab(()=>[
          document.querySelector('#project').value,document.querySelector('#project').dataset.input,
          document.querySelector('#save').dataset.click,document.querySelector('a').dataset.pointermove,
          document.visibilityState,
        ]);
        await inTab(()=>{document.querySelector('#save').disabled=true;});
        const disabledAfterRead=await byRef('click',reference('Save'));
        await inTab(()=>{
          document.querySelector('#save').disabled=false;
          document.querySelector('input[type=password]').value='human-entry';
        });
        const privateAfterRead=await byRef('click',reference('Save'));
        await inTab(()=>{
          document.querySelector('input[type=password]').value='';
          document.querySelector('a').href='/changed';
        });
        const changedLink=await byRef('click',reference('Read'));
        await inTab(()=>document.querySelector('#save').replaceWith(document.querySelector('#save').cloneNode(true)));
        const replaced=await byRef('click',reference('Save'));
        await inTab(()=>{document.querySelector('#project').type='password';});
        const sensitive=await byRef('type',reference('Project'),'must not dispatch');
        await inTab(()=>{document.querySelector('#project').type='text';});
        const second=await tree();
        const expired=await byRef('hover',reference('Read'));
        const current=second.controls.nodes.find(x=>x.name==='Save').ref;
        await inTab(()=>document.body.append(document.querySelector('#save').cloneNode(true)));
        const ambiguous=await byRef('click',current);
        result.semantics={protectedTree,controls,actions,trusted,replaced,sensitive,expired,ambiguous,privateAfterRead,changedLink,disabledAfterRead};
        await revoke();

        // In this disposable profile only, drive a second loopback document
        // as a person would. The recorder has no browser lease or agent.
        const recordingTab={tabId: before.id};
        await chrome.debugger.attach(recordingTab,'1.3');
        if (!(await startDraft()).ok) throw Error('Recording did not start');
        const press = async x => {
          for(const type of ['mousePressed','mouseReleased']) {
            await chrome.debugger.sendCommand(recordingTab,'Input.dispatchMouseEvent',
              {x,y:20,type,button:'left',clickCount:1,buttons:type==='mousePressed'?1:0});
          }
        };
        await press(20);
        await chrome.debugger.sendCommand(recordingTab,'Input.insertText',{text:'value-must-never-leave-document'});
        await chrome.debugger.sendCommand(recordingTab,'Input.insertText',{text:'-continued'});
        await press(600);
        for(let i=0;i<50;i++){
          const draft=await currentDraft();
          if(draft?.recording.state==='stopped') break;
          await new Promise(resolve=>setTimeout(resolve,20));
        }
        const saved=await recordingMessage({type:'RECORDING_SAVE'},{id:chrome.runtime.id,url:chrome.runtime.getURL('popup.html')});
        result.recording=saved.recording;
        await forgetDraft();
        await chrome.scripting.executeScript({
          target: recordingTab, func: () => history.replaceState(null, '', '/callback?code=private-fixture'),
        });
        const deniedRecording = await startDraft();
        result.recordingCallback = [deniedRecording.ok, deniedRecording.privateAddress, Boolean(await currentDraft())];
        await chrome.debugger.detach(recordingTab);
      }catch(err){result={error:err.stack||String(err)};}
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
  assert.equal(outcome.denied.reason,'input_unavailable');
  assert.equal(outcome.protectedShadow.reason,'input_unavailable');
  assert.equal(outcome.deniedCard.reason,'input_unavailable');
  assert.equal(outcome.deniedLabel.reason,'input_unavailable');
  assert.equal(outcome.selectorClick.type,'action_complete');
  assert.equal(outcome.selectorType.type,'action_complete');
  assert.equal(outcome.pointer,false);
  assert.equal(outcome.selectorClick.activity,undefined,'there is no presentation without a watcher');
  assert.equal(outcome.optedOut,'action_complete','hiding cues does not affect admitted input');
  assert.deepEqual(outcome.contacts.map(c=>c?.kind),['navigate','move','focus','typing','click']);
  for (const event of outcome.contacts) {
    if (['navigate','typing'].includes(event.kind)) {
      assert.deepEqual(Object.keys(event),['kind']);
    } else {
      assert.deepEqual(Object.keys(event).sort(),['at','kind','size']);
      assert.ok(Number.isInteger(event.at.x) && event.at.x>=0 && event.at.x<event.size.width);
      assert.ok(Number.isInteger(event.at.y) && event.at.y>=0 && event.at.y<event.size.height);
    }
  }
  assert.doesNotMatch(JSON.stringify(outcome.contacts), /Typed|Chrome|127[.]0|secret|selector|url|count|length/i);
  assert.equal(outcome.deniedSecret.reason,'input_unavailable');
  assert.equal(outcome.secretFrame.reason,'private_content');
  assert.deepEqual(outcome.labels.privateLabels,Array(4).fill('input_unavailable'));
  assert.equal(outcome.labels.labelFrame.reason,'private_content');
  assert.equal(outcome.labels.labelText.reason,'private_content');
  assert.equal(outcome.richText.type,'action_complete');
  assert.equal(outcome.editor,'After');
  assert.equal(outcome.observation.started?.type,'observation_started');
  assert.equal(outcome.observation.started?.request_id,'observation');
  assert.equal(outcome.observation.stopped?.type,'observation_stopped');
  assert.equal(outcome.observation.consoleHit,true,'live extension observation missed the console event');
  assert.equal(outcome.observation.networkHit,true,'live extension observation missed the network event');
  assert.ok(outcome.observation.events.some(event=>event.modality==='console' && event.kind==='console'),'console event was not projected');
  assert.equal(outcome.privateFrame.reason,'private_content');
  assert.equal(outcome.privateText.reason,'private_content');
  const semantics=outcome.semantics;
  assert.equal(semantics.protectedTree.reason,'private_content');
  assert.doesNotMatch(JSON.stringify(semantics.controls),/must-stay-private|overwrite|Payment|password|api_key|private-fixture|127\.0\.0\.1|Verification code|API key|認証コード|كلمة المرور/);
  assert.equal(semantics.controls.filter(item=>item.name==='Duplicate' && !item.ref).length,2);
  for (const name of ['Connected','Read-only profile verified']) {
    assert.deepEqual(semantics.controls.find(item=>item.name===name),{role:'button',name,disabled:true});
  }
  for(const name of ['Save','Read','Project']) assert.match(semantics.controls.find(item=>item.name===name)?.ref,/^e[0-9]+$/);
  assert.deepEqual(semantics.actions,Array(4).fill('action_complete'));
  assert.deepEqual(semantics.trusted,['Typed in Chrome','yes','yes','yes','hidden']);
  for (const check of ['replaced','sensitive','expired','ambiguous','privateAfterRead','changedLink','disabledAfterRead']) assert.equal(semantics[check],'denied',check);
  assert.deepEqual(outcome.recordingCallback,[false,true,false]);
  assert.equal(outcome.recording?.state,'stopped');
  assert.deepEqual(outcome.recording.events.map(e=>e.action),['click','type']);
  assert.equal(outcome.recording.events[1].redacted,true);
  assert.doesNotMatch(JSON.stringify(outcome.recording),/value-must-never|continued|example-field|password|127\.0\.0\.1/);
  assert.deepEqual(outcome.events,[
    ['pointerdown',true,''],['click',true,''],['input',true,'abc'],['keydown',true,'abc'],['input',true,'ab'],
    ['pointerdown',true,''],['click',true,''],['input',true,'xyz'],
    ['pointerdown',true,'ab'],['click',true,'ab'],['input',true,'overwrite'],['input',true,null],
  ]);
  assert.ok(outcome.frame>0,'no preview returned');
});

test('Chromium resumes the same owner tab and document across a real MV3 reload', {
  skip: !process.env.CHROMIUM_BIN, timeout: 25000,
}, async t => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'studio-reload-'));
  const dir = path.join(root, 'bridge');
  fs.cpSync(path.resolve(__dirname, '../../extension'), dir, { recursive:true });
  const manifest = require(path.join(dir, 'manifest.json'));
  manifest.background.service_worker = 'fixture.js';
  fs.writeFileSync(path.join(dir, 'manifest.json'), JSON.stringify(manifest));
  const leases = [];
  let key, pairs = 0, resolve;
  const result = new Promise(done => { resolve = done; });
  const server = http.createServer(async (req,res) => {
    if (req.method === 'GET') {
      res.setHeader('Content-Type', 'text/html');
      return res.end('<title>Studio synthetic tab</title><p>Owner</p>');
    }
    let raw = '';
    for await (const chunk of req) raw += chunk;
    const body = JSON.parse(raw);
    if (req.url.endsWith('/pair')) {
      pairs++;
      return res.end(JSON.stringify({ session_id:'studio-fixture', lease_receipt:'test',
        websocket_url:origin.replace('http','ws')+'/api/v1/browser/bridge/socket?ticket=studio-fixture',
        expires_at:new Date(Date.now()+60000), permission_profile:{view:true,control:true,effect:'act',url_allow:[origin+'/*']} }));
    }
    if (req.url === '/lease') leases.push(body);
    if (req.url === '/error') resolve(body);
    if (req.url.endsWith('/ack')) {
      key = body.handoff_key;
      if (!key) resolve({error:'reload refused'});
    }
    if (req.url.endsWith('/poll')) {
      if (body.handoff_request_id === 'reload') {
        const handoff_key = key;
        key = undefined;
        return res.end(JSON.stringify({handoff_key}));
      }
      if (body.reload_request_id || !body.studio_id) resolve(body);
      else return res.end(JSON.stringify({ request_id:'reload', destination:'reload-extension', studio_id:'studio-fixture' }));
    }
    res.writeHead(204).end();
  });
  server.listen(0,'127.0.0.1');
  await once(server,'listening');
  const origin = 'http://127.0.0.1:'+server.address().port;
  fs.writeFileSync(path.join(dir,'fixture.js'), `
    const base = '${origin}';
    self.WebSocket = class extends EventTarget {
      static OPEN = 1;
      constructor(){ super(); this.readyState=1; setTimeout(()=>this.dispatchEvent(new Event('open')),1); }
      async send(raw) {
        if (JSON.parse(raw).type !== 'lease') return;
        await fetch(base+'/lease',{method:'POST',body:raw});
        this.dispatchEvent(new MessageEvent('message',{data:'{"type":"lease_accepted"}'}));
      }
      close(){}
    };
    importScripts('service-worker.js');
    chrome.runtime.onInstalled.addListener(async event => {
      if (event.reason !== 'install') return;
      try {
        const tab = await chrome.tabs.create({url:base+'/owner'});
        for (let i=0;i<100 && (await chrome.tabs.get(tab.id)).status !== 'complete';i++)
          await new Promise(resolve => setTimeout(resolve,20));
        const host = {api:base,source:base,token:'a'.repeat(64)};
        await deliverRequest({request_id:'select',destination:'share-tab',tab_id:tab.id,
          studio_origin:base,studio_id:'studio-fixture',studio_code:'studio-123'},host);
        if (!active?.studioID) throw Error('Missing Studio lease');
        await chrome.storage.local.set({host});
        await pollHost();
      } catch (e) { await fetch(base+'/error',{method:'POST',body:JSON.stringify({error:e.message})}); }
    });`);
  // A command-line unpacked extension becomes a regular unpacked
  // extension at reload. Enable developer mode in this disposable profile.
  fs.mkdirSync(path.join(root,'profile','Default'), { recursive:true });
  fs.writeFileSync(path.join(root,'profile','Default','Preferences'),JSON.stringify({
    extensions:{ui:{developer_mode:true}},
  }));
  const chrome = spawn(process.env.CHROMIUM_BIN, ['--headless=new','--no-first-run','--disable-background-networking',
    '--user-data-dir='+path.join(root,'profile'),'--disable-extensions-except='+dir,'--load-extension='+dir,'about:blank']);
  let stderr = '';
  chrome.stderr.on('data',chunk => { stderr = (stderr + chunk).slice(-1200); });
  t.after(async () => {
    if (chrome.exitCode === null && chrome.signalCode === null) { chrome.kill(); await once(chrome,'exit'); }
    server.close();
    fs.rmSync(root,{recursive:true,force:true,maxRetries:5});
  });
  const receipt = await Promise.race([result,once(chrome,'exit').then(()=>({error:stderr}))]);
  assert.equal(receipt.error,undefined,receipt.error);
  assert.equal(receipt.reload_request_id,'reload');
  assert.equal(receipt.studio_id,'studio-fixture');
  assert.equal(key,undefined);
  assert.equal(pairs,1);
  assert.equal(leases.length,2);
  assert.ok(leases[0].document_id);
  assert.deepEqual(leases[1],leases[0]);
});
