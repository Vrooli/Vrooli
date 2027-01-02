import {test} from 'node:test';
import assert from 'node:assert/strict';
import {presentationFrame,world,responseFor} from './world.mjs';
test('authored world reproduces one coherent workstation at a supplied time',()=>{
 const a=world(1800000000000,0);assert.deepEqual(a,world(1800000000000,0));
 assert.equal(a.timeline.samples.at(-1).cpu.measured,a.current.cpu.measured);
 assert.equal(a.detailed.cpuDetails.usage,a.current.cpu.measured);
 assert.equal(a.detailed.gpuDetails.summary.usedMemoryMb,a.detailed.gpuDetails.devices[0].processes.reduce((n,p)=>n+p.memoryUsedMb,0));
 assert.equal(a.detailed.networkDetails.tcpStates.total,a.current.connections.measured);
 assert.ok(a.timeline.samples.every(s=>s.cpu.measured>=0&&s.cpu.measured<=100));
});
test('presentation endpoints share one coherent sample until the next poll cycle',()=>{
 const origin=1800000000000;
 const first=presentationFrame(origin,origin+4999);
 const next=presentationFrame(origin,origin+5000);
 assert.deepEqual(first,{now:origin,step:0});
 assert.deepEqual(presentationFrame(origin,origin+1),first);
 assert.deepEqual(next,{now:origin+5000,step:1});
 const current=responseFor('/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics',{},first.now,first.step).metrics;
 const detail=responseFor('/vrooli.system_monitor.v1.metrics.MetricsService/GetDetailedMetrics',{},first.now,first.step).metrics;
 const timeline=responseFor('/vrooli.system_monitor.v1.metrics.MetricsService/GetMetricsTimeline',{},first.now,first.step).timeline;
 assert.equal(current.timestamp,detail.timestamp);
 assert.equal(current.cpu.measured,detail.cpuDetails.usage);
 assert.equal(current.cpu.measured,timeline.samples.at(-1).cpu.measured);
});
test('presentation clock rejects invalid time contracts',()=>{
 assert.throws(()=>presentationFrame(1000,2000,0),/positive cadence/);
 assert.throws(()=>presentationFrame(NaN,2000),/finite times/);
});
test('unwritten execution and remote-control procedures fail closed',()=>{
 for(const name of ['TriggerInvestigation','ExecuteScript','ReconcileCapacity','DeleteReport','StopAgent'])assert.equal(responseFor('/vrooli.system_monitor.v1.scripts.ScriptsService/'+name),undefined);
});
test('only exact read procedure paths receive authored responses',()=>{
 assert.ok(responseFor('/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics'));
 for(const path of ['/GetCurrentMetrics','/wrong.Service/GetCurrentMetrics','/vrooli.system_monitor.v1.settings.SettingsService/SetMaintenanceState'])assert.equal(responseFor(path),undefined);
});
