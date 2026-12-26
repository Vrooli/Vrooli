import { describe, it, expect, vi } from "vitest";
import * as api from "./api";
import { collectPages } from "./api";
import { appendInput, browserNode, browserProgram, deviceProgram, deviceStep, deviceTarget, duplicate, edge, incomplete, isSequence, parameters, reorder, sourceText } from "./model";
import { cronFor, initialTiming, preview } from "./calendar";
import { createRecordingProgram, fromDeviceRecording, importRecording } from "./recording";
import type { Recording } from "@/api/surfaces";
import { matchingChecks, type Report } from "./checks";
import en from "./i18n/en.json";
import ja from "./i18n/ja.json";
import ar from "./i18n/ar.json";

const stamp = "2026-01-01T00:00:00Z";
function recording(events: Recording["events"], kind = "browser"): Recording {
  return { id:"record", surface_id:"local", kind, state:"stopped", started_at:stamp, events };
}

describe("recording review", () => {
  it("retains a public iOS Simulator destination and makes redaction an editable stop",()=>{
    const event={action:"navigate",at:stamp,seq:1,url:"https://fixture.test/home"};
    const program=fromDeviceRecording(recording([event],"ios-simulator"));
    expect(program.definition.steps[0]).toMatchObject({kind:"navigate",target:event.url,arguments:{}});
    expect(incomplete(program)).toEqual([]);
    for(const change of [{redacted:true},{url:"https://fixture.test/?token=private"},{url:"file:///private"},{url:"https://private@fixture.test/"}]){
      const stopped=fromDeviceRecording(recording([{...event,...change}],"ios-simulator"));
      expect(stopped.definition.steps[0]).toMatchObject({kind:"navigate",target:""});
      expect(incomplete(stopped)).toEqual([0]);
      expect(JSON.stringify(stopped)).not.toContain("private");
    }
  });
  it("preserves bounded controller chords and axes, but never invents a blank hold", () => {
    const input = {action:"controller",at:stamp,seq:1,buttons:["DPAD_UP","DPAD_CENTER"],axes:[{name:"x",value:-0.3}],duration_ms:400};
    const draft = fromDeviceRecording(recording([input],"tv"));
    expect(draft.definition.steps[0]).toMatchObject({kind:"controller",target:"",timeout_ms:12000,
      arguments:{buttons:input.buttons,axes:input.axes,duration_ms:400}});
    expect(incomplete(draft)).toEqual([]);
    for (const invalid of [{duration_ms:0},{duration_ms:10001},{buttons:[],axes:[]},
      {buttons:["A","A"]},{axes:[{name:"x",value:1.1}]},{redacted:true}]) {
      expect(incomplete(fromDeviceRecording(recording([{...input,...invalid}],"tv")))).toEqual([0]);
    }
  });
  it("uses the recording ID for Studio and never sends a second copy of its event stream",async()=>{
    const send = vi.spyOn(api,"send").mockResolvedValue({id:"program"});
    try {
      const capture=recording([{at:stamp,seq:1,action:"type",key:"private"}]);
      expect(await createRecordingProgram(capture)).toBe("/library?program=program");
      expect(send).toHaveBeenCalledWith("recordings/program",{recording_id:"record",name:expect.any(String)});
    } finally {send.mockRestore();}
  });

  it("keeps exact zero coordinates, and refuses to substitute a missing position", () => {
    const draft = fromDeviceRecording(recording([
      {at:stamp,seq:1,action:"tap",x:0,y:100,width:300,height:400},
      {at:stamp,seq:2,action:"swipe",x:11,y:12,x2:13,width:300,height:400},
      {at:stamp,seq:3,action:"type",redacted:true},
    ],"device"));
    expect(draft.kind).toBe("device");
    expect(draft.definition.steps[0]?.arguments).toEqual({width:300,height:400,x:0,y:0.25});
    expect(incomplete(draft)).toEqual([1]);
    expect(parameters(draft)).toEqual(["value_3"]);
    expect(() => fromDeviceRecording({...recording([]),state:"recording"})).toThrow();
  });

  it("binds an emulator swipe to the recorded viewport and preserves exact native pixels", () => {
    const source = recording(Array.from({length:640},(_,y) => ({
      action:"swipe",seq:y+1,at:stamp,width:320,height:640,x:y%320,y,x2:319-y%320,y2:639-y,duration_ms:720,
    })), "emulator");
    source.device_id = "guest-one";
    const draft = fromDeviceRecording(source);
    expect(draft.device_id).toBe("guest-one");
    expect(incomplete(draft)).toEqual([]);
    for (const [i,step] of draft.definition.steps.entries()) {
      const a=step.arguments;
      expect(a).toMatchObject({width:320,height:640,duration_ms:720});
      expect([a.start_x,a.start_y,a.end_x,a.end_y].map((n,k)=>Math.floor(Number(n)*(k%2?640:320))))
        .toEqual([i%320,i,319-i%320,639-i]);
    }
  });

  it("requires unique increasing masked-field positions and ignores clock skew",()=>{
    const type = (seq: number, at = stamp) => ({seq,action:"type",at});
    for (const steps of [[type(1),type(1)], [type(3),type(2)], [type(-1)], [type(1,"unknown")]]) {
      expect(()=>fromDeviceRecording(recording(steps,"device"))).toThrow();
    }
    const valid=fromDeviceRecording(recording([type(1), type(3,"2025-12-31T23:59:59Z")],"device"));
    expect(parameters(valid)).toEqual(["value_1","value_3"]);
  });

  it("accepts native surface exports as drafts and drops private browser values before saving", async () => {
    const send = vi.spyOn(api,"send").mockResolvedValue({id:"draft"});
    const save = vi.spyOn(api, "saveProgram").mockImplementation(p => Promise.resolve({...p,id:"draft"}));
    try {
      for (const kind of ["device", "emulator", "desktop", "tv", "browser"]) {
        const events = kind === "browser"
          ? [{at:stamp,seq:1,action:"navigate",url:"https://example.test/?private=1"},
            {at:stamp,seq:2,action:"type",selector:"#test",key:"private"},
            {at:stamp,seq:3,action:"key",key:"X"}]
          : [{at:stamp,seq:1,action:"type",key:"private"}];
        const encoded = JSON.stringify(recording(events,kind));
        const file = new File([encoded], "capture.json");
        Object.defineProperty(file,"text",{value:() => Promise.resolve(encoded)});
        expect(await importRecording(file)).toBe("/library?program=draft");
        if (kind === "browser") {
          const body=send.mock.lastCall?.[1];
          expect(JSON.stringify(body)).not.toContain("private");
          expect(body).not.toHaveProperty("recording_id");
          expect(body).toMatchObject({events:[{redacted:true},{selector:"#test",redacted:true},{redacted:true}]});
          continue;
        }
        const draft = save.mock.lastCall?.[0];
        if (!draft) throw new Error("missing draft");
        expect(draft.kind).toBe("device");
        expect(sourceText(draft)).not.toContain("private");
      }
    } finally { save.mockRestore(); send.mockRestore(); }
  });

  it("rejects oversized, invalid or unfinished exports before saving", async () => {
    const fetch = vi.fn();
    vi.stubGlobal("fetch",fetch);
    try {
      for (const value of ["broken",JSON.stringify({...recording([]),state:"recording"}),JSON.stringify(recording([{at:stamp,seq:1,action:"unknown"}])),
        JSON.stringify(recording([{at:stamp,seq:1,action:"type"},{at:stamp,seq:1,action:"type"}])),
        JSON.stringify(recording([{at:stamp,seq:1,action:"tap",width:-1}])), "a".repeat(2_097_153)]) {
        const file = new File([value],"capture.json");
        Object.defineProperty(file,"text",{value:() => Promise.resolve(value)});
        await expect(importRecording(file)).rejects.toThrow();
      }
      expect(fetch).not.toHaveBeenCalled();
    } finally {vi.unstubAllGlobals();}
  });
});

