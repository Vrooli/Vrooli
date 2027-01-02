import { describe, expect, it, vi } from "vitest";
import { stepsApi, type Step, type Picture } from "../api/steps";
import { makeApiError } from "../api/client";
import { EditSession, replayBatch, saveAsTool } from "./editing";
import { explainFailure, stepProblem, collageStep, duplicate, reorder, prepareCopy, remove, planWords } from "./model";

const input = { title: "Hill", photo_id: "hill", kind: "picture" as const, steps: [] };
const picture = (revision: string, steps: Step[] = []): Picture => ({
  ...input, id: "p", revision, steps, created_at: "", versions: [], status: "draft",
});
const steps: Step[] = [
  { id: "1", tool: "adjust", params: { brightness: 12 }, result_ref: "out/1" },
  { id: "2", tool: "filter" },
  { id: "3", from: "1", tool: "crop" },
  { id: "4", tool: "inpaint", mask_ref: "m", reference_step: "1", use_ref: "out/4" },
  { id: "5", tool: "adjust" },
];

describe("Safety review", () => {
  it("offers model setup only if the reviewer is unavailable", () => {
    const absent = 'step 1 (video_edit): model is not installed (needed for safety review): /home/private/cache';
    expect(stepProblem(absent).kind).toBe("checker");
    expect(explainFailure(absent)).toBe(explainFailure("reviewer_unavailable"));
    expect(explainFailure(absent)).not.toMatch(/private/);
    expect(stepProblem("review blocked").kind).toBe("blocked");
    expect(explainFailure("review blocked")).toContain("cannot be released");
  });
});

describe("One strip, one graph", () => {
  it("preserves references on copy and prevents cycles on move", () => {
    expect(duplicate(steps, 0)[1]?.id).not.toBe("1");
    expect(reorder(steps, 0, 2)).toEqual(steps);
    expect(reorder(steps, 4, 3)[3]?.id).toBe("5");
    expect(remove(steps, 0)[1]?.from).toBe("original");
    expect(remove(steps, 0)[2]?.reference_step).toBeUndefined();
    const copy = prepareCopy(steps);
    expect(copy[2]?.from).toBe(copy[0]?.id);
    expect(copy[3]?.reference_step).toBe(copy[0]?.id);
    expect(copy[3]?.use_ref).toBeUndefined();
    expect(copy[0]?.result_ref).toBeUndefined();
  });
  it("keeps generation-only book cards expanded on copy", () => {
    const first={id:"art",tool:"book_art_cover",generation_only:true};
    expect(prepareCopy([first])[0]?.generation_only).toBe(true);
  });
  it("preserves the source references and aspect ratios of a collage",()=>{
    const step=collageStep([{id:"tall",width:60,height:120},{id:"wide",width:120,height:60}],2,16);
    expect(step.plates).toEqual([
      {ref:"library:tall",width:760,height:1520,x:388,y:8},
      {ref:"library:wide",width:1520,height:760,x:1544,y:388},
    ]);
    expect(prepareCopy([step])[0]?.plates).toEqual(step.plates);
  });
  it("shows multiple requested changes as a plan before making anything", () => {
    expect(planWords("a bit warmer, then black and white").length).toBe(2);
    expect(planWords("   ")).toEqual([]);
  });
});

