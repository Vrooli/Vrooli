import { type CheckPlan, type Profile, restoredChecks, presets, validChecks, openingRoute } from "./journeyChecks";
import { ActionType, GestureType, SwipeDirection } from "@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb";
import { ExecutionTimelineSchema } from "@vrooli/proto-types/browser-automation-studio/v1/timeline/container_pb";
import Runs from "./Runs";
import { JourneyDiagnostics } from "./JourneyDiagnostics";
import { BrowserNetworkMode as Mode, BrowserProfileSchema } from "@vrooli/proto-types/browser-automation-studio/v1/base/browser_profile_pb";
import { environmentOf, validEnvironment } from "./conditions";
import { useState } from "react";
import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { AssertionMode, ExecutionStatus, StepStatus } from "@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb";
import { MemoryRouter, createMemoryRouter, RouterProvider } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  GetExecutionResponseSchema, GetWorkflowResponseSchema, ListExecutionsResponseSchema, ListWorkflowsResponseSchema, ValidateWorkflowResponseSchema, WorkflowSummarySchema,
} from "@vrooli/proto-types/browser-automation-studio/v1/api/service_pb";
import { ExecuteAdhocResponseSchema } from "@vrooli/proto-types/browser-automation-studio/v1/execution/execution_pb";
import { renderWithProviders } from "@/test-utils";
import { fromDeviceRecording } from "./recording";
import { setLocale } from "@/i18n";
import labels from "./i18n/en.json";
import { Steps } from "./Steps";
import type { Program } from "./api";
import * as api from "./api";
import * as client from "@/api/client";
import Editor from "./Editor";
import { TimelineEntrySchema } from "@vrooli/proto-types/browser-automation-studio/v1/timeline/entry_pb";
import { RunFailure } from "./RunFailure";
import { combinedStatus } from "./runStatus";
import Library from "./Library";
import { workflows } from "./api";
import { browserNode, browserProgram, deviceProgram, incomplete, sourceText } from "./model";
import BrowserReview from "./Review";
import { type ComponentProps } from "react";
import type { BrowserEnvironment } from "./api";
function Review(props: Omit<ComponentProps<typeof BrowserReview>,"environment"|"changeEnvironment"|"validation"|"changeValidation">) {
  const [environment,changeEnvironment]=useState<BrowserEnvironment>();
  const [validation,changeValidation]=useState<CheckPlan>();
  return <BrowserReview {...props} validation={validation} changeValidation={changeValidation} environment={environment} changeEnvironment={changeEnvironment}/>;
}

const fieldName = "value";
const restores: (() => void)[] = [];
function track<T extends { mockRestore: () => void }>(spy: T) {
  restores.push(() => spy.mockRestore());
  return spy;
}

function projectFixture() {
  track(vi.spyOn(client,"request")).mockResolvedValue({jobs:[],available:true});
  const input = browserNode("input");
  if (input.action?.params.case === "input") input.action.params.value.selector = "#field";
  const program = browserProgram("Review submission", [input]);
  const workflow = create(WorkflowSummarySchema,{
    id: "example", projectId: "local", name: program.name, flowDefinition: program.definition, version: 3,
  });
  track(vi.spyOn(workflows,"listWorkflows")).mockResolvedValue(create(ListWorkflowsResponseSchema,{workflows:[workflow]}));
  track(vi.spyOn(workflows,"getWorkflow")).mockResolvedValue(create(GetWorkflowResponseSchema,{workflow}));
  return {program};
}

function mount(element: React.ReactElement, path: string) {
  const future={v7_relativeSplatPath:true,v7_startTransition:true};
  renderWithProviders(<MemoryRouter initialEntries={[path]} future={future}>{element}</MemoryRouter>, {withoutRouter:true});
  return userEvent.setup();
}

function Editable({ initial, inspect }: { initial: Program; inspect: (program: Program) => void }) {
  const [program, set] = useState(initial);
  const [index, select] = useState(0);
  return <Steps program={program} locked={false} edit={next => { set(next); inspect(next); }} index={index} select={select} />;
}

