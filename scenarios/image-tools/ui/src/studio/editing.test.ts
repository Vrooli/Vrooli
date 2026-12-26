import { describe, expect, it, vi } from "vitest";
import { stepsApi, type Step, type Picture } from "../api/steps";
import { EditSession, replayBatch, saveAsTool } from "./editing";
import { explainFailure, isCheckerMissing, collageStep, duplicate, reorder, prepareCopy, remove, planWords } from "./model";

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
    expect(isCheckerMissing(absent)).toBe(true);
    expect(explainFailure(absent)).toBe(explainFailure("reviewer_unavailable"));
    expect(explainFailure(absent)).not.toMatch(/private/);
    expect(isCheckerMissing("review blocked")).toBe(false);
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
    expect(restore).toHaveBeenCalledWith("p", "original");
    expect(session.snapshot().steps).toEqual([]);
    await session.redo();
    expect(restore).toHaveBeenLastCalledWith("p", "next");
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
    expect(restore).toHaveBeenCalledWith("p", "start");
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
    const load=vi.spyOn(stepsApi,"load").mockImplementation(id=>Promise.resolve(picture(id==="three"?"later":"after")));
    const restore=vi.spyOn(stepsApi,"restore").mockRejectedValueOnce(new Error("Offline")).mockResolvedValue(picture("original"));
    await batch.undo();
    expect(batch.rows[0]?.error).toBe("Offline");
    expect(batch.rows[2]?.error).toMatch(/newer edits/);
    expect(restore).toHaveBeenCalledTimes(2);
    await batch.undo();
    expect(batch.rows[0]?.undone).toBe(true);
    expect(load).toHaveBeenCalledTimes(5);
    expect(restore).toHaveBeenCalledTimes(3);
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