describe("program graph", () => {
  it("preserves branch handles and refuses a reorder that would create a backward edge", () => {
    const program = browserProgram("Branch",[
      browserNode("conditional","choice"),browserNode("wait","delay"),browserNode("click","done"),
    ]);
    program.definition.edges.push(edge("choice","done","false"));
    expect(isSequence(program.definition)).toBe(true);
    expect(reorder(program,0,2)).toBe(program);
    const custom = browserProgram("Graph",[browserNode("wait"),browserNode("click")]);
    custom.definition.edges[0]!.sourceHandle = "on-error";
    expect(isSequence(custom.definition)).toBe(false);
    expect(reorder(custom,0,1)).toBe(custom);
    expect(appendInput(custom,"customer")).toBe(custom);
  });

  it("keeps an inverted branch on reorder and when inserting a duplicate", () => {
    const program = browserProgram("Invert",[browserNode("conditional","choice"),browserNode("wait","delay"),browserNode("screenshot","done")]);
    const route = program.definition.edges[0];
    if (!route) throw new Error("missing branch");
    route.label = "false";
    program.definition.edges.push(edge("choice","done","true"));
    expect(isSequence(program.definition)).toBe(true);
    const updated = duplicate(program,0);
    if (updated.kind !== "browser") throw new Error("unexpected program");
    expect(updated.definition.nodes).toHaveLength(4);
    const id = updated.definition.nodes[1]?.id;
    expect(id).not.toBe("choice");
    expect(updated.definition.edges).toEqual(expect.arrayContaining([
      expect.objectContaining({source:"choice",target:id,label:"false"}),
      expect.objectContaining({source:"choice",target:"done",label:"true"}),
      expect.objectContaining({source:id,target:"delay",label:"false"}),
      expect.objectContaining({source:id,target:"done",label:"true"}),
    ]));
    expect(isSequence(updated.definition)).toBe(true);
    expect(reorder(updated,0,3)).toBe(updated);
    expect(program.definition.nodes).toHaveLength(3);
  });

  it("keeps a single reviewed WebView visit with explicit app, origin and selector", () => {
    const visible = deviceStep("webview-visible");
    visible.target = "org.vrooli.station";
    visible.arguments = {origin:"https://station.test", selector:"#book"};
    const click = deviceStep("webview-click", undefined, visible);
    const program = deviceProgram("Station", [visible, click]);
    expect(incomplete(program)).toEqual([1]);
    click.arguments.selector = '[data-testid="reserve"]';
    expect(incomplete(program)).toEqual([]);
    expect(deviceTarget(click)).toBe('org.vrooli.station · https://station.test · [data-testid="reserve"]');
    click.arguments.origin = "https://other.test";
    expect(incomplete(program)).toEqual([1]);
    click.arguments.origin = "https://station.test";
    program.definition.steps.splice(1,0,deviceStep("observe"));
    expect(incomplete(program)).toEqual([2]);
    visible.arguments.origin = "https://station.test?token=private";
    expect(incomplete(program)).toContain(0);
  });

  it("never shares device arguments or reuses an idempotency key on duplicate", () => {
    const original = deviceProgram("Device");
    const first = original.definition.steps[0];
    if (!first) throw new Error("missing step");
    first.idempotency_key = "key";
    const updated = duplicate(original,0);
    if (updated.kind !== "device") throw new Error("unexpected program");
    const copied = updated.definition.steps[1];
    expect(copied?.arguments).not.toBe(first.arguments);
    expect(copied?.id).not.toEqual(first.id);
    expect(copied?.idempotency_key).toBeUndefined();
  });

  it("creates editable named inputs without mutating saved versions", () => {
    for (const draft of [deviceProgram("Tablet"),browserProgram("Browser")]) {
      const updated = appendInput(draft,"customer_1");
      expect(parameters(updated)).toEqual(["customer_1"]);
      expect(parameters(draft)).toEqual([]);
      expect(appendInput(draft,"not valid")).toBe(draft);
    }
  });
});