describe("visual step editor", () => {
  beforeEach(async()=>{await setLocale("en");});
  afterEach(cleanup);
  it("edits a semantic drop with signed offsets from the target center", async () => {
    let draft: Program = browserProgram("Dispatch",[browserNode("dragDrop")]);
    const user = mount(<Editable initial={draft} inspect={p => { draft = p; }}/>,"/library");
    await user.type(screen.getByLabelText(labels.dragSource),"#parcel");
    expect(incomplete(draft)).toEqual([0]);
    await user.type(screen.getByLabelText(labels.dropTarget),"#dispatch");
    expect(incomplete(draft)).toEqual([]);
    fireEvent.change(screen.getByLabelText(labels.offsetX),{target:{value:"-12"}});
    fireEvent.change(screen.getByLabelText(labels.offsetY),{target:{value:"4"}});
    expect(JSON.parse(sourceText(draft))).toMatchObject({nodes:[{action:{dragDrop:{
      sourceSelector:"#parcel",targetSelector:"#dispatch",targetOffsetX:-12,targetOffsetY:4,
    }}}]});
    expect(screen.getByRole("button", { name:/#parcel → #dispatch -12, 4 px/ })).toBeVisible();
  });
  it("keeps selectors separate from click counts and replaces only the chosen gesture", async () => {
    let draft: Program = browserProgram("Parcel",[browserNode("click")]);
    const user = mount(<Editable initial={draft} inspect={p => { draft=p; }}/>,"/library");
    await user.type(screen.getByLabelText(labels.selector),"#cart");
    await user.selectOptions(screen.getByLabelText(labels.clickCount),"3");
    expect(screen.getByLabelText(labels.selector)).toHaveValue("#cart");
    expect(JSON.parse(sourceText(draft))).toMatchObject({nodes:[{action:{click:{clickCount:3,selector:"#cart"}}}]});
    await user.selectOptions(screen.getByLabelText(labels.action),"gesture");
    expect(incomplete(draft)).toEqual([0]);
    await user.type(screen.getByLabelText(labels.selector),"#panel");
    await user.selectOptions(screen.getByLabelText(labels.swipeDirection),String(SwipeDirection.LEFT));
    fireEvent.change(screen.getByLabelText(labels.swipeDistance),{target:{value:"60"}});
    expect(incomplete(draft)).toEqual([]);
    const gesture=()=>JSON.parse(sourceText(draft)).nodes[0].action.gesture;
    expect(gesture()).toMatchObject({distance:60,selector:"#panel",direction:"SWIPE_DIRECTION_LEFT"});
    await user.selectOptions(screen.getByLabelText(labels.gesture),String(GestureType.LONG_PRESS));
    fireEvent.change(screen.getByLabelText(labels.duration),{target:{value:"912"}});
    expect(gesture()).toEqual({gestureType:"GESTURE_TYPE_LONG_PRESS",selector:"#panel",traceLabel:"long-press",durationMs:912});
    await user.selectOptions(screen.getByLabelText(labels.gesture),String(GestureType.DOUBLE_TAP));
    expect(gesture()).toEqual({gestureType:"GESTURE_TYPE_DOUBLE_TAP",selector:"#panel",traceLabel:"double-tap"});
    expect(validEnvironment(draft.definition)).toBe(false);
    expect(validEnvironment(draft.definition,{fingerprint:{viewportWidth:844,viewportHeight:480},simulation:{network:Mode.ONLINE}})).toBe(true);
    expect(validEnvironment(draft.definition,{fingerprint:{viewportWidth:844,viewportHeight:481},simulation:{network:Mode.ONLINE}})).toBe(false);
  });
  it("maps a swipe onto the captured screen and updates it as coordinates change", async () => {
    const at="2026-12-17T09:17:00Z";
    const id="emulator-avd-123456781234567812345678abcdef12";
    const draft=fromDeviceRecording({ id:"gesture",surface_id:id,device_id:id,kind:"emulator",started_at:at,state:"stopped",
      events:[{at,seq:1,action:"swipe",x:160,y:480,x2:160,y2:160,width:320,height:640,duration_ms:245}] });
    const user=mount(<Editable initial={draft} inspect={()=>undefined}/>,"/library");
    expect(screen.getByText("160, 480 → 160, 160")).toBeVisible();
    expect(screen.getByText(labels.screenPixels.replace("{{size}}","320 × 640")+" · "+labels.ms.replace("{{value}}","245"))).toBeVisible();
    expect(screen.getByText(labels.androidEmulator+" · abcdef12")).toBeVisible();
    const end = screen.getByLabelText(labels.endY);
    await user.clear(end);
    await user.type(end,"0.5");
    expect(screen.getByText("160, 480 → 160, 320")).toBeVisible();
    expect(draft.device_id).toBe(id);
  });
  it("makes the Android expected text and selected-state checks explicit and mutually exclusive",async()=>{
    let draft: Program=deviceProgram("Confirm",[{id:"status",kind:"semantic-assert",target:"",timeout_ms:5000,arguments:{}}]);
    const user=mount(<Editable initial={draft} inspect={p=>{draft=p;}}/>,"/library");
    await user.type(screen.getByLabelText(labels.target),"Reservation status");
    expect(incomplete(draft)).toEqual([0]);
    await user.type(screen.getByLabelText(labels.expectedValue),"Bike confirmed");
    expect(incomplete(draft)).toEqual([]);
    expect(JSON.parse(sourceText(draft))).toMatchObject({steps:[{arguments:{expected:"Bike confirmed"}}]});
    await user.selectOptions(screen.getByLabelText(labels.check),"selected");
    expect(screen.queryByLabelText(labels.expectedValue)).toBeNull();
    expect(sourceText(draft)).not.toContain("Bike confirmed");
    expect(JSON.parse(sourceText(draft))).toMatchObject({steps:[{arguments:{selected:true}}]});
    expect(incomplete(draft)).toEqual([]);
  });
  it("requires both expected frame dimensions and draws the gesture at the selected size",async()=>{
    let draft: Program=deviceProgram("Swipe",[{id:"drawer",kind:"swipe",target:"",timeout_ms:5000,
      arguments:{start_x:0.5,start_y:0.75,end_x:0.5,end_y:0.25,duration_ms:250}}]);
    const user=mount(<Editable initial={draft} inspect={p=>{draft=p;}}/>,"/library");
    await user.click(screen.getByText(labels.expectedScreen));
    await user.type(screen.getByLabelText(labels.width),"320");
    expect(incomplete(draft)).toEqual([0]);
    await user.type(screen.getByLabelText(labels.height),"640");
    expect(incomplete(draft)).toEqual([]);
    expect(screen.getByText("160, 480 → 160, 160")).toBeVisible();
    expect(JSON.parse(sourceText(draft))).toMatchObject({steps:[{arguments:{width:320,height:640}}]});
  });
  it("writes native text and attribute assertions with explicit value and timing", async () => {
    let draft: Program = browserProgram("Check",[browserNode("assert")]);
    const user = mount(<Editable initial={draft} inspect={p => { draft = p; }}/>,"/library");
    await user.type(screen.getByLabelText(labels.selector),"#notice");
    await user.selectOptions(screen.getByLabelText(labels.check),String(AssertionMode.ATTRIBUTE_CONTAINS));
    expect(incomplete(draft)).toEqual([0]);
    await user.type(screen.getByLabelText(labels.attributeName),"title");
    await user.type(screen.getByLabelText(labels.expectedValue),"Welcome");
    await user.click(screen.getByLabelText(labels.caseSensitive));
    expect(incomplete(draft)).toEqual([]);
    await user.click(screen.getByText(labels.timing));
    await user.type(screen.getByLabelText(labels.timeout),"1200");
    await user.selectOptions(screen.getByLabelText(labels.failureBehavior),"continue");
    const retry = screen.getByLabelText(labels.retryCount);
    await user.clear(retry);
    await user.type(retry,"2");
    expect(JSON.parse(sourceText(draft))).toMatchObject({nodes:[{
      action:{assert:{selector:"#notice",attributeName:"title",expected:{stringValue:"Welcome"},caseSensitive:false,timeoutMs:1200}},
      executionSettings:{continueOnError:true,resilience:{maxAttempts:3}},
    }]});
    await user.selectOptions(screen.getByLabelText(labels.check),String(AssertionMode.TEXT_EQUALS));
    expect(screen.queryByLabelText(labels.attributeName)).toBeNull();
    expect(screen.getByLabelText(labels.expectedValue)).toHaveValue("Welcome");
  });
  it("switches a fixed delay to a selector and preserves exact zero when edited", async () => {
    let draft: Program = browserProgram("Await",[browserNode("wait")]);
    const user = mount(<Editable initial={draft} inspect={p => {draft=p;}}/>,"/library");
    const delay = screen.getByLabelText(labels.duration);
    await user.clear(delay);
    expect(sourceText(draft)).toContain("500");
    await user.type(delay,"0");
    expect(JSON.parse(sourceText(draft))).toMatchObject({nodes:[{action:{wait:{durationMs:0}}}]});
    await user.selectOptions(screen.getByLabelText(labels.waitMode),"selector");
    expect(incomplete(draft)).toEqual([0]);
    await user.type(screen.getByLabelText(labels.selector),"#loading");
    await user.selectOptions(screen.getByLabelText(labels.waitState),labels.assertHidden);
    expect(incomplete(draft)).toEqual([]);
    expect(JSON.parse(sourceText(draft))).toMatchObject({nodes:[{action:{wait:{selector:"#loading",state:"WAIT_STATE_HIDDEN"}}}]});
  });
});

describe("library browsing", () => {
  beforeEach(async()=>{ await setLocale("en"); });
  afterEach(()=>{cleanup(); for (const restore of restores.splice(0)) restore();});

  it("filters indexed paths without refetching and retains current search context in editor links",async()=>{
    const assets = Array.from({length:64}, (_,i) => ({
      id:"case-"+String(i),scenario:"device-control",name:"Heading "+String(i),
      path:"bas/cases/heading-"+String(i)+".json",kind:"case",step_count:1,eligible:true,
      requirements:i===12?["REF+12"]:[],
    }));
    const query = track(vi.spyOn(client,"request")).mockImplementation(path => Promise.resolve(
      path.endsWith("/catalog") ? {assets,unavailable:[]} : {programs:[],bookmarks:[],suites:[]},
    ));
    track(vi.spyOn(workflows,"listWorkflows")).mockResolvedValue(create(ListWorkflowsResponseSchema));
    const user = mount(<Library/>,"/library?scope=scenarioTests&kind=test&offset=30");
    const link = await screen.findByRole("link",{name:/Heading 30/});
    expect(link.getAttribute("href")).toContain("offset=30");
    await user.type(screen.getByRole("searchbox"),"REF+12");
    expect(screen.queryByRole("link",{name:/Heading 30/})).toBeNull();
    const target = await screen.findByRole("link",{name:/Heading 12/});
    const url = new URL(target.getAttribute("href") ?? "", "https://example.test");
    expect(Object.fromEntries(url.searchParams)).toEqual({q:"REF+12",scope:"scenarioTests",kind:"test",asset:"case-12"});
    expect(query).toHaveBeenCalledTimes(2);
  });
});

describe("program review", () => {
  beforeEach(async()=>{ await setLocale("en"); });
  afterEach(()=>{cleanup(); for (const restore of restores.splice(0)) restore();});

  it("retires an expired device review and requires a new approval before dispatch",async()=>{
    const draft = { ...deviceProgram("Check"), version:1, device_id:"fixture" };
    const report = { runnable:true, gaps:[], warnings:[] };
    const validate = track(vi.spyOn(api,"reviewProgram"))
      .mockResolvedValueOnce({report,approval:{id:"previous",signature:"a",expires_at:Date.now()-1}})
      .mockResolvedValueOnce({report,approval:{id:"next",signature:"b",expires_at:Date.now()+60_000}});
    const execute = track(vi.spyOn(api,"runDevice"));
    track(vi.spyOn(client,"request")).mockResolvedValue({surfaces:[]});
    const user=mount(<Review program={draft} inspect={()=>undefined}/>,"/library");
    await user.click(screen.getByRole("button",{name:labels.validate}));
    expect(await screen.findByText(labels.expiredReview)).toBeVisible();
    expect(screen.queryByRole("button",{name:labels.launchRun})).toBeNull();
    await user.click(screen.getByRole("button",{name:labels.validate}));
    expect(await screen.findByRole("button",{name:labels.launchRun})).toBeDisabled();
    expect(screen.getByLabelText(labels.confirm)).not.toBeChecked();
    expect(validate).toHaveBeenCalledTimes(2);
    expect(execute).not.toHaveBeenCalled();
  });

  it("links a repaired locator to the same step on the newer saved revision",async()=>{
    const snapshot=(version:number, selector:string)=>{
      const node=browserNode("click","failed");
      if (node.action?.params.case === "click") node.action.params.value.selector=selector;
      return {...browserProgram("Old draft",[node]),id:"local",version};
    };
    const before=snapshot(1,"#old"),after=snapshot(2,"#updated");
    const get=track(vi.spyOn(api,"getProgram")).mockImplementation((_id,version)=>Promise.resolve({
      program:version===1?before:after, history:[after,before],
    }));
    mount(<RunFailure executionId="fixture" version={0} error="Timeout 2000ms exceeded."
      origin={{execution_id:"fixture",program_id:"local",name:"Old draft",version:1,latest_version:2}}
      failed={{entry:create(TimelineEntrySchema,{nodeId:"failed"}),number:1}}/>,"/runs?execution=fixture");
    const newer=await screen.findByRole("link",{name:new RegExp(labels.openCurrent)});
    expect(newer).toHaveAttribute("href","/library?program=local&revision=2&step=failed");
    expect(get).toHaveBeenCalledWith("local",1,expect.any(AbortSignal));
    expect(get).toHaveBeenCalledWith("local",2,expect.any(AbortSignal));
    expect(screen.getByText(labels.runTarget).parentElement).toHaveTextContent("#old");
  });

  it("reopens the exact failed step, submits repairs as a copy and keeps the edit on a save error",async()=>{
    const failed=browserNode("click","failed");
    if (failed.action?.params.case === "click") failed.action.params.value.selector="#before";
    const program={...browserProgram("Old draft",[browserNode("wait"),failed]),id:"local",version:1};
    const latest={...program,name:"New work",version:2};
    const get=track(vi.spyOn(api,"getProgram")).mockResolvedValue({program,history:[latest,program]});
    const save=track(vi.spyOn(api,"saveProgram")).mockRejectedValue(new Error("Offline"));
    const router=createMemoryRouter([{path:"/library",element:<Editor/>}],{
      future:{v7_relativeSplatPath:true},initialEntries:["/library?program=local&revision=1&step=failed"],
    });
    renderWithProviders(<RouterProvider router={router} future={{v7_startTransition:true}}/>,{withoutRouter:true});
    const user=userEvent.setup();
    const selector=await screen.findByLabelText(labels.selector);
    expect(get).toHaveBeenCalledWith("local",1,expect.any(AbortSignal));
    expect(selector).toHaveValue("#before");
    await user.clear(selector);
    await user.type(selector,"#repaired");
    await user.click(screen.getByRole("button",{name:labels.copy}));
    await waitFor(()=>expect(save).toHaveBeenCalledOnce());
    expect(save.mock.calls[0]?.[0]).toMatchObject({version:0,id:expect.not.stringMatching(/^local$/)});
    expect(await screen.findByRole("alert")).toBeVisible();
    expect(selector).toHaveValue("#repaired");
    router.dispose();
  });

  it("cannot display a completed combined run without a successful Android result",()=>{
    const guest={program_id:"home",version:1,device_id:"guest"};
    for (const status of ["guest_unavailable","interrupted","browser_unconfirmed","browser_incomplete"]) {
      expect(combinedStatus("completed",{...guest,status})).toBe("not_evaluated");
    }
    expect(combinedStatus("completed",{...guest,status:"failed"})).toBe("failed");
    expect(combinedStatus("completed",{...guest,status:"passed"})).toBe("passed");
    expect(combinedStatus("failed",{...guest,status:"browser_failed"})).toBe("failed");
  });

  it("opens a private report with the original labels without fetching the workflow library",async()=>{
    const id="22b60110-6d30-4642-b01d-21fe0b63ccaf";
    const authored={queue:"Queue the note",retry:"Send the queued note"};
    const read=track(vi.spyOn(client,"request")).mockResolvedValue({origins:[{
      execution_id:id,program_id:"program",name:"Sync after reconnecting",version:2,latest_version:3,
      labels:authored,
    }]});
    const list=track(vi.spyOn(workflows,"listWorkflows")).mockResolvedValue(create(ListWorkflowsResponseSchema));
    track(vi.spyOn(api.executions,"getExecution")).mockResolvedValue(create(GetExecutionResponseSchema,{
      execution:{executionId:id,status:ExecutionStatus.COMPLETED,parameters:{
        browserProfile:{simulation:{network:Mode.INTERRUPT,offlineNodeId:"queue",onlineNodeId:"retry"}},
      }},
    }));
    track(vi.spyOn(api.executions,"getExecutionTimeline")).mockResolvedValue(create(ExecutionTimelineSchema,{
      executionId:id,entries:["queue","retry"].map(nodeId=>({
        id:nodeId,nodeId,action:{type:ActionType.CLICK},aggregates:{status:StepStatus.COMPLETED},
      })),
    }));
    mount(<Runs/>,"/runs?execution="+id);
    expect(await screen.findByText(authored.queue)).toBeVisible();
    expect(screen.getByText(authored.retry)).toBeVisible();
    expect(screen.getByText(labels.dropHere)).toBeVisible();
    expect(screen.getByText(labels.resumeHere)).toBeVisible();
    expect(read.mock.calls[0]?.[0]).toBe("/api/v1/workbench/origins?execution_id="+id);
    expect(list).not.toHaveBeenCalled();
  });

  it("reviews named connection boundaries and requires revalidation after a display change",async()=>{
    const nav=browserNode("navigate","load");
    if(nav.action?.params.case==="navigate") nav.action.params.value.url="https://fixture.test/";
    const draft={...browserProgram("Connection",[nav,browserNode("wait","one"),browserNode("wait","two"),browserNode("wait","three")]),id:"browser",version:1};
    const initial=JSON.stringify(draft.definition);
    const approval={id:"execution",signature:"review",expires_at:Date.now()+60000};
    const validate=track(vi.spyOn(api,"reviewProgram")).mockResolvedValue({report:{runnable:true,gaps:[],warnings:[]},approval});
    const user=mount(<Review program={draft} inspect={()=>undefined}/>,"/library");
    expect(screen.queryByLabelText(labels.timeZone)).toBeNull();
    await user.click(screen.getByText(labels.testConditions));
    await screen.findByLabelText(labels.timeZone);
    await user.selectOptions(screen.getByLabelText(labels.connection),String(Mode.INTERRUPT));
    await user.selectOptions(screen.getByLabelText(labels.goOffline),"two");
    expect(screen.getByLabelText(labels.goOnline)).toHaveValue("three");
    await user.selectOptions(screen.getByLabelText(labels.processorSpeed),"4");
    await user.selectOptions(screen.getByLabelText(labels.timeZone),"Asia/Tokyo");
    await user.selectOptions(screen.getByLabelText(labels.screenSize),"390 × 844");
    await user.click(screen.getByRole("button",{name:labels.validate}));
    await user.click(await screen.findByLabelText(labels.confirm));
    expect(validate.mock.calls[0]?.[1].browser?.environment).toMatchObject({
      fingerprint:{viewportWidth:390,viewportHeight:844,timezoneId:"Asia/Tokyo"},
      simulation:{network:Mode.INTERRUPT,offlineNodeId:"two",onlineNodeId:"three",cpuSlowdown:4}
    });
    await user.selectOptions(screen.getByLabelText(labels.appearance),"dark");
    expect(screen.queryByLabelText(labels.confirm)).toBeNull();
    expect(screen.queryByRole("button",{name:labels.launchRun})).toBeNull();
    expect(JSON.stringify(draft.definition)).toBe(initial);
  });

  it("projects only public conditions for repair and blocks missing connection steps",()=>{
    const p=create(BrowserProfileSchema,{
      simulation:{network:Mode.INTERRUPT,offlineNodeId:"old",onlineNodeId:"retry",cpuSlowdown:6},
      extraHeaders:{"X-Private":"sensitive"},proxy:{server:"private"},fingerprint:{locale:"ja-JP",userAgent:"private"},
    });
    const previous=environmentOf(p);
    expect(previous?.simulation.network).toBe(Mode.INTERRUPT);
    expect(environmentOf(previous)).toEqual(previous);
    expect(JSON.stringify(previous)).not.toMatch(/private|sensitive/i);
    expect(validEnvironment(browserProgram("Changed").definition,previous)).toBe(false);
    expect(environmentOf({fingerprint:{locale:"ja-JP"}})).toBeUndefined();
  });

  it("binds an optional guest and both revisions to one review, without offering a physical target",async()=>{
    const draft={...browserProgram("Check checkout",[browserNode("wait")]),id:"browser",version:3};
    const guest={...deviceProgram("Android back"),id:"back",version:2,step_count:1};
    track(vi.spyOn(client,"request")).mockImplementation(path=>Promise.resolve(
      path.includes("surfaces") ? {surfaces:[
        {id:"guest",name:"Guest",kind:"emulator",isolated:true,driver:"idle",availability:"ready"},
        {id:"phone",name:"Private phone",kind:"device",driver:"idle",availability:"ready"},
      ]} : {programs:[guest]}));
    const approval={id:"execution",signature:"review",expires_at:Date.now()+300000};
    const validate=track(vi.spyOn(api,"reviewProgram")).mockResolvedValue({
      report:{runnable:true,gaps:[],warnings:[]},approval,
      after_steps:[{id:"button",kind:"controller",arguments:{buttons:["BACK"],duration_ms:250},timeout_ms:12000,target:""}],
    });
    const execute=track(vi.spyOn(api,"runBrowser")).mockResolvedValue({program_id:"browser",version:3,execution_id:"execution"});
    const user=mount(<Review program={draft} inspect={()=>undefined}/>,"/library");
    await user.click(screen.getByLabelText(labels.afterBrowser));
    expect(screen.getByRole("button",{name:labels.validate})).toBeDisabled();
    await screen.findByRole("option",{name:/Android back/});
    await user.selectOptions(screen.getByLabelText(labels.afterProgram),"back");
    expect(screen.queryByText(/Private phone/)).toBeNull();
    await user.selectOptions(screen.getByLabelText(labels.afterGuest),"guest");
    await user.click(screen.getByRole("button",{name:labels.validate}));
    await screen.findByText(/250 ms/);
    await user.click(screen.getByLabelText(labels.confirm));
    await user.selectOptions(screen.getByLabelText(labels.afterGuest),"");
    expect(screen.queryByLabelText(labels.confirm)).toBeNull();
    await user.selectOptions(screen.getByLabelText(labels.afterGuest),"guest");
    await user.click(screen.getByRole("button",{name:labels.validate}));
    await user.click(await screen.findByLabelText(labels.confirm));
    await user.click(screen.getByRole("button",{name:labels.launchRun}));
    const launch={version:3,device_id:"",inputs:{},browser:{profile:"minimal",after:{program_id:"back",version:2,device_id:"guest"}}};
    expect(validate).toHaveBeenCalledWith("browser",launch);
    expect(execute).toHaveBeenCalledWith("browser",launch,approval);
  });

  it("opts in only to the selected diagnostics and revalidates after a change",async()=>{
    const draft=browserProgram("Monitor",[browserNode("wait")]);
    const validate=track(vi.spyOn(workflows,"validateWorkflow")).mockResolvedValue(create(ValidateWorkflowResponseSchema,{result:{valid:true}}));
    const execute=track(vi.spyOn(workflows,"executeAdhocWorkflow")).mockResolvedValue(create(ExecuteAdhocResponseSchema,{executionId:"accepted"}));
    const user=mount(<Review program={draft} inspect={()=>undefined}/>,"/library");
    await user.click(screen.getByRole("button",{name:labels.validate}));
    await user.click(await screen.findByRole("checkbox"));
    await user.selectOptions(screen.getByLabelText(labels.evidenceMode),"custom");
    expect(screen.queryByRole("button",{name:labels.launchRun})).toBeNull();
    await user.click(screen.getByLabelText(labels.stepImages));
    await user.click(screen.getByLabelText(labels.networkEvents));
    await user.click(screen.getByRole("button",{name:labels.validate}));
    await user.click(await screen.findByLabelText(labels.confirm));
    await user.click(screen.getByRole("button",{name:labels.launchRun}));
    expect(validate).toHaveBeenCalledTimes(2);
    await waitFor(()=>expect(execute).toHaveBeenCalledOnce());
    expect(execute.mock.calls[0]?.[0].parameters?.artifactConfig).toEqual({
      profile:"custom",collectAssertions:true,collectScreenshots:false,collectConsoleLogs:false,
      collectNetworkEvents:true,collectExtractedData:false,collectDomSnapshots:false,collectCursorTrails:false,collectTelemetry:false,
    });
  });

  it("drops prior validation when values change and requires a fresh explicit review", async () => {
    const {program}=projectFixture();
    const validate=track(vi.spyOn(workflows,"validateWorkflow")).mockResolvedValue(create(ValidateWorkflowResponseSchema,{result:{valid:true}}));
    const execute=track(vi.spyOn(workflows,"executeAdhocWorkflow")).mockResolvedValue(create(ExecuteAdhocResponseSchema,{executionId:"accepted"}));
    const user=mount(<Review program={program} inspect={()=>undefined} />,"/library");
    const input=screen.getByLabelText(fieldName);
    await user.type(input,"before");
    await user.click(screen.getByRole("button",{name:labels.validate}));
    await user.click(await screen.findByRole("checkbox"));
    await user.clear(input);
    await user.type(input,"after");
    expect(screen.queryByRole("button",{name:labels.launchRun})).not.toBeInTheDocument();
    expect(execute).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button",{name:labels.validate}));
    expect(await screen.findByRole("button",{name:labels.launchRun})).toBeDisabled();
    await user.click(screen.getByRole("checkbox"));
    await user.click(screen.getByRole("button",{name:labels.launchRun}));
    await waitFor(()=>expect(execute).toHaveBeenCalledOnce());
    expect(validate).toHaveBeenCalledTimes(2);
    expect(execute.mock.calls[0]?.[0].parameters?.initialStore).toEqual({value:{kind:{case:"stringValue",value:"after"}}});
  });
});

describe("saved browser validation",()=>{
  beforeEach(async()=>{ await setLocale("en"); });
  afterEach(()=>{cleanup(); for (const restore of restores.splice(0)) restore();});
  function program(){
    const open=browserNode("navigate","open");
    if(open.action?.params.case==="navigate")open.action.params.value.url="http://127.0.0.1:8080/tasks";
    return {...browserProgram("Tasks",[open,browserNode("wait","ready")]),id:"fixture",version:2};
  }
  it("keeps extra checks optional, reuses modes without foreign checkpoints and revokes approvals after a mode change",async()=>{
    const profile:Profile={id:"profile",name:"Before shipping",version:1,policy:{...presets.releaseChecks,max_clicks:4}};
    const request=track(vi.spyOn(client,"request")).mockResolvedValue({profiles:[profile]});
    const validate=track(vi.spyOn(api,"reviewProgram")).mockResolvedValue({report:{runnable:true,gaps:[],warnings:[]},
      approval:{id:"private",expires_at:Date.now()+60000,signature:"approved"}});
    const execute=track(vi.spyOn(api,"runBrowser"));
    const user=mount(<Review program={program()} inspect={()=>undefined}/>,"/library");
    expect(request).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button",{name:labels.validate}));
    expect(validate.mock.calls[0]?.[1].browser?.validation).toBeUndefined();
    await user.click(await screen.findByLabelText(labels.confirm));
    await user.click(screen.getByText(labels.configureChecks));
    await user.selectOptions(await screen.findByLabelText(labels.checkProfile),await screen.findByRole("option",{name:profile.name}));
    expect(screen.queryByLabelText(labels.confirm)).toBeNull();
    expect(screen.getByLabelText(labels.checkLighthouse)).toBeDisabled();
    expect(screen.getByLabelText(labels.limitClicks)).toHaveValue(4);
    expect(screen.getByLabelText(labels.checkPrediction)).not.toHaveTextContent(labels.modeBlock);
    await user.click(screen.getByRole("button",{name:labels.moreCheckpoint}));
    expect(screen.getByRole("button",{name:labels.validate})).toBeDisabled();
    await user.selectOptions(screen.getByLabelText(labels.chooseCheckpoints.replace("{{number}}","2")),"open");
    await user.click(screen.getByRole("button",{name:labels.validate}));
    await user.click(await screen.findByLabelText(labels.confirm));
    expect(validate.mock.calls[1]?.[1].browser?.validation).toEqual({...profile.policy,checkpoints:["ready","open"]});
    await user.selectOptions(screen.getByLabelText(labels.checkNetwork),"report");
    expect(screen.queryByLabelText(labels.confirm)).toBeNull();
    expect(execute).not.toHaveBeenCalled();
  });
  it("limits visual approval to one loaded frame from the exact saved revision and clears consent on edit",async()=>{
    const frame="4dab30fb-a65d-4cc0-8d58-f44c764663c1";
    const baseline="a86a671a-3a3d-4a89-866a-e1a91cef08fb";
    const older="006dceb5-634e-4e5c-b754-88f213b420ed";
    const imageURL="/api/v1/browser/screenshots/"+baseline+"/artifacts/screenshots/result.png";
    const revoked=vi.fn();
    class FrameURL extends URL {
      static createObjectURL=()=> "blob:reviewed";
      static revokeObjectURL=revoked;
    }
    const hash=vi.fn(()=>Promise.resolve(new Uint8Array(32).fill(42).buffer));
    vi.stubGlobal("URL",FrameURL);
    vi.stubGlobal("crypto",{randomUUID:crypto.randomUUID.bind(crypto),subtle:{digest:hash}});
    try {
      track(vi.spyOn(client,"request")).mockResolvedValue({profiles:[],origins:[
        {execution_id:baseline,program_id:"fixture",version:2},
        {execution_id:older,program_id:"fixture",version:1},
      ]});
      const bytes=new Uint8Array([17,3]);
      const response=new Response();
      response.blob=()=> Promise.resolve(Object.assign(new Blob([bytes],{type:"image/png"}),{arrayBuffer:()=>Promise.resolve(bytes.buffer)}));
      const capture=track(vi.spyOn(client,"requestRaw")).mockResolvedValue(response);
      track(vi.spyOn(api.executions,"listExecutions")).mockResolvedValue(create(ListExecutionsResponseSchema,{
        executions:[baseline,older].map(executionId=>({executionId,status:ExecutionStatus.COMPLETED})),
      }));
      track(vi.spyOn(api.executions,"getExecutionTimeline")).mockResolvedValue(create(ExecutionTimelineSchema,{
        executionId:baseline,entries:["open","open","ready"].map(nodeId=>({
          nodeId,telemetry:{screenshot:{artifactId:frame,width:1280,height:720,url:imageURL}},
        })),
      }));
      const review=track(vi.spyOn(api,"reviewProgram")).mockResolvedValue({report:{runnable:true,gaps:[],warnings:[]},
        approval:{id:"fixture",expires_at:Date.now()+60000,signature:"approved"}});
      const user=mount(<Review program={program()} inspect={()=>undefined}/>,"/library");
      await user.click(screen.getByText(labels.configureChecks));
      await user.selectOptions(await screen.findByLabelText(labels.checkVisual),"block");
      const source=await screen.findByLabelText(labels.visualRun);
      expect(source).not.toHaveTextContent(older);
      await user.selectOptions(source,baseline);
      const steps=await screen.findByLabelText(labels.visualFrame);
      expect(steps).not.toHaveTextContent("open");
      expect(capture).not.toHaveBeenCalled();
      await user.selectOptions(steps,"ready");
      const preview=await screen.findByRole("img");
      expect(screen.queryByText(labels.visualConsent)).toBeNull();
      fireEvent.load(preview);
      const approve=await screen.findByRole("checkbox",{name:new RegExp(labels.visualConsent)});
      const validate=screen.getByRole("button",{name:labels.validate});
      expect(validate).toBeDisabled();
      await user.click(approve);
      await user.click(validate);
      await screen.findByLabelText(labels.confirm);
      const validation=review.mock.calls[0]?.[1].browser?.validation;
      expect(validation?.visual).toEqual({mode:"block",execution_id:baseline,node_id:"ready",artifact_id:frame,
        width:1280,height:720,sha256:"2a".repeat(32),consent:true});
      expect(restoredChecks({validation})).toBeUndefined();
      expect(hash).toHaveBeenCalledOnce();
      await user.selectOptions(screen.getByLabelText(labels.checkVisual),"report");
      expect(screen.queryByLabelText(labels.confirm)).toBeNull();
      expect(approve).not.toBeChecked();
      expect(screen.getByRole("button",{name:labels.validate})).toBeDisabled();
      await user.selectOptions(screen.getByLabelText(labels.checkProfile),"stepsOnly");
      expect(revoked).toHaveBeenCalledWith("blob:reviewed");
      expect(screen.getByLabelText(labels.checkVisual)).toHaveValue("off");
    } finally {
      cleanup();
      vi.unstubAllGlobals();
    }
  });
  it("switches navigation between a URL and an explicit scenario with one canonical landing path",async()=>{
    let draft=program();
    const user=mount(<Editable initial={draft} inspect={item=>{if(item.kind==="browser")draft=item;}}/>,"/library");
    expect(openingRoute(draft.definition)).toBeUndefined();
    await user.selectOptions(screen.getByLabelText(labels.navigationType),"scenario");
    expect(incomplete(draft)).toEqual([0]);
    await user.type(screen.getByLabelText(labels.scenarioName,{exact:false}),"calendar");
    await user.type(screen.getByLabelText(labels.scenarioRoute),"today");
    expect(openingRoute(draft.definition)).toEqual({scenario:"calendar",path:"/today"});
    await user.type(screen.getByLabelText(labels.scenarioRoute),"?private=value");
    expect(openingRoute(draft.definition)).toBeUndefined();
    await user.selectOptions(screen.getByLabelText(labels.navigationType),"url");
    expect(screen.getByLabelText(labels.url)).toHaveValue("");
  });
  it("preserves only safe limits and valid revision checkpoints on a repair",()=>{
    const plan={...presets.releaseChecks,checkpoints:["ready"]};
    const state={validation:{...plan,token:"secret",identity:"private"},inputs:{user:"sensitive"}};
    expect(restoredChecks(state)).toEqual(plan);
    expect(restoredChecks({validation:{...plan,prediction:"block"}})).toBeUndefined();
    expect(validChecks(program().definition,plan)).toBe(true);
    expect(validChecks(program().definition,{...plan,checkpoints:["old"]})).toBe(false);
    expect(validChecks(program().definition,{...plan,lighthouse:"block"})).toBe(false);
  });
  it("shows every unavailable check with its policy, a recovery step and no passing badge",()=>{
    const rows=[
      ["accessibility","block","checkpoint",labels.checkAccessibility,labels.checkpointMissing],
      ["console","report","no_receipt",labels.checkConsole,labels.checksNoReceipt],
      ["network","block","pending_requests",labels.checkNetwork,labels.pendingRequests],
      ["effort","report","no_clicks",labels.checkEffort,labels.noClicks],
      ["prediction","report","no_pair",labels.checkPrediction,labels.noMousePair],
      ["lighthouse","block","owner_unavailable",labels.checkLighthouse,labels.ownerOffline],
      ["visual","report","visual_owner",labels.checkVisual,labels.visualOwner],
    ] as const;
    const origin:api.Origin={execution_id:"b",program_id:"bike",version:1,latest_version:1,name:"Station",quality:"blocked",checks:{
      plan:{...presets.releaseChecks,console:"report",lighthouse:"block"},
      items:rows.map(([check,mode,reason])=>({check,mode,reason,status:"not_evaluated"})),
    }};
    mount(<JourneyDiagnostics origin={origin} labels={new Map()}/>,"/runs?execution=b");
    expect(screen.getByText(labels.checksBlocked)).toBeVisible();
    for(const [,mode,,name,advice] of rows){
      const item=screen.getByText(name).closest("details");
      expect(item).toHaveAttribute("open");
      expect(item).toHaveTextContent(mode==="block"?labels.modeBlock:labels.report);
      expect(item).toHaveTextContent(labels.notEvaluated);
      expect(item).toHaveTextContent(advice);
    }
    expect(screen.queryByText(labels.passed)).toBeNull();
  });
  it("shows an unavailable single report directly without a passing summary or duplicate verdict",()=>{
    const origin:api.Origin={execution_id:"b",program_id:"bike",version:1,latest_version:1,name:"Station",quality:"not_evaluated",checks:{
      plan:{...presets.stepsOnly,lighthouse:"report"},
      items:[{check:"lighthouse",mode:"report",status:"not_evaluated",reason:"owner_unavailable"}],
    }};
    mount(<JourneyDiagnostics origin={origin} labels={new Map()}/>,"/runs?execution=b");
    expect(screen.getByText(labels.notEvaluated)).toBeVisible();
    expect(screen.getByText(labels.report)).toBeVisible();
    expect(screen.getByText(labels.ownerOffline)).toBeVisible();
    expect(screen.queryByText(/passed/i)).toBeNull();
  });
  it("keeps browser progress and stop available without joining a pending Lighthouse audit",async()=>{
    const id="pending-cold", step="book", title="Reserve a bike";
    const origin:api.Origin={execution_id:id,program_id:"bike",version:2,latest_version:2,name:"Hire",quality:"pending",
      labels:{[step]:title},checks:{plan:{...presets.stepsOnly,lighthouse:"block"}}};
    track(vi.spyOn(client,"request")).mockResolvedValue({origins:[origin]});
    const terminal=vi.spyOn(api.executions,"getExecution");
    track(terminal);
    track(vi.spyOn(api.executions,"getExecutionTimeline")).mockResolvedValue(create(ExecutionTimelineSchema,{
      executionId:id,status:ExecutionStatus.COMPLETED,entries:[{id:"reserve",nodeId:step}],
    }));
    mount(<Runs/>,"/runs?execution="+id);
    expect(await screen.findByText(title)).toBeVisible();
    expect(screen.getByText(labels.lhPending)).toBeVisible();
    expect(screen.getByRole("button",{name:labels.stop})).toBeEnabled();
    expect(terminal).not.toHaveBeenCalled();
  });
  it("links a blocked check on a completed browser run to the correct immutable step",async()=>{
    const id="browser", step="book", title="Reserve a bike";
    const origin:api.Origin={execution_id:id,program_id:"bike",version:2,latest_version:4,name:"Hire",quality:"blocked",
      labels:{[step]:title},checks:{
        plan:{...presets.stepsOnly,network:"block"},
        items:[{check:"network",mode:"block",status:"findings"}],
        steps:[{node_id:step,http:[503],requests:1}],
      }};
    track(vi.spyOn(client,"request")).mockResolvedValue({origins:[origin]});
    track(vi.spyOn(api.executions,"getExecution")).mockResolvedValue(create(GetExecutionResponseSchema,{
      execution:{executionId:id,status:ExecutionStatus.COMPLETED},
    }));
    track(vi.spyOn(api.executions,"getExecutionTimeline")).mockResolvedValue(create(ExecutionTimelineSchema,{executionId:id}));
    mount(<Runs/>,"/runs?execution="+id);
    expect(await screen.findByText(labels.checksBlocked)).toBeVisible();
    expect(screen.getByText(labels.serviceFault).parentElement).toHaveTextContent("HTTP 503");
    expect(screen.getByText(labels.serviceFault)).toBeVisible();
    expect(screen.getByRole("link",{name:/Reserve a bike/})).toHaveAttribute("href","/library?program=bike&revision=2&step=book");
    expect(combinedStatus("completed",undefined,"blocked")).toBe("blocked");
    expect(combinedStatus("failed",undefined,"passed")).toBe("failed");
  });
});