describe("A safe return", () => {
  afterEach(() => vi.restoreAllMocks());
  it("coalesces slider changes, keeps an untouched original to undo to and never starts AI on edit", async () => {
    const initial = picture("original");
    vi.spyOn(stepsApi, "create").mockResolvedValue(initial);
    const update = vi.spyOn(stepsApi, "update").mockImplementation((_id, patch) => Promise.resolve(picture("next", patch.steps)));
    const restore = vi.spyOn(stepsApi, "restore").mockResolvedValue(initial);
    const render = vi.spyOn(stepsApi, "render");
    const session = new EditSession(input);
    session.change(steps.slice(0, 2));
    session.change(steps.map(s => ({...s, use_ref:undefined})));
    await session.flush();
    expect(update).toHaveBeenCalledTimes(1);
    expect(update.mock.calls[0]?.[1]).toMatchObject({ base_revision: "original" });
    expect(render).not.toHaveBeenCalled();
    await session.undo();
    expect(restore).toHaveBeenCalledWith("p", "original", "next");
    expect(session.snapshot().steps).toEqual([]);
    await session.redo();
    expect(restore).toHaveBeenLastCalledWith("p", "next", "original");
  });
  it("finishes a quick draft on restore while leaving an AI draft unstarted",async()=>{
    const crop=picture("crop",[{id:"q",tool:"crop",params:{width:32,height:32},state:"quick"}]);
    const ai=picture("make",[{id:"m",tool:"inpaint",state:"waiting"}]);
    vi.spyOn(stepsApi,"restore").mockResolvedValueOnce(crop).mockResolvedValueOnce(ai);
    const render=vi.spyOn(stepsApi,"render").mockResolvedValue({...crop,status:"completed",result_ref:"square.png"});
    const session=new EditSession(input,picture("now"));
    await session.restore("crop");
    expect(session.snapshot().picture?.result_ref).toBe("square.png");
    await session.restore("make");
    expect(session.snapshot().picture?.status).toBe("draft");
    expect(render).toHaveBeenCalledTimes(1);
  });
  it("holds onto unsaved changes through a failed update", async () => {
    vi.spyOn(stepsApi, "update").mockRejectedValueOnce(new Error("offline")).mockResolvedValue(picture("recovered", steps));
    const restore = vi.spyOn(stepsApi, "restore").mockResolvedValue(picture("start"));
    vi.spyOn(stepsApi, "render").mockResolvedValue(picture("recovered", steps));
    const session = new EditSession(input, picture("start"));
    session.change(steps.map(s => ({...s, use_ref:undefined})));
    await session.flush();
    expect(session.snapshot()).toMatchObject({ error: "offline", dirty: true });
    await session.undo();
    expect(restore).toHaveBeenCalledWith("p", "start", "recovered");
    expect(session.snapshot()).toMatchObject({ steps:[],error:"",dirty:false });
  });
  it("makes exactly the requested number of separate seeds on explicit action", async()=>{
    let p=picture("a",[{id:"make",tool:"text_to_image",seed:4,params:{prompt:"pine forest"},state:"waiting"}]);
    const render=vi.spyOn(stepsApi,"render").mockImplementation(()=>{
      p={...p,status:"completed",steps:p.steps.map(s=>({...s,state:"good"}))};
      return Promise.resolve(p);
    });
    const update=vi.spyOn(stepsApi,"update").mockImplementation((_id,c)=>{
      p=picture(String(c.steps[0]?.seed),c.steps);
      return Promise.resolve(p);
    });
    const session=new EditSession(input,p);
    expect(render).not.toHaveBeenCalled();
    await session.make("make",3);
    expect(update).toHaveBeenCalledTimes(2);
    expect(render).toHaveBeenCalledTimes(3);
    expect(new Set(render.mock.calls.map(args=>args[1])).size).toBe(3);
  });
  it("redraws fast steps under a stale result without submitting a remake",async()=>{
    const plan:Step[]=[{id:"q",tool:"adjust",state:"quick"},{id:"m",tool:"inpaint",state:"old",result_ref:"out/prior"}];
    const stale={...picture("old",plan),status:"stale" as const};
    vi.spyOn(stepsApi,"update").mockResolvedValue(picture("old",plan));
    const render=vi.spyOn(stepsApi,"render").mockResolvedValue(stale);
    const session=new EditSession(input,picture("start"));
    session.change(plan);
    await session.flush();
    expect(render).toHaveBeenCalledWith("p","old");
    expect(session.snapshot().picture?.status).toBe("stale");
  });
  it("strips previous pictures and results from a reusable tool", async () => {
    const create = vi.spyOn(stepsApi, "create").mockResolvedValue(picture("tool"));
    await saveAsTool("Sun", steps.slice(0, 1), ["1/brightness"]);
    expect(create).toHaveBeenCalledWith({ kind: "tool", title: "Sun", asks: ["1/brightness"], steps: [{id:"1",tool:"adjust",params:{brightness:12}}] });
  });
  it("tries three first, continues past two misses and undoes only the changes it made", async () => {
    vi.spyOn(stepsApi, "load").mockImplementation(id => Promise.resolve({...picture("next", steps), id}));
    const render = vi.spyOn(stepsApi, "batch").mockImplementation(id => Promise.resolve({
      before: "start",
      picture: {...picture("next", steps), id, status: ["8","24"].includes(id) ? "failed" : "completed", result_ref: "out/"+id},
    }));
    const restore = vi.spyOn(stepsApi, "restore").mockResolvedValue(picture("start"));
    const batch = replayBatch(Array.from({length:40}, (_,i) => String(i+1)), steps.slice(0,1));
    await batch.tryThree();
    expect(render).toHaveBeenCalledTimes(3);
    await batch.rest();
    expect(batch.rows.filter(row => row.error).map(row => row.id)).toEqual(["8","24"]);
    expect(render).toHaveBeenCalledTimes(40);
    await batch.undo();
    expect(restore).toHaveBeenCalledTimes(40);
  });
});