describe("schedule preview", () => {
  it("preserves unsupported cron patterns and round-trips weekday and Sunday schedules", () => {
    for (const text of ["30 7 * * 1-5","30 8 * * 0,6","30 8 * * 0","0 22 * * *","*/5 * * * *"]) {
      expect(cronFor(initialTiming(text,"UTC"),text)).toBe(text);
    }
  });
  it("supports bounded hourly previews across the autumn repeated hour",()=>{
    const timing=initialTiming("7 * * * *","America/New_York");
    expect(timing.cadence).toBe("hourly");
    expect(cronFor(timing)).toEqual("7 * * * *");
    expect(preview(timing,new Date("2026-11-01T05:06:35Z")).map(d=>d.toISOString())).toEqual([
      "2026-11-01T05:07:00.000Z","2026-11-01T06:07:00.000Z","2026-11-01T07:07:00.000Z",
    ]);
  });
  it("previews weekend-only checks in the selected zone",()=>{
    const days=preview(initialTiming("0 7 * * 0,6","UTC"),new Date("2026-12-17T11:00:00Z"));
    expect(days.map(d=>d.getUTCDay())).toEqual([6,0,6]);
  });
  it("skips missing local times and includes both occurrences of a repeated hour", () => {
    const zone="America/New_York";
    expect(preview(initialTiming("30 2 * * *","Missing/Zone"))).toEqual([]);
    const spring=preview(initialTiming("30 2 * * *",zone),new Date("2026-03-08T05:00:00Z"));
    expect(spring[0]?.toISOString()).toBe("2026-03-09T06:30:00.000Z");
    const autumn=preview(initialTiming("30 1 * * *",zone),new Date("2026-11-01T04:00:00Z"));
    expect(autumn.slice(0,2).map(d=>d.toISOString())).toEqual(["2026-11-01T05:30:00.000Z","2026-11-01T06:30:00.000Z"]);
  });
});

describe("lists and evidence",()=>{
  it("reads all pages before filtering and terminates a repeated offset",async()=>{
    const rows=Array.from({length:211},(_,i)=>String(i));
    expect(await collectPages((start,count)=>Promise.resolve(rows.slice(start,start+count)),String)).toEqual(rows);
    await expect(collectPages(()=>Promise.resolve(rows.slice(0,100)),String)).rejects.toThrow();
  });
  it("only compares distinct, earlier, terminal reports with identical inputs",()=>{
    const previous: Report={id:"earlier",input_sha256:"same",url:"fixture://healthy",profile:"standard",started_at:stamp,duration_ms:33,status:"passed",evidence_expires_at:stamp,requests:1};
    const report={...previous,id:"current",started_at:"2026-02-01T00:00:00Z"};
    expect(matchingChecks(report,[report,previous,{...previous,id:"later",started_at:"2026-03-01T00:00:00Z"},
      {...previous,id:"mismatch",input_sha256:"other"},{...previous,id:"busy",status:"running"}])).toEqual([previous]);
  });
  it("keeps all locales and their variable names in sync",()=>{
    const refs=(value:string)=>value.match(/\{\{\w+\}\}/g)?.sort();
    for (const locale of [ja,ar]) {
      expect(Object.keys(locale).sort()).toEqual(Object.keys(en).sort());
      for (const key of Object.keys(en) as (keyof typeof en)[]) expect(refs(locale[key]),key).toEqual(refs(en[key]));
    }
  });
});
