import { create } from "@bufbuild/protobuf";
import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ListWorkflowsResponseSchema } from "@vrooli/proto-types/browser-automation-studio/v1/api/service_pb";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import * as client from "@/api/client";
import { renderWithProviders } from "@/test-utils";
import { setLocale } from "@/i18n";
import { workflows } from "./api";
import { browserNode, browserProgram } from "./model";
import labels from "./i18n/en.json";
import type { Job, JobRun, JobSpec } from "./jobs";
import Runs from "./Runs";
import Schedules from "./Schedules";

const runRoute="/runs";
const reviewedSelector="#ready";
const reviewedRoute="/checkout";
const plan: JobSpec = {kind:"goal",name:"Check home",device_id:"phone",goal:"return_home",expected:"com.example.launcher",
  timezone:"America/New_York",expression:"30 2 * * *",limit:2,seconds:15,steps:2,failure:"pause",missed:"skip",approval:"each",spend_micros:0};

function setup(path: string, existing?: JobSpec, busy = false, expired = false) {
  let item: Job | undefined = existing && {id:"local",spec:existing,revision:4,remaining:existing.limit,next_at:0,active:false};
  const actions: {url: string; data: unknown}[] = [];
  const now = Date.now();
  const approval = {id:"one",signature:"ephemeral",expires_at:now+(expired ? -1 : 60_000)};
  const reserve = (job: Job): JobRun => ({id:"one",job_id:job.id,spec:job.spec,revision:job.revision,status:"pending",due_at:now,expires_at:now+1_800_000,result:{}});
  let run: JobRun | undefined = path.startsWith("/runs") && item ? reserve(item) : undefined;
  const workflow = browserProgram("Check checkout",[browserNode("navigate"),browserNode("assert")]);
  const projects = vi.spyOn(workflows,"listWorkflows").mockResolvedValue(create(ListWorkflowsResponseSchema,{
    workflows:[{id:"shared",projectId:"library",name:workflow.name,version:6,flowDefinition:workflow.definition}],
  }));
  function response(url:string,init?:RequestInit) {
    const route = url.replace(/^\/api\/v1\/workbench\//,"");
    const data: unknown = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
    if (init?.method) actions.push({url:route,data});
    if (url === "/api/v1/surfaces") return {surfaces:[{id:"phone",kind:"device",name:"Test phone",driver:"idle",device:{id:"phone"}}]};
    if (route === "programs") return {suites:[{id:"suite",name:"Checkout",version:7,case_ids:["a","b"]}],
      programs:[{id:"browser",name:"Public activity",version:4,kind:"browser",step_count:2},{id:"draft",name:"Observe",version:3,kind:"device",step_count:1,device_id:"phone"}]};
    if (route === "jobs" && init?.method === "PUT") {
      if (!data || typeof data !== "object" || !("spec" in data)) throw new Error("missing spec");
      const spec = data.spec as JobSpec;
      item = {id:"local",spec,revision:1,remaining:spec.limit,next_at:0,active:false};
      return item;
    }
    if (route === "jobs") return {jobs:item ? [item] : [],available:true,can_monitor:true,
      archived:path.includes("schedule=old") ? [{id:"old",workflow_id:"shared",name:"Archived check",expression:"30 9 * * *",timezone:"UTC"}] : []};
    if (route === "jobs/local/monitor-review") return {approval,target:"fixture@isolated",...(item?.spec.kind==="browser"?{steps:[reviewedSelector]}:{cases:["bas/cases/check.json"]}),routes:[reviewedRoute],next_at:now+60000,expires_at:now+7*86400000};
    if (route === "jobs/local/active" && item) {
      item={...item,active:!item.active,revision:item.revision+1};
      return item;
    }
    if (route === "job-runs") return {runs:run ? [run] : []};
    if (route === "jobs/local/request" && item) { run=reserve(item); return run; }
    if (route === "job-runs/one" && run) return run;
    if (route === "job-runs/one/review" && run) {
      if (busy) {busy = false; return {reason:"busy"};}
      if (run.spec.priority) return {approval,cases:["bas/cases/library.json","bas/cases/runs.json"],
        priority:{digest:"sha256:fixture",routes:["/library","/runs"],target:"fixture"}};
      return {approval,steps:["return_home","com.example.launcher"]};
    }
    if (route === "job-runs/one/decide" && run && data && typeof data === "object" && "decision" in data) {
      run = data.decision === "decline" ? {...run,status:"skipped",result:{reason:"declined"}} :
        {...run,status:"passed",result:{execution_id:"owner-run",attempts:1,verified:true}};
      if (run.spec.priority && "priority" in data && (data.priority as {method:string}).method === "recommend") {
        run.result = {...run.result,planner:{digest:"sha256:fixture",execution_id:"planning-1",charge_micros:348,reason:"status"},cases:["bas/cases/runs.json"]};
      }
      return run;
    }
    throw new Error("Unexpected fixture request " + route);
  }
  const request = vi.spyOn(client,"request").mockImplementation((url,init) => Promise.resolve(response(url,init)));
  const future = {v7_startTransition:true,v7_relativeSplatPath:true};
  renderWithProviders(<MemoryRouter initialEntries={[path]} future={future}>
    <Routes><Route path="/schedules" element={<Schedules/>}/><Route path="/runs" element={<Runs/>}/></Routes>
  </MemoryRouter>, {withoutRouter:true});
  return {user:userEvent.setup(),actions,approval,restore:()=>{request.mockRestore(); projects.mockRestore();}};
}
const button = (name:string) => screen.findByRole("button",{name});
describe("owner-reviewed schedules", () => {
  let dispose: (() => void) | undefined;
  beforeEach(async()=>{await setLocale("en");});
  afterEach(()=>{cleanup(); dispose?.(); dispose=undefined;});
  it("keeps one short action paused, even when the calendar is available",async()=>{
    const fixture = setup("/schedules?new=1&type=action"); dispose=fixture.restore;
    const {user,actions} = fixture;
    const save = await button(labels.createPaused);
    expect(save).toBeDisabled();
    await screen.findByRole("option",{name:/Test phone/});
    await user.selectOptions(await screen.findByLabelText(labels.device),"phone");
    await user.selectOptions(screen.getByLabelText(labels.singleAction),"home");
    await user.selectOptions(screen.getByLabelText(labels.onFailure),"continue");
    await user.click(save);
    await button(labels.reviewOnce);
    expect(actions).toEqual([{url:"jobs",data:{spec:expect.objectContaining({
      kind:"action",action:"home",steps:1,device_id:"phone",failure:"continue",approval:"each",spend_micros:0,
    })}}]);
    await user.click(await button(labels.startReviews + " · " + labels.goHome));
    const modal = within(await screen.findByRole("dialog"));
    expect(modal.getByRole("button",{name:labels.startReviews})).toBeDisabled();
    expect(actions).toHaveLength(1);
  });

  it.each([["browser","browser",4],["suite","suite",7],["device","draft",3]])("pins a saved %s and saves only its own settings",async(kind,id,version)=>{
    const fixture = setup("/schedules?new=1&type="+kind+"&asset="+id); dispose=fixture.restore;
    await waitFor(()=>expect(screen.getByRole("button",{name:labels.createPaused})).toBeEnabled());
    await fixture.user.click(await button(labels.createPaused));
    await button(labels.reviewOnce);
    expect(fixture.actions).toEqual([{url:"jobs",data:{spec:expect.objectContaining({kind,asset_id:id,version,approval:"each"})}}]);
    expect(fixture.actions[0]?.data).not.toHaveProperty("spec.goal");
    if (kind !== "device") expect(fixture.actions[0]?.data).not.toHaveProperty("spec.device_id");
  });

  it("keeps old browser schedules inert and starts a new pinned project review without any stored inputs",async()=>{
    const fixture=setup("/schedules?schedule=old"); dispose=fixture.restore;
    const {user,actions}=fixture;
    await user.click(await screen.findByRole("link",{name:labels.reviewAsNew}));
    expect(await screen.findByText(labels.archivePolicy)).toBeVisible();
    expect(await screen.findByLabelText(labels.approvalPolicy)).toHaveValue("each");
    expect(actions).toHaveLength(0);
    await waitFor(()=>expect(screen.getByRole("button",{name:labels.createPaused})).toBeEnabled());
    await user.click(await button(labels.createPaused));
    await button(labels.reviewOnce);
    expect(actions).toEqual([{url:"jobs",data:{spec:expect.objectContaining({
      kind:"browser",source:"project",name:"Archived check",asset_id:"shared",version:6,expression:"30 9 * * *",timezone:"UTC",approval:"each",
    })}}]);
    expect(actions[0]?.data).not.toHaveProperty("spec.parameters");
  });

  it("shows the exact browser visibility targets before allowing unattended checks",async()=>{
    const fixture=setup("/schedules?new=1&type=browser&asset=browser"); dispose=fixture.restore;
    const {user,actions}=fixture;
    await user.selectOptions(await screen.findByLabelText(labels.approvalPolicy),"local_observer");
    await user.click(await button(labels.createPaused));
    await user.click(await button(labels.allowMonitor+" · Public activity"));
    const modal=within(await screen.findByRole("dialog"));
    expect(await modal.findByText(reviewedSelector)).toBeVisible();
    expect(modal.getByText(reviewedRoute)).toBeVisible();
    expect(modal.getByRole("button",{name:labels.allowMonitor})).toBeDisabled();
    expect(actions.map(a=>a.url)).toEqual(["jobs","jobs/local/monitor-review"]);
  });

  it("keeps priorities human-reviewed even after editing a monitor", async () => {
    const fixture = setup("/schedules?new=1&type=suite&asset=suite"); dispose=fixture.restore;
    const {user,actions}=fixture;
    const approval = await screen.findByRole("combobox",{name:labels.approvalPolicy});
    await user.selectOptions(approval,"local_observer");
    await user.selectOptions(screen.getByRole("combobox",{name:labels.releaseGoal}),"troubleshooting");
    expect(approval).toHaveValue("each");
    expect(approval).toBeDisabled();
    expect(screen.getByText(labels.priorityCost)).toBeVisible();
    await user.click(await button(labels.createPaused));
    await button(labels.reviewOnce);
    expect(actions).toEqual([{url:"jobs",data:{spec:expect.objectContaining({priority:"troubleshooting",spend_micros:50000,approval:"each",asset_id:"suite"})}}]);
  });
  it.each(["all","recommend"])("resets consent before any metered prioritization and can choose %s",async method=>{
    const spec: JobSpec={kind:"suite",asset_id:"suite",version:7,name:"Local release",timezone:"UTC",expression:"30 2 * * *",
      limit:2,seconds:90,steps:2,failure:"pause",missed:"skip",approval:"each",spend_micros:50000,priority:"troubleshooting"};
    const fixture=setup("/runs?job=one",spec); dispose=fixture.restore;
    const {user,actions,approval}=fixture;
    await user.click(await button(labels.checkAvailability));
    expect(await screen.findByText(runRoute)).toBeVisible();
    expect(screen.getByRole("radio",{name:new RegExp(labels.localOnly.replace("$","\\$"))})).toBeChecked();
    await user.click(screen.getByRole("checkbox",{name:labels.confirm}));
    if (method==="recommend") {
      await user.click(screen.getByRole("radio",{name:new RegExp(labels.onePriority)}));
      expect(await button(labels.approveMetered)).toBeDisabled();
      await user.click(screen.getByRole("checkbox",{name:labels.confirmMetered}));
    }
    expect(actions).toHaveLength(1);
    await user.click(await button(method==="all" ? labels.localOnly : labels.approveMetered));
    await waitFor(()=>expect(actions).toHaveLength(2));
    expect(actions[1]?.data).toEqual({approval,decision:"approve",skill_available:false,priority:{method,digest:"sha256:fixture",cancel_at_micros: method==="recommend"?50000:0}});
    if(method==="recommend"){
      expect(await screen.findByText(labels.priorityStatus)).toBeVisible();
      expect(await screen.findByText(/0\.000348/)).toBeVisible();
    }
  });

  it("previews the exact anonymous route and requires a second decision after saving paused",async()=>{
    const fixture=setup("/schedules?new=1&type=suite&asset=suite&version=7"); dispose=fixture.restore;
    const {user,actions,approval}=fixture;
    await user.selectOptions(await screen.findByRole("combobox",{name:labels.approvalPolicy}),"local_observer");
    await user.selectOptions(await screen.findByRole("combobox",{name:labels.allowFor}),"7");
    await user.click(await button(labels.createPaused));
    await user.click(await button(labels.allowMonitor+" · Checkout"));
    expect(await screen.findByText(reviewedRoute)).toBeVisible();
    const allow=await button(labels.allowMonitor);
    expect(allow).toBeDisabled();
    expect(actions).toEqual([
      {url:"jobs",data:{spec:expect.objectContaining({kind:"suite",approval:"local_observer",approval_days:7,spend_micros:0})}},
      {url:"jobs/local/monitor-review",data:{revision:1}},
    ]);
    await user.click(screen.getByLabelText(labels.confirmMonitor));
    await user.click(allow);
    await button(labels.pause+" · Checkout");
    expect(actions[2]).toEqual({url:"jobs/local/active",data:{active:true,confirmed:true,revision:1,approval}});
    expect(screen.queryByRole("button",{name:labels.reviewOnce})).toBeNull();
  });
  it("requires an explicit choice when the linked source moved",async()=>{
    const fixture=setup("/schedules?new=1&type=suite&asset=suite&version=6"); dispose=fixture.restore;
    expect(await screen.findByText(labels.jobSourceChanged)).toBeVisible();
    expect(await button(labels.createPaused)).toBeDisabled();
    await fixture.user.click(await button(labels.useCurrentVersion));
    expect(await button(labels.createPaused)).toBeEnabled();
    expect(fixture.actions).toHaveLength(0);
  });

  it("reserves without dispatch, recovers a busy target and gates a single local goal on two decisions", async()=>{
    const fixture = setup("/schedules",plan,true); dispose=fixture.restore;
    const {user, actions,approval} = fixture;
    await user.click(await button(labels.reviewOnce));
    expect(actions).toHaveLength(0);
    await user.click(within(await screen.findByRole("dialog")).getByRole("button",{name:labels.reviewOnce}));
    await user.click(await button(labels.checkAvailability));
    expect(await screen.findByText(labels.jobBusy)).toBeVisible();
    expect(screen.queryByRole("button",{name:labels.approveOne})).not.toBeInTheDocument();
    await user.click(await button(labels.checkAvailability));
    const approve = await button(labels.approveOne);
    await user.click(screen.getByLabelText(labels.confirm));
    expect(approve).toBeDisabled();
    await user.click(screen.getByLabelText(labels.skillAvailable));
    await user.click(approve);
    expect(await screen.findByText(labels.goalVerified)).toBeVisible();
    expect(actions).toEqual([
      {url:"jobs/local/request",data:{revision:4}},
      {url:"job-runs/one/review",data:{}}, {url:"job-runs/one/review",data:{}},
      {url:"job-runs/one/decide",data:{decision:"approve",approval,skill_available:true}},
    ]);
  });

  it("requires an expected launcher and saves zero spend for direct goals",async()=>{
    const fixture=setup("/schedules?new=1&type=goal");dispose=fixture.restore;
    const {user,actions}=fixture;
    await screen.findByRole("option",{name:/Test phone/});
    await user.selectOptions(await screen.findByLabelText(labels.device),"phone");
    const save=await button(labels.createPaused);
    expect(save).toBeDisabled();
    await user.type(screen.getByLabelText(labels.foregroundPackage),"com.example.home");
    await user.click(save);
    await button(labels.reviewOnce);
    expect(actions).toEqual([{url:"jobs",data:{spec:expect.objectContaining({
      goal:"return_home",expected:"com.example.home",approval:"each",steps:2,spend_micros:0,
    })}}]);
  });

  it("does not submit a stale approval and lets the operator decline instead",async()=>{
    const fixture=setup("/runs?job=one",plan,false,true); dispose=fixture.restore;
    await fixture.user.click(await button(labels.checkAvailability));
    expect(await screen.findByText(labels.checkExpired)).toBeVisible();
    expect(screen.queryByRole("button",{name:labels.approveOne})).not.toBeInTheDocument();
    await fixture.user.click(await button(labels.decline));
    expect(await screen.findByText(labels.jobDeclined)).toBeVisible();
    expect(fixture.actions[fixture.actions.length - 1]).toEqual({url:"job-runs/one/decide",data:{decision:"decline"}});
  });
});
