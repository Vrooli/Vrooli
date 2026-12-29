import { create } from "@bufbuild/protobuf";
import { DiffResultSchema } from "@vrooli/proto-types/image-tools/v1/diff/diff_pb";
import { expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { stepsApi, type Step } from "../api/steps";
import { requireElement } from "../test-utils";
import { i18n } from "../i18n";
import { version, original, user, button, slider, press, show, setupStudio, tap, open, inSheet, more } from "../test-utils/studio";
import * as diff from "../api/diff";
import * as photos from "../photos/data";
import * as evidence from "../api/evidence";
import * as media from "./media";

const db=setupStudio();

it.each([
  ["en",1,"1 version"],
  ["en",3,"3 versions"],
  ["ja",1,"1 バージョン"],
  ["ar",1,"نسخة واحدة"],
  ["ar",2,"نسختان"],
  ["ar",5,"5 نسخ"],
] as const)("describes the phone version menu in %s with %i versions", async (language,count,label)=>{
  await i18n.changeLanguage(language);
  db.picture={...original,versions:Array.from({length:count},(_,i)=>({...version,revision:"v"+String(i+1)}))};
  show("/studio/hill",true);
  const menu=await screen.findByRole("button",{name:/The hill ·/});
  expect(menu).toHaveAccessibleDescription(label);
  expect(menu).toHaveTextContent(label);
});

it("keeps stale results visible and bars sending them until the user chooses",async()=>{
  const stale:Step={id:"one",tool:"inpaint",state:"old",result_ref:"out/old",params:{prompt:"clouds"}};
  db.picture={...original,steps:[stale],status:"stale"};
  const workspace=show();
  expect(await screen.findByText(/out of date/)).toBeVisible();
  expect(button("Send out")).toBeDisabled();
  expect(workspace.sendOut).not.toHaveBeenCalled();
  await press("Leave it");
  await waitFor(()=>expect(db.picture.steps[0]?.use_ref).toBe("out/old"));
});

it("records the owner's chosen result from the large comparison",async()=>{
  const prefer=vi.spyOn(evidence,"preferResult").mockResolvedValue(undefined);
  const results=[{ref:"out/a",job_id:"a",recipe:"recipe1"},{ref:"out/b",job_id:"b",recipe:"recipe2"}];
  db.picture={...original,steps:[{id:"one",tool:"inpaint",state:"good",result_ref:"out/a",results}],status:"completed"};
  show();
  await user.click(await screen.findByRole("button",{name:/^1 · /}));
  await press("See them large");
  const large=requireElement(document.querySelector(".ts-results"),HTMLDivElement);
  await user.click(within(large).getByRole("button",{name:"Take 2"}));
  expect(prefer).toHaveBeenCalledWith("b");
  await waitFor(()=>expect(db.picture.steps[0]?.use_ref).toBe("out/b"));
});

it("keeps a covered result and every preview hidden until the owner asks",async()=>{
  db.picture={...original,status:"completed",cover:true,result_ref:"out/c",
    steps:[{id:"m",tool:"text_to_image",result_ref:"out/c",cover:true}]};
  show();
  const reveal=await screen.findByRole("button",{name:"Show this photo"});
  expect(document.querySelector("img")).toBeNull();
  await user.click(reveal);
  expect(button("Tap a thing")).toBeVisible();
});

it("keeps a covered reference hidden on a new picture without a result",async()=>{
  db.picture={...original,kind:"draft",photo_id:undefined,input_cover:true,
    steps:[{id:"m",tool:"pose_generate",input_ref:"out/pose",reference_ref:"out/ref"}]};
  show("/studio/new?picture=p");
  const reveal=await screen.findByRole("button",{name:"Show this photo"});
  expect(document.querySelector("img")).toBeNull();
  await user.click(reveal);
  expect(document.querySelector("img.ts-pin")).toBeVisible();
});

it("opens two versions and compares their pixel map with the same selected pair",async()=>{
  const compare=vi.spyOn(diff,"compare").mockResolvedValue(create(DiffResultSchema,{
    heatmapRef:"out/map",dimensionsMatch:true,totalPixels:20n,changedPixels:5n,changedFraction:.25,ssim:.92}));
  const bytes=vi.spyOn(media,"mediaBytes").mockResolvedValue(new Blob(["image"]));
  db.picture={...original,steps:[{id:"s",tool:"crop",result_ref:"out/current"}],status:"completed",result_ref:"out/current",
    versions:[{...version,result_ref:"out/old"},{...version,revision:"v2",result_ref:"out/current"}]};
  show("/studio/hill",false,{expert:true});
  await open(/The hill · Versions/);
  inSheet("Compare two");
  const a=screen.getByRole("combobox",{name:"Compare 1"}),b=screen.getByRole("combobox",{name:"Compare 2"});
  fireEvent.change(a,{target:{value:"out/old"}});
  fireEvent.change(b,{target:{value:"library:hill"}});
  tap("Next pair");
  expect(a).toHaveValue("library:hill");
  expect(b).toHaveValue("out/old");
  tap("Heat map");
  expect(await screen.findByText(/5 \/ 20 px/)).toHaveTextContent("25.00%");
  expect(bytes).toHaveBeenCalledWith(expect.stringMatching(/old$/));
  expect(compare).toHaveBeenCalledWith(expect.objectContaining({includeHeatmap:true}));
  tap("Close");
  more("Versions");inSheet("Copy this version");
  more("Versions");inSheet(/Version 1/);
  await waitFor(()=>expect(stepsApi.restore).toHaveBeenCalledWith("p","v1",expect.any(String)));
  more("Versions");inSheet("Start fresh");
  expect(await screen.findByText(/Every change becomes/)).toBeVisible();
});

it("offers an exact export source, optional expert labels and a return to Photos",async()=>{
  db.picture={...original,steps:[{id:"s",tool:"crop",result_ref:"out/p"}],result_ref:"out/p",status:"completed"};
  const workspace=show();
  await open("Send out");
  await waitFor(()=>expect(workspace.sendOut).toHaveBeenCalledWith(expect.objectContaining({width:1200,height:800,name:"The hill",ref:"out/p"})));
  more("Expert names");
  expect(workspace.setExpert).toHaveBeenCalledWith(true);
  inSheet("Close");
  more("Send out");
  await waitFor(()=>expect(workspace.sendOut).toHaveBeenCalledTimes(2));
  tap("Back");
  expect(await screen.findByText(/^\/photo\/hill$/)).toBeVisible();
});

it("keeps the changed slider and blocks leaving or export until a failed save can be retried",async()=>{
  const update=vi.mocked(stepsApi.update);
  for(let i=0;i<3;i++)update.mockRejectedValueOnce(new Error("Network timeout"));
  const workspace=show();
  await open("Light");
  fireEvent.change(slider("Brightness"),{target:{value:32}});
  expect(await screen.findByRole("alert")).toHaveTextContent("Check the connection");
  tap("Send out");
  await waitFor(()=>expect(workspace.notify).toHaveBeenCalledTimes(1));
  expect(workspace.sendOut).not.toHaveBeenCalled();
  tap("Done");
  await waitFor(()=>expect(workspace.notify).toHaveBeenCalledTimes(2));
  expect(slider("Brightness")).toHaveValue("32");
  tap("Try again");
  await waitFor(()=>expect(db.picture.status).toBe("completed"));
  expect(db.picture.steps[0]?.params?.brightness).toBe(32);
  tap("Done");
  await screen.findByText(/^\/$/);
  const undo:unknown=workspace.notify.mock.calls.at(-1)?.[1];
  if(typeof undo==="function")undo();
  await waitFor(()=>expect(stepsApi.restore).toHaveBeenCalledWith("p","v1",expect.any(String)));
});

it.each([
  ["reviewer_unavailable: capacity admission deny: insufficient cpu","This computer","computer is busy","/computer"],
  ["reviewer_unavailable","Manage models","safety checker", "/toolkit?tab=models"],
  ["ai: selected model is not installed","Manage models","Open Models", "/toolkit?tab=models"],
  ["spend_limit","Spending","spending limit", "/computer#spending"],
  ["GPU out of memory","This computer","more memory", "/computer"],
  ["forbidden","Review in Activity","not allowed", "/activity"],
  ["review blocked","Review in Activity","cannot be released", "/activity"],
] as const)("shows a safe recovery path for %s without sending the original",async(error,action,message,path)=>{
  db.picture={...original,steps:[{id:"a",tool:"crop"}],status:"failed",error};
  const workspace=show();
  expect(await screen.findByRole("alert")).toHaveTextContent(message);
  if(error.includes("capacity admission deny")) {
    expect(button("Try again")).toBeEnabled();
    expect(screen.queryByRole("button",{name:"Manage models"})).toBeNull();
  } else if(!["reviewer_unavailable","GPU out of memory"].includes(error)) {
    expect(screen.queryByRole("button",{name:"Try again"})).toBeNull();
  }
  tap("Send out");
  await waitFor(()=>expect(workspace.notify).toHaveBeenCalledWith("Finish the steps before sending out."));
  expect(workspace.sendOut).not.toHaveBeenCalled();
  tap(action);
  await screen.findByText(path);
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it.each([
  ["ai: selected model is not installed: checker (needed for safety review)", "safety checker", "Manage models"],
  ["capacity: disk reservation denied: filesystem dev:29", "not enough space", "This computer"],
] as const)("retries the same saved revision after resolving %s", async(error,message,action)=>{
  db.picture={...original,steps:[{id:"a",tool:"crop"}],status:"failed",error};
  vi.mocked(stepsApi.render).mockResolvedValue({...db.picture,status:"completed",error:undefined,result_ref:"out/fixed"});
  show();
  const warning=await screen.findByRole("alert");
  expect(warning).toHaveTextContent(message);
  expect(within(warning).getByRole("button",{name:action})).toBeVisible();
  expect(stepsApi.render).not.toHaveBeenCalled();
  tap("Try again");
  await waitFor(()=>expect(screen.queryByRole("alert")).toBeNull());
  expect(stepsApi.render).toHaveBeenCalledTimes(1);
  expect(stepsApi.render).toHaveBeenCalledWith("p","v1",false);
});

it("reopens after an asset read error then retries a failed quick render in place",async()=>{
  vi.mocked(photos.getPhoto).mockRejectedValueOnce(new Error("Photo is offline"));
  db.picture={...original,steps:[{id:"a",tool:"crop"}],status:"failed",error:"no space left"};
  vi.mocked(stepsApi.render).mockResolvedValue({...db.picture,status:"completed",error:undefined,result_ref:"out/fixed"});
  show();
  expect(await screen.findByRole("alert")).toHaveTextContent("Photo is offline");
  tap("Try again");
  await screen.findByText(/not enough space/);
  tap("Try again");
  await waitFor(()=>expect(screen.queryByRole("alert")).toBeNull());
  expect(stepsApi.render).toHaveBeenCalledWith("p","v1",false);
});

it("leaves the display covered for guests and exits without exposing any images",async()=>{
  db.picture={...original,cover:true,result_ref:"out/c",versions:[{...version,cover:true,result_ref:"out/c"}]};
  show("/studio/hill",false,{guest:true});
  await screen.findByText(/Unavailable/);
  expect(screen.queryByRole("button",{name:"Show this photo"})).toBeNull();
  expect(document.querySelector("img")).toBeNull();
  tap("Back");
  await screen.findByText(/^\/$/);
});

it("reviews stale takes before making a fresh one and keeps the preferred result after a rating failure",async()=>{
  vi.spyOn(evidence,"preferResult").mockRejectedValue(new Error("Offline"));
  const results=[{ref:"out/one",recipe:"a",job_id:"a"},{ref:"out/two",recipe:"b",job_id:"b"}];
  db.picture={...original,status:"stale",steps:[{id:"cloud",tool:"inpaint",state:"old",result_ref:"out/one",results}]};
  vi.mocked(stepsApi.render).mockResolvedValue({...db.picture,status:"completed",steps:db.picture.steps.map(s=>({...s,state:"good"}))});
  const workspace=show();
  await open(/^1 · /);
  tap("See them large");
  const closeLarge=()=>fireEvent.click(within(requireElement(document.querySelector(".ts-stage"),HTMLElement)).getByRole("button",{name:"Close"}));
  closeLarge();
  tap("See them large");
  fireEvent.click(within(requireElement(document.querySelector(".ts-stage"),HTMLElement)).getByRole("button",{name:"Compare two"}));
  expect(slider("Compare")).toBeVisible();
  fireEvent.click(within(requireElement(document.querySelector(".ts-compare"),HTMLElement)).getByRole("button",{name:"Close"}));
  tap("Compare two");
  fireEvent.click(within(requireElement(document.querySelector(".ts-compare"),HTMLElement)).getByRole("button",{name:"Close"}));
  tap("Make again");
  await waitFor(()=>expect(stepsApi.render).toHaveBeenCalledWith("p","v1",true));
  tap("Take 2");
  await waitFor(()=>expect(workspace.notify).toHaveBeenCalledWith("Could not record the rating."));
  await waitFor(()=>expect(db.picture.steps[0]?.use_ref).toBe("out/two"));
});

it("follows a pending slow render by revision, and leaves it running in Activity",async()=>{
  db.picture={...original,status:"running",steps:[{id:"make",tool:"inpaint",slow:true,state:"waiting"}]};
  show();
  await open("Working…");
  await screen.findByText(/^\/activity$/);
  expect(stepsApi.load).toHaveBeenCalledWith("p","v1");
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it.each([
  [{state:"queued",progress:0},"Waiting to start"],
  [{state:"queued",progress:0,retrying:true,capacity_wait:true},"Waiting for memory to try again"],
  [{state:"queued",progress:0,capacity_wait:true},"Waiting for capacity"],
  [{state:"admitting",progress:0,capacity_wait:true},"Waiting for capacity"],
  [{state:"queued",progress:0,start_after:"bad timestamp"},"Paused"],
  [{state:"queued",progress:0,start_after:"paused"},"Paused"],
  [{state:"queued",progress:0,start_after:"2999-01-01T00:00:00Z"},"Scheduled"],
  [{state:"admitting",progress:0},"Getting ready…"],
  [{state:"canceling",progress:0},"Stopping…"],
  [{state:"running",progress:42},"Working… 42%"],
] as const)("shows the current job and opens its controls without submitting a second render",async(active_job,label)=>{
  db.picture={...original,status:"running",active_job,steps:[{id:"stills",tool:"video_stills",slow:false,state:"waiting"}]};
  show();
  await open(label);
  await screen.findByText(/^\/activity$/);
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("shows the generation layer and elapsed time even while the percentage stays fixed",async()=>{
  const stage="Encoding prompt · layer 1 of 36";
  const now=vi.spyOn(Date,"now").mockReturnValue(Date.parse("2026-01-01T00:01:05Z"));
  try {
    db.picture={...original,status:"running",active_job:{id:"job",state:"running",progress:20,stage,started_at:"2026-01-01T00:00:00Z"}};
    show();
    expect(await screen.findByText(stage)).toBeVisible();
    expect(screen.getByRole("timer")).toHaveTextContent("1:05");
    now.mockReturnValue(Date.parse("2026-01-01T00:01:06Z"));
    await waitFor(()=>expect(screen.getByRole("timer")).toHaveTextContent("1:06"),{timeout:2500});
  } finally {
    now.mockRestore();
  }
});

it("offers comparison and a direct phone export after a one-result repair",async()=>{
  db.picture={...original,status:"completed",result_ref:"out/fixed",steps:[
    {id:"fix",tool:"deblur",state:"good",result_ref:"out/fixed",results:[{ref:"out/fixed",recipe:"fix"}]}]};
  const workspace=show("/studio/hill?picture=p&step=fix",true);
  await open("Compare");
  expect(document.querySelector(".ts-compare")).toBeVisible();
  tap("Keep working");
  expect(screen.queryByRole("button",{name:"Make more"})).toBeNull();
  tap("Send out");
  await waitFor(()=>expect(workspace.sendOut).toHaveBeenCalledWith(expect.objectContaining({ref:"out/fixed"})));
});

it("drops a delayed export when the editor closes",async()=>{
  const workspace=show();
  await screen.findByRole("button",{name:"Send out"});
  await waitFor(()=>expect(media.loadImage).toHaveBeenCalled());
  let release!:(image:HTMLImageElement)=>void;
  vi.mocked(media.loadImage).mockImplementationOnce(()=>new Promise(resolve=>{release=resolve;}));
  tap("Send out");
  expect(await screen.findByRole("button",{name:"Preparing files…"})).toBeDisabled();
  await waitFor(()=>expect(release).toBeDefined());
  tap("Done");
  await screen.findByText(/^\/$/);
  release(new Image(1200,800));
  await Promise.resolve();
  expect(workspace.sendOut).not.toHaveBeenCalled();
});

it("explains capacity waits on quick edits without inventing a cancellable job", async()=>{
  db.picture={...original,status:"running",review_stage:"Waiting for capacity to check the picture",
    steps:[{id:"title",tool:"overlay",params:{text:"Coast"}}]};
  show();
  expect(await screen.findByRole("button",{name:/Waiting for capacity to check/})).toBeVisible();
  expect(screen.queryByRole("button",{name:"Cancel job"})).toBeNull();
});

it("explains the last measured refusal while the scheduler rechecks it",async()=>{
  await i18n.changeLanguage("en");
  db.picture={...original,status:"running",active_job:{state:"admitting",progress:0,capacity_wait:true,
    waiting_since:new Date(Date.now()-65000).toISOString(),
    shortfall:{pool:"vram",available:1024**3,requested:3.5*1024**3}},
    steps:[{id:"step",tool:"deblur",state:"waiting"}]};
  show();
  expect(await screen.findByText(/GPU memory · 1 of 3.5 GiB · Retrying automatically/)).toBeVisible();
  expect(screen.getByRole("timer")).toHaveTextContent(/^1:0/);
  expect(stepsApi.render).not.toHaveBeenCalled();
});