describe("Revision and job races",()=>{
  afterEach(()=>vi.restoreAllMocks());

  it("requests a single render for rapid double taps and honors stop after current", async()=>{
    const initial=picture("one",[{id:"a",tool:"text_to_image",state:"waiting"}]);
    const session=new EditSession(input,initial);
    const render=vi.spyOn(stepsApi,"render").mockImplementation(()=>{
      session.stopAfterCurrent();
      return Promise.resolve({...initial,status:"completed"});
    });
    await Promise.all([session.make("a",4),session.make("a",4)]);
    expect(render).toHaveBeenCalledTimes(1);
    expect(session.snapshot().remaining).toBe(0);
  });

  it("leaves a paused take in Activity without reordering it or waiting to send more",async()=>{
    const original=picture("make",[{id:"a",tool:"text_to_image",state:"waiting"}]);
    const paused:Picture={...original,status:"running",active_job:{id:"j",state:"queued",progress:0,start_after:"paused"}};
    const render=vi.spyOn(stepsApi,"render").mockResolvedValue(paused);
    const load=vi.spyOn(stepsApi,"load").mockRejectedValue(new Error("Unexpected poll"));
    const session=new EditSession(input,original);
    await session.make("a",3);
    expect(session.snapshot()).toMatchObject({picture:paused,remaining:0,error:""});
    expect(render).toHaveBeenCalledTimes(1);
    expect(load).not.toHaveBeenCalled();
  });

  it("keeps a clip confirmation for one explicit render only",async()=>{
    const step={id:"a",tool:"image_to_video",params:{prompt:"colored squares",consent_affirmed:true}};
    const session=new EditSession(input,picture("a"));
    const update=vi.spyOn(stepsApi,"update").mockImplementation((_id,input)=>Promise.resolve(picture("video",input.steps)));
    const render=vi.spyOn(stepsApi,"render").mockResolvedValue({...picture("video",[step]),status:"failed"});
    session.change([step],"a");
    await session.play();
    expect(update.mock.calls[0]?.[1].steps[0]?.params).toEqual(step.params);
    expect(session.snapshot().affirmed).toBeUndefined();
    await session.play();
    expect(update.mock.calls[1]?.[1].steps[0]?.params).toEqual({prompt:"colored squares"});
    expect(prepareCopy([step])[0]?.params).toEqual({prompt:"colored squares"});
    expect(render).toHaveBeenCalledTimes(2);
  });

  it("never inherits permission to acquire models, fall back or spend from another client",async()=>{
    const keep={prompt:"Harbor",sell:true,host:true,public:true,adapters:[{adapter_id:"ink",scale:.7}]};
    const external={id:"a",tool:"text_to_image",params:{
      ...keep,allow_byok:true,allowByok:true,auto_acquire:true,autoAcquire:true,fallback_policy:"any",fallbackPolicy:"any",
      consent_affirmed:true,consentAffirmed:true,allow_reclaim:true,allowReclaim:true,privateOk:true,private_ok:true,
      terms_ok:true,termsOk:true,awayOk:true,away_ok:true,costOk:true,cost_ok:true,
      adapters:[{...keep.adapters[0],licenseTermsAccepted:true,license_terms_accepted:true}],
    }};
    const original=picture("external",[external]);
    expect(prepareCopy(original.steps)[0]?.params).toEqual(keep);
    const update=vi.spyOn(stepsApi,"update").mockImplementation((_id,input)=>Promise.resolve(picture("local",input.steps)));
    const render=vi.spyOn(stepsApi,"render").mockResolvedValue({...original,status:"completed"});
    const session=new EditSession(input,original);
    await session.play();
    expect(update.mock.calls[0]?.[1].steps[0]?.params).toEqual(keep);
    expect(render).toHaveBeenCalledWith("p","local",false);
    expect(external.params.allowByok).toBe(true);
  });

  it("sends the latest gesture after a slow PUT using the acknowledged base revision",async()=>{
    let ack:(saved:Picture)=>void=()=>undefined;
    const first=new Promise<Picture>(resolve=>{ack=resolve;});
    const one=[{id:"a",tool:"adjust",params:{brightness:10}}];
    const two=[{id:"a",tool:"adjust",params:{brightness:32}}];
    const update=vi.spyOn(stepsApi,"update").mockReturnValueOnce(first).mockResolvedValue(picture("two",two));
    const render=vi.spyOn(stepsApi,"render").mockResolvedValue({...picture("two",two),status:"completed"});
    const session=new EditSession(input,picture("zero"));
    session.change(one);
    const earlier=session.flush();
    session.change(two);
    const later=session.flush();
    expect(update).toHaveBeenCalledTimes(1);
    expect(session.snapshot().steps).toEqual(two);
    ack(picture("one",one));
    await Promise.all([earlier,later]);
    expect(update).toHaveBeenLastCalledWith("p",expect.objectContaining({steps:two,base_revision:"one"}));
    expect(render).toHaveBeenCalledTimes(1);
    expect(render).toHaveBeenCalledWith("p","two");
    expect(session.snapshot()).toMatchObject({dirty:false,saving:false,steps:two});
  });

  it("waits for running quick work and surfaces polling failures without losing the last revision",async()=>{
    const running:Picture={...picture("render",steps),status:"running"};
    const complete:Picture={...running,status:"completed",result_ref:"out/ready"};
    const load=vi.spyOn(stepsApi,"load").mockRejectedValueOnce(new Error("Network offline")).mockResolvedValue(complete);
    const session=new EditSession(input,running);
    expect(await session.finishQuick()).toBeUndefined();
    expect(session.snapshot()).toMatchObject({error:"Network offline",picture:running});
    expect(await session.finishQuick()).toEqual(complete);
    expect(session.snapshot().error).toBe("");
    expect(load).toHaveBeenCalledWith("p","render");
  });

  it("retains the prior version and stack when rendering or restoring fails",async()=>{
    const plan:Step[]=[{id:"a",tool:"adjust"}];
    const session=new EditSession(input,{...picture("two",plan),versions:[{revision:"one",created_at:""},{revision:"two",created_at:""}]});
    vi.spyOn(stepsApi,"render").mockRejectedValue(new Error("Offline"));
    vi.spyOn(stepsApi,"restore").mockRejectedValueOnce(new Error("No connection")).mockResolvedValue(picture("one"));
    await session.play();
    expect(session.snapshot()).toMatchObject({error:"Offline",saving:false});
    await session.undo();
    expect(session.snapshot()).toMatchObject({error:"No connection",canUndo:true,canRedo:false,steps:plan});
    await session.undo();
    expect(session.snapshot()).toMatchObject({error:"",canUndo:false,canRedo:true,steps:[]});
  });

  it("retries only entitlement denials, including concurrent ones, and still stops at the sample",async()=>{
    const apply=vi.spyOn(stepsApi,"batch").mockImplementation(id=>Promise.resolve({before:"original",
      picture:{...picture("after"),id,status:"completed",result_ref:"out/"+id}}))
      .mockRejectedValueOnce(makeApiError("household_license_required","Denied",403))
      .mockRejectedValueOnce(makeApiError("household_license_required","Denied",403))
      .mockRejectedValueOnce(makeApiError("forbidden","Review required",403));
    const batch=replayBatch(["a","b","c","d"],[{id:"s",tool:"adjust"}]);
    await batch.tryThree();
    expect(batch.blocked).toBe(true);
    await batch.resume();
    expect(apply.mock.calls.map(call=>call[0])).toEqual(["a","b","c","a","b"]);
    expect(batch.blocked).toBe(false);
    expect(batch.rows[2]?.error).toBe("Review required");
    await batch.rest();
    expect(apply.mock.calls.at(-1)?.[0]).toBe("d");
  });

  it("stops a slow batch at the accepted picture and continues only after another request",async()=>{
    const started=vi.spyOn(stepsApi,"batch").mockImplementation(id=>Promise.resolve({before:"original",
      picture:{...picture("after"),id,status:"completed",result_ref:"out/"+id}}));
    const batch=replayBatch(["one","two","three"],[{id:"m",tool:"inpaint",slow:true}]);
    const first=batch.tryThree();
    batch.pause();
    await first;
    expect(started).toHaveBeenCalledTimes(1);
    expect(batch.rows[0]?.ref).toBe("out/one");
    await batch.rest();
    expect(started).toHaveBeenCalledTimes(3);
    const load=vi.spyOn(stepsApi,"load");
    const restore=vi.spyOn(stepsApi,"restore").mockRejectedValueOnce(new Error("Offline")).mockImplementation(id=>{
      if (id==="three") return Promise.reject(makeApiError("conflict","Changed",409));
      return Promise.resolve(picture("original"));
    });
    await batch.undo();
    expect(batch.rows[0]?.error).toBe("Offline");
    expect(batch.rows[2]?.error).toMatch(/newer edits/);
    expect(batch.rows[2]?.ref).toBeUndefined();
    expect(restore).toHaveBeenCalledTimes(3);
    expect(restore).toHaveBeenCalledWith("three","original","after");
    await batch.undo();
    expect(batch.rows[0]?.undone).toBe(true);
    expect(load).not.toHaveBeenCalled();
    expect(restore).toHaveBeenCalledTimes(4);
  });
});


