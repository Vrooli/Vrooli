import fs from 'node:fs/promises';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import { createHash } from 'node:crypto';
import { spawnSync } from 'node:child_process';
import { presentationFrame, responseFor } from './world.mjs';
import { countOneFrameSubstitutions, evaluateCaptureQuality, MAX_STABLE_FRAME_GAP_MS, requiredCheckpointsForMode } from './quality.mjs';
import { createRequestAudit } from './request-audit.mjs';
import { runUsefulStateAction } from './useful-state-trigger.mjs';
import { createPrivateEvidenceDirectory, restrictEvidenceFileMode, writePrivateEvidenceFile } from './private-output.mjs';
const [distArg,outArg,puppeteerArg,mode='preview']=process.argv.slice(2);
if(!distArg||!outArg||!puppeteerArg)throw Error('Expected dist, new output directory, Puppeteer module, optional record');
const requiredCheckpoints=requiredCheckpointsForMode(mode);
const dist=await fs.realpath(distArg), out=path.resolve(outArg);
const selectorManifestPath=path.resolve(path.dirname(dist),'src/consts/selectors.manifest.json');
const selectorManifest=JSON.parse(await fs.readFile(selectorManifestPath,'utf8'));
const selectorFor=key=>{
 const selector=selectorManifest.selectors?.[key]?.selector;
 if(typeof selector!=='string'||!selector)throw Error(`Missing generated UI selector: ${key}`);
 return selector;
};
const uiSelectors={
 dashboard:selectorFor('dashboard'),
 cpu:selectorFor('cpu'),
 cpuDetailAction:selectorFor('cpu-detail-action'),
 gpu:selectorFor('gpu'),
 gpuDetailAction:selectorFor('gpu-detail-action'),
};
restrictEvidenceFileMode();
await createPrivateEvidenceDirectory(out); // Refuse overwrite; owner-only evidence.
const {default:puppeteer}=await import(pathToFileURL(path.resolve(puppeteerArg)).href);
const audit=[],errors=[],responses=[],checkpoints=[],requestEvents=[];
const presentationOriginMs=Date.now();
const requestAudit=createRequestAudit(audit);
const fonts=JSON.parse(await fs.readFile(path.join(dist,'capture-font-map.json'),'utf8'));
const browser=await puppeteer.launch({executablePath:'/usr/bin/google-chrome',headless:true,args:['--no-sandbox','--window-size=3200,2087','--disable-gpu','--disable-background-networking','--disable-component-update','--disable-sync','--host-resolver-rules=MAP * ~NOTFOUND']});
const page=await browser.newPage();
await page.setViewport({width:3200,height:2000,deviceScaleFactor:1});
const metricsSession=await page.createCDPSession();
await metricsSession.send('Emulation.setDeviceMetricsOverride',{width:3200,height:2000,deviceScaleFactor:1,mobile:false,screenWidth:3200,screenHeight:2000});
await page.setBypassServiceWorker(true);
await page.evaluateOnNewDocument(()=>{
 document.addEventListener('DOMContentLoaded',()=>{document.documentElement.style.zoom='2';});
 if(navigator.serviceWorker)navigator.serviceWorker.register=async()=>({});
 window.WebSocket=class {constructor(){throw Error('Presentation harness denies WebSocket egress');}};
});
page.on('pageerror',e=>errors.push(String(e)));
page.on('console',m=>{if(m.type()==='error')errors.push(m.text());});
page.on('response',async response=>{
 const request=response.request(), status=response.status();
 const pathname=new URL(request.url()).pathname;
 if(!pathname.startsWith('/vrooli.system_monitor.')&&!pathname.startsWith('/api/')){
  requestAudit.response(request,status);
  return;
 }
 try{requestAudit.response(request,status,await response.text());}
 catch{requestAudit.response(request,status);}
});
page.on('requestfailed',request=>requestAudit.failure(request,request.failure()?.errorText||'request failed'));
await page.setRequestInterception(true);
const mime={'.html':'text/html','.js':'text/javascript','.css':'text/css','.png':'image/png','.svg':'image/svg+xml','.woff2':'font/woff2','.json':'application/json','.ico':'image/x-icon'};
page.on('request',async req=>{
 const u=new URL(req.url());
 requestEvents.push({timeMs:performance.now(),method:req.method(),url:req.url()});
 const entry=requestAudit.begin(req,{url:req.url(),path:u.pathname,method:req.method(),type:req.resourceType()});
 try{
  if(fonts[req.url()]){const f=fonts[req.url()];Object.assign(entry,{result:'bundled-font'});await req.respond({status:200,contentType:f.contentType,headers:{'Access-Control-Allow-Origin':'*'},body:await fs.readFile(path.join(dist,f.file))});return;}
  if(u.origin!=='https://vega.presentation.invalid'){Object.assign(entry,{result:'denied-origin'});await req.abort();return;}
  let body={};try{body=JSON.parse(req.postData()||'{}');}catch{}
  const isRPC=u.pathname.startsWith('/vrooli.system_monitor.');
  const frame=presentationFrame(presentationOriginMs,Date.now());
  const data=(isRPC?req.method()==='POST':['GET','HEAD'].includes(req.method()))?responseFor(u.pathname,body,frame.now,frame.step):undefined;
  if(data!==undefined){Object.assign(entry,{result:'fixture'});responses.push({path:u.pathname,body,response:data});await req.respond({status:200,contentType:'application/json',body:JSON.stringify(data)});return;}
  const rel=decodeURIComponent(u.pathname).replace(/^\/+/,''), p=path.resolve(dist,rel.replace(/^metrics\/(public|assets)\//,'$1/')||'index.html');
  if(!p.startsWith(dist+path.sep)){Object.assign(entry,{result:'denied-path',error:'request escaped the captured bundle'});await req.abort();return;}
  let dataFile;
  if(['GET','HEAD'].includes(req.method()) && ['/', '/metrics/cpu', '/metrics/gpu'].includes(u.pathname)){const html=(await fs.readFile(path.join(dist,'index.html'),'utf8')).replace('<head>','<head><base href="/">');Object.assign(entry,{result:'bundle-route'});await req.respond({status:200,contentType:'text/html',body:html});return;}
  if(['GET','HEAD'].includes(req.method()))try{dataFile=await fs.readFile(p);}catch{}
  if(dataFile){Object.assign(entry,{result:'bundle'});await req.respond({status:200,contentType:req.isNavigationRequest()?'text/html':mime[path.extname(p)]||'application/octet-stream',body:dataFile});return;}
  Object.assign(entry,{result:'denied-unfixture'});await req.respond({status:501,contentType:'application/json',body:JSON.stringify({error:'Presentation procedure not authored'})});
 }catch(e){Object.assign(entry,{result:'intercept-error',error:String(e)});errors.push(String(e));if(!req.isInterceptResolutionHandled())await req.abort();}
});
const wait=ms=>new Promise(r=>setTimeout(r,ms));
const startLandmarkSampling=dashboardSelector=>page.evaluate(dashboardSelector=>{
 const state={active:true,transitions:[],layoutShifts:[],layoutShiftScore:0,layoutShiftObserverAvailable:false,previous:'',lastChangeAt:null,networkIdleAt:null,stableSince:null,stableMs:0,stableFrameCount:0,maxStableFrameGapMs:0,lastStableFrameAt:null};
 try{
  const recordShifts=list=>{
   for(const entry of list.getEntries())if(!entry.hadRecentInput&&Number.isFinite(entry.value)&&entry.value>=0){
    state.layoutShiftScore+=entry.value;
    state.layoutShifts.push({timeMs:entry.startTime,value:entry.value});
   }
  };
  const observer=new PerformanceObserver(recordShifts);
  observer.observe({type:'layout-shift'});
  state.layoutShiftObserverAvailable=true;
  state.layoutShiftObserver=observer;
  state.flushLayoutShifts=()=>recordShifts({getEntries:()=>observer.takeRecords()});
 }catch{}
 const selector=[dashboardSelector,'h1','h2','[role="alert"]','[role="status"]','[class*="status"]','[data-testid]','.recharts-line-curve','.recharts-area-curve','.recharts-area-area'].join(',');
 const signature=()=>JSON.stringify([...document.querySelectorAll(selector)].filter(el=>{
  const rect=el.getBoundingClientRect(),style=getComputedStyle(el);
  return rect.width>0&&rect.height>0&&rect.bottom>0&&rect.right>0&&rect.top<innerHeight&&rect.left<innerWidth&&style.visibility!=='hidden'&&style.display!=='none'&&Number(style.opacity)>0;
 }).slice(0,160).map(el=>{
  const rect=el.getBoundingClientRect(),style=getComputedStyle(el);
  return [el.tagName,el.getAttribute('aria-label'),el.textContent?.trim().slice(0,140),Math.round(rect.x),Math.round(rect.y),Math.round(rect.width),Math.round(rect.height),style.opacity,style.color,style.backgroundColor,style.transform,el.getAttribute('d'),el.getAttribute('points')];
 }));
 const fingerprint=value=>{let hash=2166136261;for(let i=0;i<value.length;i+=1){hash^=value.charCodeAt(i);hash=Math.imul(hash,16777619);}return (hash>>>0).toString(16);};
 window.__basPresentationSampler=state;
 const sample=()=>{
  if(!state.active)return;
  const current=signature(),now=performance.now();
  if(current!==state.previous){
   state.transitions.push({signature:fingerprint(current),timeMs:now});
   state.previous=current;state.lastChangeAt=now;
  }
  if(Number.isFinite(state.networkIdleAt)&&now>=state.networkIdleAt){
   const stableSince=Math.max(state.networkIdleAt,state.lastChangeAt??state.networkIdleAt);
   if(state.stableSince!==stableSince){
    state.stableSince=stableSince;state.stableFrameCount=1;state.maxStableFrameGapMs=0;state.lastStableFrameAt=now;
   }else{
    state.stableFrameCount+=1;
    state.maxStableFrameGapMs=Math.max(state.maxStableFrameGapMs,now-state.lastStableFrameAt);
    state.lastStableFrameAt=now;
   }
   state.stableMs=now-state.stableSince;
  }
  requestAnimationFrame(sample);
 };
 requestAnimationFrame(sample);
},dashboardSelector);
const checkpoint=async(name,requestAuditStartIndex=0,usefulStateTriggerAtMs)=>{
	const waitTriggerObserved=Number.isFinite(usefulStateTriggerAtMs)&&usefulStateTriggerAtMs>=0;
	const waitStartedAt=waitTriggerObserved?usefulStateTriggerAtMs:performance.now();
 let timedOut=false;
 let ready=false;
 let usefulStateReadyAt;
 try{await page.waitForFunction(({checkpointName,selectors})=>{
  const cpuTitle=document.querySelector(selectors.cpu)?.textContent?.trim();
  const gpuTitle=document.querySelector(selectors.gpu)?.textContent?.trim();
	  const cpuHistory=document.querySelector('[data-detail-section="usage-history"]');
	  const cpuPlot=cpuHistory?.querySelector('.metric-chart-plot');
	  const cpuSlider=cpuHistory?.querySelector('[data-testid="metric-chart-sample-slider"] input[type="range"]');
	  const gpuHistory=document.querySelector('[data-detail-section="gpu-overview"]');
	  const gpuPlot=gpuHistory?.querySelector('[role="img"][aria-label="GPU history chart"]');
	  const visible=element=>{
	   const rect=element?.getBoundingClientRect(),style=element?getComputedStyle(element):null;
	   return Boolean(rect&&style&&rect.width>0&&rect.height>0&&rect.bottom>0&&rect.right>0&&rect.top<innerHeight&&rect.left<innerWidth&&style.visibility!=='hidden'&&style.display!=='none'&&Number(style.opacity)>0);
	  };
	  const expected={
   overview:document.querySelector(selectors.dashboard),
	   '01-dashboard-to-cpu':cpuTitle==='CPU'?cpuPlot:null,
	   '02-cpu-chart':cpuTitle==='CPU'&&visible(cpuPlot)&&cpuSlider&&Number(cpuSlider.value)<Number(cpuSlider.max)?cpuSlider:null,
	   '03-attribution':cpuTitle==='CPU'?document.querySelector('[data-testid="cpu-attribution-panel"]'):null,
	   '04-gpu':gpuTitle==='GPU'&&document.querySelector('[data-testid="metric-chart-window-controls"]')?gpuPlot:null,
	  }[checkpointName];
	  return document.readyState==='complete'&&visible(expected)&&!!document.body?.innerText.trim();
 },{timeout:5000},{checkpointName:name,selectors:uiSelectors});ready=true;usefulStateReadyAt=performance.now();}catch{timedOut=true;}
 // Measure action-to-usable UI before waiting for network quiet or visual
 // stability; those are separate quality checks and must not inflate latency.
 try{await page.waitForNetworkIdle({idleTime:600,timeout:10000});}catch{timedOut=true;}
 await page.evaluate(()=>{if(window.__basPresentationSampler)window.__basPresentationSampler.networkIdleAt=performance.now();});
 try{await page.waitForFunction(()=>window.__basPresentationSampler?.stableMs>=800,{timeout:10000});}catch{timedOut=true;}
 const stability=await page.evaluate(()=>{
  const state=window.__basPresentationSampler;
  if(!state)return {stableMs:0,stableFrameCount:0,maxStableFrameGapMs:0,nonempty:false,transitions:[],layoutShiftScore:null,layoutShifts:[],layoutShiftObserverAvailable:false};
  state.active=false;
  state.flushLayoutShifts?.();
  state.layoutShiftObserver?.disconnect();
  return {stableMs:state.stableMs,stableFrameCount:state.stableFrameCount,maxStableFrameGapMs:state.maxStableFrameGapMs,nonempty:state.previous!=='[]',transitions:state.transitions,layoutShiftScore:state.layoutShiftScore,layoutShifts:state.layoutShifts,layoutShiftObserverAvailable:state.layoutShiftObserverAvailable};
 });
 const stable=stability.stableMs>=800&&stability.nonempty;
 const flickerCount=countOneFrameSubstitutions(stability.transitions,100);
 if(!stable)timedOut=true;
	const result={name,ready,timedOut,stable,stableMs:stability.stableMs,requiredStableMs:800,stableFrameCount:stability.stableFrameCount,maxStableFrameGapMs:stability.maxStableFrameGapMs,maximumStableFrameGapMs:MAX_STABLE_FRAME_GAP_MS,waitTriggerObserved,waitMs:Number.isFinite(usefulStateReadyAt)?Math.round(usefulStateReadyAt-waitStartedAt):undefined,waitBudgetMs:5000,requireWaitTiming:true,sampledEveryRenderedFrame:true,landmarkTransitions:stability.transitions,layoutShiftObserverAvailable:stability.layoutShiftObserverAvailable,layoutShiftScore:stability.layoutShiftScore,layoutShifts:stability.layoutShifts,maximumLayoutShiftScore:0.1,flickerDetected:flickerCount>0,flickerCount,flickerWindowMs:100,requestAuditStartIndex,requestAuditEndIndex:audit.length};
 checkpoints.push(result);
 return result;
};
const save=async name=>{await writePrivateEvidenceFile(path.join(out,name+'.png'),await page.screenshot());await writePrivateEvidenceFile(path.join(out,name+'.txt'),await page.evaluate(()=>document.body.innerText));};
try{
		const overviewWaitStartedAt=performance.now();await page.goto('https://vega.presentation.invalid/?theme=dark',{waitUntil:'domcontentloaded'});await startLandmarkSampling(uiSelectors.dashboard);await checkpoint('overview',0,overviewWaitStartedAt);
 await save('dashboard');
 if(mode==='record'){
  // Visible pointer is capture chrome only; product DOM and styles remain intact.
  await page.evaluate(()=>{const c=document.createElement('div');c.id='capture-pointer';c.style.cssText='position:fixed;left:0;top:0;width:18px;height:18px;border:2px solid white;background:#9ec5ff55;border-radius:50%;pointer-events:none;z-index:2147483647;zoom:0.5;transform:translate(-50%,-50%);box-shadow:0 0 0 1px #0008';document.body.append(c);window.addEventListener('mousemove',e=>{c.style.left=e.clientX+'px';c.style.top=e.clientY+'px';});});
  const cdp=await page.createCDPSession();
  const record=async(name,action,requestAuditStartIndex=audit.length)=>{
   const dir=path.join(out,name);await createPrivateEvidenceDirectory(dir);const frames=[];let pending=Promise.resolve();
   const onFrame=e=>{const n=frames.length;frames.push({name:`${String(n).padStart(6,'0')}.jpg`,time:e.metadata.timestamp});pending=pending.then(()=>writePrivateEvidenceFile(path.join(dir,frames[n].name),Buffer.from(e.data,'base64')));void cdp.send('Page.screencastFrameAck',{sessionId:e.sessionId});};
   cdp.on('Page.screencastFrame',onFrame);await cdp.send('Page.startScreencast',{format:'jpeg',quality:95,maxWidth:3200,maxHeight:2000,everyNthFrame:1});
	   let usefulStateTriggerAtMs;
	   const markUsefulStateTrigger=()=>{usefulStateTriggerAtMs??=performance.now();};
		   const restartSampling=()=>startLandmarkSampling(uiSelectors.dashboard);
		   await wait(400);await restartSampling();await action(markUsefulStateTrigger,restartSampling);await checkpoint(name,requestAuditStartIndex,usefulStateTriggerAtMs);await cdp.send('Page.stopScreencast');cdp.off('Page.screencastFrame',onFrame);await pending;
   const concat=frames.map((f,i)=>`file '${f.name}'\nduration ${i+1<frames.length?Math.max(.01,frames[i+1].time-f.time):.1}`).join('\n')+`\nfile '${frames.at(-1).name}'\n`;
   await writePrivateEvidenceFile(path.join(dir,'frames.txt'),concat);await writePrivateEvidenceFile(path.join(dir,'timestamps.json'),JSON.stringify(frames));
   const video=path.join(out,name+'.mp4');const r=spawnSync('ffmpeg',['-v','error','-threads','2','-f','concat','-safe','0','-i',path.join(dir,'frames.txt'),'-an','-r','30','-c:v','libx264','-threads','2','-crf','16','-pix_fmt','yuv420p',video],{encoding:'utf8'});if(r.status!==0)throw Error(r.stderr);
   await save(name+'-end');console.log(name,frames.length,frames.at(-1).time-frames[0].time);
  };
  const move=async(x,y,scale=2)=>{await page.mouse.move(x*scale,y*scale,{steps:20});await wait(350);};
  // Warm lazy detail chunk, then reset via the application's own route.
  await page.click(uiSelectors.cpuDetailAction);await wait(1600);
  await page.goBack({waitUntil:'networkidle0'});await wait(500);
  // Drop the warmed route's in-memory query cache while retaining the browser
  // cache for its lazy chunk. The recorded navigation must fetch live fixture
  // evidence inside its own request-audit range.
  await page.goto('https://vega.presentation.invalid/?theme=dark',{waitUntil:'networkidle0'});await wait(500);
	  await record('01-dashboard-to-cpu',async markUsefulStateTrigger=>{
	  const box=await page.evaluate(selector=>{const e=document.querySelector(selector),b=e.getBoundingClientRect();return{x:b.x+b.width/2,y:b.y+b.height/2};},uiSelectors.cpuDetailAction);
	   await move(1100,360);await wait(1000);await move(box.x,box.y,1);await runUsefulStateAction(markUsefulStateTrigger,()=>page.mouse.click(box.x,box.y));
  });
	  await record('02-cpu-chart',async markUsefulStateTrigger=>{await move(400,480);await wait(700);await move(800,480);await wait(1200);await runUsefulStateAction(markUsefulStateTrigger,()=>move(1180,480));});
	  await record('03-attribution',async markUsefulStateTrigger=>{
	   await runUsefulStateAction(markUsefulStateTrigger,async()=>{
	    await page.evaluate(()=>{const section=document.querySelector('[data-detail-section="cpu-attribution"]');const details=section?.querySelector(':scope > details');if(details&&!details.open)section.querySelector('summary')?.click();});
	    await page.waitForSelector('[data-testid="cpu-attribution-panel"]',{timeout:5000});
	    await page.evaluate(async()=>{const el=document.querySelector('[data-detail-section="cpu-attribution"]');const target=el.getBoundingClientRect().top+window.scrollY-280;const start=window.scrollY,t0=performance.now();await new Promise(resolve=>{const frame=t=>{const p=Math.min(1,(t-t0)/1700),e=p<.5?2*p*p:1-(-2*p+2)**2/2;window.scrollTo(0,start+(target-start)*e);p<1?requestAnimationFrame(frame):resolve();};requestAnimationFrame(frame);});});await move(950,420);
	   });
  });
	  const gpuRequestAuditStartIndex=audit.length;
		  await record('04-gpu',async(markUsefulStateTrigger,restartSampling)=>{
		   await page.goto('https://vega.presentation.invalid/?theme=dark',{waitUntil:'domcontentloaded'});
		   await page.waitForSelector(uiSelectors.dashboard,{timeout:5000});
		   await restartSampling();
	   await page.evaluate(()=>{const c=document.createElement('div');c.style.cssText='position:fixed;width:18px;height:18px;border:2px solid white;background:#9ec5ff55;border-radius:50%;pointer-events:none;z-index:2147483647;zoom:0.5;transform:translate(-50%,-50%)';document.body.append(c);window.addEventListener('mousemove',e=>{c.style.left=e.clientX+'px';c.style.top=e.clientY+'px';});});
	   const box=await page.evaluate(selector=>{const e=document.querySelector(selector),b=e.getBoundingClientRect();return{x:b.x+b.width/2,y:b.y+b.height/2};},uiSelectors.gpuDetailAction);
	   await move(1100,360);await move(box.x,box.y,1);await runUsefulStateAction(markUsefulStateTrigger,()=>page.mouse.click(box.x,box.y));
	  },gpuRequestAuditStartIndex);
 }
}finally{
 await writePrivateEvidenceFile(path.join(out,'network-audit.json'),JSON.stringify(audit,null,2));await writePrivateEvidenceFile(path.join(out,'responses.json'),JSON.stringify(responses,null,2));await writePrivateEvidenceFile(path.join(out,'errors.json'),JSON.stringify(errors,null,2));
 await writePrivateEvidenceFile(path.join(out,'request-events.json'),JSON.stringify(requestEvents,null,2));
 const quality=evaluateCaptureQuality({audit,errors,checkpoints,requestEvents,requiredCheckpoints});
 await writePrivateEvidenceFile(path.join(out,'quality.json'),JSON.stringify(quality,null,2));
 const files=await fs.readdir(dist,{recursive:true}),hashes={};for(const f of files){const p=path.join(dist,f);if((await fs.stat(p)).isFile())hashes[f]=createHash('sha256').update(await fs.readFile(p)).digest('hex');}
 await writePrivateEvidenceFile(path.join(out,'bundle-hashes.json'),JSON.stringify(hashes,null,2));await browser.close();
}
const quality=JSON.parse(await fs.readFile(path.join(out,'quality.json'),'utf8'));
console.log(JSON.stringify({status:quality.status,failure_kinds:[...new Set(quality.failures.map(failure=>failure.kind))],error_count:errors.length,denied_count:audit.filter(x=>x.result.startsWith('denied')).length},null,2));
if(quality.status!=='pass')process.exitCode=1;
