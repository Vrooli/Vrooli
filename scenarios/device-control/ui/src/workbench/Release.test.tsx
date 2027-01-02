import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import * as client from "@/api/client";
import { setLocale } from "@/i18n";
import { renderWithProviders } from "@/test-utils";
import labels from "./i18n/en.json";
import { browserNode, browserProgram, deviceProgram, deviceStep, gesturePixels } from "./model";
import { fromDeviceRecording } from "./recording";
import { handoffLabel, newRelease, orderOf, pairPath, repairDraft, sameInstructions, type Release, type ReleaseReview } from "./releases";
import { ReleaseLaunch } from "./ReleaseLaunch";
import { PointingModel } from "./PointingModel";

function fixture({expired=false, refused=false}={}) {
  const input=browserNode("input","input");
  if(input.action?.params.case==="input")input.action.params.value.selector="#test";
  const page=browserNode("navigate","open");
  if(page.action?.params.case==="navigate")page.action.params.value.url="http://localhost:4321/test";
  const web={...browserProgram("Checkout",[page,input]),version:2};
  const phone={...deviceProgram("Confirm",[deviceStep("text","note")]),version:4,device_id:"captured"};
  const check:Release={...newRelease(new URLSearchParams()),id:"pair",name:"Checkout and confirm",
    version:3,browser:{id:web.id,version:2},device:{id:phone.id,version:4},device_first:true};
  const review:ReleaseReview={approval:{expires_at:Date.now()+(expired?-1000:300000),id:"run",signature:"receipt"},reconcile_previous:true,
    browser_steps:2,device_steps:1,device_seconds:60,scope:"reviewed",check,warnings:[]};
  const sessions=[
    {id:"lab",kind:"device",name:"Lab",availability:"ready",driver:"idle",device:{id:"lab",kind:"physical",strategy_id:"android-adb",transport_kind:"adb"}},
    {id:"guest",kind:"emulator",name:"Guest",availability:"ready",driver:"idle",isolated:true,device:{id:"guest",kind:"emulator",strategy_id:"android-adb",transport_kind:"adb"}},
    {id:"tv",kind:"device",name:"TV",device_class:"tv",device:{id:"tv",kind:"physical",strategy_id:"android-adb",transport_kind:"adb"}},
    {id:"ios",kind:"device",name:"Other",device:{id:"ios",kind:"physical",strategy_id:"ios",transport_kind:"ios-device"}},
    {id:"busy",kind:"device",name:"Busy",availability:"ready",driver:"human",device:{id:"busy",kind:"physical",strategy_id:"android-adb",transport_kind:"adb"}},
    {id:"wrong",kind:"device",name:"Foreign",device:{id:"lab",kind:"physical",strategy_id:"android-adb",transport_kind:"adb"}},
  ];
  const events:Array<{path:string;data:unknown}>=[];
  vi.spyOn(client,"request").mockImplementation((path,init)=>{
    if(path==="/api/v1/surfaces")return Promise.resolve({surfaces:sessions});
    if(typeof init?.body!=="string")throw new Error("Unexpected read");
    events.push({path,data:JSON.parse(init.body)});
    if(path.endsWith("/review")){
      if(refused)throw new client.DeviceControlApiError("release_capability","untrusted diagnostic",409);
      return Promise.resolve(review);
    }
    if(path.endsWith("/run"))return Promise.resolve({id:"run",status:"passed"});
    throw new Error("Unexpected action");
  });
  const router:{location?:ReturnType<typeof useLocation>}={};
  function Location(){
    router.location=useLocation();
    return null;
  }
  const {queryClient}=renderWithProviders(<MemoryRouter initialEntries={["/library"]} future={{v7_relativeSplatPath:true,v7_startTransition:true}}>
    <Location/>
    <Routes>
      <Route path="/library" element={<ReleaseLaunch web={web} phone={phone} check={check} previous="first"/>}/>
      <Route path="/runs" element={<span/>}/>
    </Routes>
  </MemoryRouter>,{withoutRouter:true});
  const user=userEvent.setup();
  const button=()=>screen.getByRole("button",{name:labels.reviewRelease});
  const select=async(id:string)=>{
    await screen.findByRole("option",{name:/Lab/});
    const selector=screen.getByRole("combobox",{name:labels.releaseTarget});
    await user.selectOptions(selector,id);
  };
  const prepare=async(id:string)=>{
    await select(id);
    const fields=screen.getAllByRole("textbox");
    expect(fields).toHaveLength(2);
    expect(fields[0]).toHaveAccessibleName(/Device.*value/);
    await user.type(screen.getByRole("textbox",{name:/Device.*value/}),"phone-only");
    expect(button()).toBeDisabled();
    await user.type(screen.getByRole("textbox",{name:/Browser.*value/}),"web-only");
  };
  return {router,user,queryClient,events,button,prepare,select};
}