it("keeps requested variations paused when a submitted take can no longer be checked",async()=>{
  const pending=picture("take",[{id:"s",tool:"text_to_image",state:"waiting"}]);
  const render=vi.spyOn(stepsApi,"render").mockResolvedValue({...pending,status:"running"});
  const load=vi.spyOn(stepsApi,"load").mockRejectedValue(new Error("Lost contact"));
  try {
    const session=new EditSession(input,pending);
    await session.make("s",4);
    expect(load).toHaveBeenCalledWith("p","take");
    expect(render).toHaveBeenCalledTimes(1);
    expect(session.snapshot()).toMatchObject({remaining:0,error:"Lost contact"});
  } finally {vi.restoreAllMocks();}
});


it.each(["paused","2999-01-01T00:00:00Z"])("stops at a held child (%s) and rechecks its revision before finishing the sample",async start_after=>{
  const queued:Picture={...picture("changed"),id:"first",status:"running",active_job:{id:"job",state:"queued",start_after,progress:0}};
  const submit=vi.spyOn(stepsApi,"batch").mockImplementation(id=>Promise.resolve({before:"old",picture:{
    ...picture("next"),id,status:"completed",result_ref:"out/"+id,
  }})).mockResolvedValueOnce({before:"original",picture:queued});
  const load=vi.spyOn(stepsApi,"load").mockResolvedValueOnce({...queued,status:"completed",result_ref:"out/first",active_job:undefined});
  try {
    const run=replayBatch(["a","b","c","d"],[{id:"m",tool:"inpaint",slow:true}]);
    await run.tryThree();
    expect(submit).toHaveBeenCalledTimes(1);
    expect(load).not.toHaveBeenCalled();
    expect(run.rows[0]).toMatchObject({after:"changed",before:"original",job:queued.active_job});
    await run.check();
    expect(load).toHaveBeenCalledWith("first","changed",expect.any(AbortSignal));
    expect(submit).toHaveBeenCalledTimes(1);
    expect(run.paused).toBe(true);
    await run.resume();
    expect(submit.mock.calls.map(call=>call[0])).toEqual(["a","b","c"]);
    expect(run.rows.map(row=>row.ref)).toEqual(["out/first","out/b","out/c"]);
    await run.rest();
    expect(submit.mock.calls.map(call=>call[0])).toEqual(["a","b","c","d"]);
  } finally { submit.mockRestore(); load.mockRestore(); }
});

it("detaches pending poll timers, then rechecks the existing revision and stops at three",async()=>{
  vi.useFakeTimers();
  const pending:Picture={...picture("after"),id:"first",status:"running",active_job:{id:"job",state:"running",progress:50}};
  const submit=vi.spyOn(stepsApi,"batch").mockImplementation(id=>Promise.resolve({before:"before",picture:{
    ...picture("after"),id,status:"completed",result_ref:"out/"+id,
  }})).mockResolvedValueOnce({before:"before",picture:pending});
  const load=vi.spyOn(stepsApi,"load").mockResolvedValue({...pending,status:"completed",result_ref:"out/first",active_job:undefined});
  try {
    const run=replayBatch(["a","b","c","d"],[{id:"m",tool:"inpaint",slow:true}]);
    const start=run.tryThree();
    await vi.advanceTimersByTimeAsync(0);
    run.pause();
    await vi.advanceTimersByTimeAsync(300000);
    await start;
    expect(load).not.toHaveBeenCalled();
    expect(submit).toHaveBeenCalledTimes(1);
    await run.rest();
    expect(submit.mock.calls.map(call=>call[0])).toEqual(["a","b","c"]);
  } finally { vi.useRealTimers(); submit.mockRestore(); load.mockRestore(); }
});

it("aborts only the observation when the owner leaves mid-read and keeps a reversible receipt",async()=>{
  vi.useFakeTimers();
  const pending:Picture={...picture("new"),id:"first",status:"running",active_job:{id:"job",state:"running",progress:10}};
  const submit=vi.spyOn(stepsApi,"batch").mockResolvedValue({before:"old",picture:pending});
  const restore=vi.spyOn(stepsApi,"restore").mockResolvedValue(picture("old"));
  const update=vi.fn();
  const load=vi.spyOn(stepsApi,"load").mockImplementation((_id,_revision,signal)=>
    new Promise((_resolve,reject)=>{ signal?.addEventListener("abort",()=>reject(new DOMException("Stopped","AbortError"))); }));
  try {
    const run=replayBatch(["a","b","c","d"],[{id:"s",tool:"inpaint",slow:true}],update);
    const start=run.tryThree();
    await vi.advanceTimersByTimeAsync(1300);
    expect(load).toHaveBeenCalledTimes(1);
    void run.dispose();
    update.mockClear();
    await start;
    expect(load.mock.calls[0]?.[2]?.aborted).toBe(true);
    expect(run.rows[0]?.error).toBeUndefined();
    expect(submit).toHaveBeenCalledTimes(1);
    await run.undo();
    expect(restore).toHaveBeenCalledWith("first","old","new");
    expect(update).not.toHaveBeenCalled();
  } finally { vi.useRealTimers(); submit.mockRestore(); load.mockRestore(); restore.mockRestore(); }
});