describe("reviewed release checks",()=>{
  beforeEach(async()=>{await setLocale("en");});
  afterEach(()=>{cleanup();vi.restoreAllMocks();});
  it("uses actual device pixel bounds for gesture reviews",()=>{
    const swipe=deviceStep("swipe");
    Object.assign(swipe.arguments,{width:320,height:640,start_x:0.503,start_y:0.75,end_x:1,end_y:0.25});
    expect(gesturePixels(swipe)).toBe("160, 480 → 319, 160");
    swipe.arguments.end_y=1.2;
    expect(gesturePixels(swipe)).toBeUndefined();
  });
  it("pins an older revision from a saved phone recording without preselecting its source device",()=>{
    const at="2026-12-01T00:00:00Z";
    const revision={...fromDeviceRecording({id:"rec",surface_id:"old",device_id:"old",kind:"device",state:"stopped",started_at:at,
      events:[{at,seq:1,action:"swipe",x:160,y:480,x2:160,y2:160,width:320,height:640,duration_ms:250}]}),version:2};
    const params=new URL(pairPath(revision),"https://localhost/").searchParams;
    const check=newRelease(params);
    expect(orderOf(check)).toEqual(["device","browser"]);
    expect(check.device).toEqual({id:revision.id,version:2});
    expect(check).not.toHaveProperty("device_id");
    expect(check).not.toHaveProperty("definition");
    expect(sameInstructions(check,{...check,name:"Other name",version:3})).toBe(true);
    expect(sameInstructions(check,{...check,device_first:false})).toBe(false);
    expect(sameInstructions(check,{...check,device:{...check.device,version:3}})).toBe(false);
    expect(sameInstructions(check,{...check,settings:{}})).toBe(false);
  });
  it("never claims the first program passed if its receipt is no longer verified",()=>{
    expect(handoffLabel("not_evaluated","passed")).toBe("releaseHandoffUnknown");
    expect(handoffLabel("running","pending")).toBe("releaseAwait");
    expect(handoffLabel("passed","failed")).toBe("releaseHandoff");
    expect(handoffLabel("passed","skipped")).toBe("releaseNoHandoff");
    expect(handoffLabel("failed","skipped")).toBe("releaseNoHandoff");
  });
  it("proposes a repaired copy with its original peer without changing the latest check",()=>{
    const original={...newRelease(new URLSearchParams()),id:"pair",name:"Reservation",version:1,
      browser:{id:"web",version:2},device:{id:"android",version:3}};
    const latest={...original,version:2,settings:{},device_first:true,device:{id:"another",version:1}};
    const incoming=new URLSearchParams("browser=repair&rev=1");
    const draft=repairDraft(latest,original,incoming);
    expect(draft).toEqual({...original,version:2,browser:{id:"repair",version:1}});
    expect(latest.device.id).toBe("another");
    expect(repairDraft(latest,{...original,id:"elsewhere"},incoming)).toBeUndefined();
    expect(repairDraft(latest,original,new URLSearchParams("browser=one&device=two&rev=1"))).toBeUndefined();
    expect(repairDraft(latest,original,new URLSearchParams("browser=repair&rev=-1"))).toBeUndefined();
  });
  it("uses one review per explicit target and keeps same-name inputs separate through launch",async()=>{
    const {router,user,queryClient,events,button,prepare,select}=fixture();
    await prepare("busy");
    expect(button()).toBeDisabled();
    expect(screen.queryByRole("option",{name:/TV|Other|Foreign/})).toBeNull();
    expect(screen.queryByRole("checkbox")).toBeNull();
    await select("lab");
    expect(button()).toBeDisabled();
    for (const field of screen.getAllByRole("textbox")) expect(field).toHaveValue("");
    await prepare("lab");
    await user.click(button());
    const dialog=within(await screen.findByRole("dialog"));
    expect(events).toEqual([{path:"/api/v1/workbench/releases/pair/review",data:{
      version:3,device_id:"lab",temporary:false,previous_id:"first",screenshots:false,
      browser_inputs:{value:"web-only"},device_inputs:{value:"phone-only"},
    }}]);
    expect(dialog.queryByText(/phone-only|web-only/)).toBeNull();
    const once=dialog.getByRole("button",{name:labels.releaseOnce});
    expect(once).toBeDisabled();
    await user.click(dialog.getByRole("checkbox",{name:labels.reconcileRelease}));
    expect(once).toBeDisabled();
    await user.click(dialog.getByRole("checkbox",{name:/Lab/}));
    await user.click(once);
    await waitFor(()=>expect(router.location?.search).toBe("?releaseRun=run"));
    expect(events).toHaveLength(2);
    expect(events[1]?.data).toMatchObject({scope:"reviewed",confirmed:true,reconciled:true,phone_confirmed:true,device_id:"lab"});
    expect(JSON.stringify(queryClient.getQueryCache().getAll().map(q=>q.state.data))).not.toMatch(/phone-only|web-only/);
    expect(JSON.stringify(queryClient.getMutationCache().getAll().map(q=>q.state.variables))).not.toMatch(/phone-only|web-only/);
  });
  it("keeps temporary scope separate, rejects expired approvals and does not reuse them on a phone",async()=>{
    const {user,events,button,prepare,select}=fixture({expired:true});
    await prepare("guest");
    await user.click(button());
    const dialog=within(await screen.findByRole("dialog"));
    expect(dialog.getAllByRole("checkbox")).toHaveLength(1);
    await user.click(dialog.getByRole("checkbox"));
    expect(dialog.getByText(labels.releaseReviewAgain)).toBeInTheDocument();
    expect(dialog.getByRole("button",{name:labels.releaseOnce})).toBeDisabled();
    await user.click(dialog.getByRole("button",{name:labels.cancel}));
    await select("lab");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(button()).toBeDisabled();
    for (const field of screen.getAllByRole("textbox")) expect(field).toHaveValue("");
    expect(events).toHaveLength(1);
    expect(events[0]?.data).toMatchObject({temporary:true,device_id:"guest"});
  });
  it("shows local capability guidance without disclosing detail or automatically retrying",async()=>{
    const {user,button,prepare,events}=fixture({refused:true});
    await prepare("lab");
    await user.click(button());
    expect(await screen.findByRole("alert")).toHaveTextContent(labels.releaseCapabilities);
    expect(screen.queryByText(/untrusted diagnostic/)).toBeNull();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(events).toHaveLength(1);
  });
  it("changes only the hypothetical width at fixed distance and exposes it to assistive technology",()=>{
    renderWithProviders(<PointingModel peak={{node_id:"confirm",bits:4,width:20,distance:300}}/>);
    const slider=screen.getByRole("slider",{name:labels.widthSlider});
    expect(slider).toHaveAttribute("aria-valuetext","30 CSS px");
    fireEvent.change(slider,{target:{value:"200"}});
    expect(slider).toHaveAttribute("aria-valuetext","40 CSS px");
    expect(screen.getByText(labels.bits.replace("{{value}}","4"))).toBeInTheDocument();
    expect(screen.getByText(labels.bits.replace("{{value}}","3.09"))).toBeInTheDocument();
    expect(screen.getByText(labels.widthMethod)).toBeInTheDocument();
  });
});

