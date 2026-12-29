import { expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { makeApiError } from "../api/client";
import { stepsApi, type Picture } from "../api/steps";
import { original, photo, user, button, slider, press, show, setupStudio, tap, open, sheet, inSheet } from "../test-utils/studio";

const db=setupStudio();

it("selects nothing for a batch, even when editing an existing picture",async()=>{
  db.picture={...original,steps:[{id:"one",tool:"adjust",params:{brightness:7}}]};
  show();
  await user.click(await screen.findByRole("button",{name:"More"}));
  await press("Do this to more");
  expect(await screen.findByRole("button",{name:"Try 3 first"})).toBeDisabled();
  await user.click(await screen.findByRole("button",{name:"Second"}));
  expect(button("Apply")).toBeEnabled();
  await press("None");
  expect(button("Try 3 first")).toBeDisabled();
});

it("explains desktop batch access before choosing or changing other photos",async()=>{
  db.picture={...original,steps:[{id:"one",tool:"adjust",params:{brightness:7}}]};
  vi.stubGlobal("fetch",vi.fn().mockRejectedValueOnce(new Error("Offline"))
    .mockResolvedValueOnce(Response.json({enabled:true,batch:false,status:"free"})));
  const run=vi.spyOn(stepsApi,"batch");
  show();
  await user.click(await screen.findByRole("button",{name:"More"}));
  await press("Do this to more");
  await open("Check again");
  expect(await screen.findByRole("button",{name:"Choose license file"})).toBeVisible();
  expect(sheet().queryByRole("link")).toBeNull();
  expect(screen.queryByRole("button",{name:"Try 3 first"})).toBeNull();
  inSheet("Keep editing this photo for free");
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(button("More")).toBeVisible();
  expect(db.picture.steps[0]?.params?.brightness).toBe(7);
  expect(run).not.toHaveBeenCalled();
});

it("keeps the edit open through pricing, cancellation and in-place receipt verification",async()=>{
  db.picture={...original,steps:[{id:"one",tool:"adjust",params:{brightness:7}}]};
  const request=vi.fn()
    .mockResolvedValueOnce(Response.json({enabled:true,batch:false,status:"free",shop_origin:"https://shop.test"}))
    .mockResolvedValueOnce(Response.json({price_id:"price_home",amount_cents:2345,currency:"USD",test:false}))
    .mockResolvedValueOnce(Response.json({enabled:true,batch:true,status:"active",shop_origin:"https://shop.test"}))
    .mockResolvedValue(Response.json({assets:[]}));
  vi.stubGlobal("fetch",request);
  const run=vi.spyOn(stepsApi,"batch");
  show();
  await open("More");
  inSheet("Do this to more");
  const check=await screen.findByRole("button",{name:"Check price online"});
  expect(request).toHaveBeenCalledTimes(1);
  fireEvent.click(check);
  const link=await screen.findByRole("link",{name:/Review purchase/});
  expect(link).toHaveAttribute("target","_blank");
  expect(link).toHaveAttribute("rel","noopener noreferrer");
  expect(link).toHaveAttribute("href","https://shop.test/checkout?price_id=price_home&household_app=image-tools&feature=batch");
  expect(sheet().getByText(/23.45/)).toBeVisible();
  link.addEventListener("click",ev=>ev.preventDefault());
  fireEvent.click(link);
  expect(sheet().queryByRole("link",{name:/Review purchase/})).toBeNull();
  expect(sheet().getByRole("link",{name:/Find my license/})).toHaveAttribute("href","https://shop.test/account?household=image-tools");
  inSheet("Back to options");
  expect(sheet().getByRole("link",{name:/Review purchase/})).toBeVisible();
  const file=new File(["signed"],"purchase.vrooli-license");
  Object.defineProperty(file,"text",{value:()=>Promise.resolve("signed")});
  const picker=document.querySelector('input[type="file"][accept=".vrooli-license"]');
  if(!picker) throw new Error("File picker missing");
  fireEvent.change(picker,{target:{files:[file]}});
  expect(await screen.findByRole("button",{name:"Try 3 first"})).toBeDisabled();
  expect(db.picture.steps[0]?.params?.brightness).toBe(7);
  expect(run).not.toHaveBeenCalled();
});

const evening:Picture={...original,id:"tool",kind:"tool",title:"Evening",asks:["level/brightness"],
  steps:[{id:"level",tool:"adjust",params:{brightness:7,contrast:11}}]};
it("applies a saved tool to a chosen photo with only the controls it asks for",async()=>{
  const list=vi.spyOn(stepsApi,"list").mockImplementation(filters=>Promise.resolve(filters?.kind==="tool"?[evening,{...evening,title:"Bundled",builtin:true}]:[db.picture]));
  vi.mocked(stepsApi.load).mockResolvedValue(evening);
  show("/make");
  await open(/Evening/);
  expect(screen.queryByRole("button",{name:/Bundled/})).toBeNull();
  await open("Second");
  await screen.findByRole("dialog",{name:"Evening"});
  expect(sheet().queryByRole("slider",{name:"Contrast"})).toBeNull();
  fireEvent.change(slider("Brightness"),{target:{value:31}});
  inSheet("Add these steps");
  await waitFor(()=>expect(db.picture.steps[0]?.params).toMatchObject({brightness:31,contrast:11}));
  expect(evening.steps[0]?.params?.brightness).toBe(7);
  expect(list).toHaveBeenCalledWith({photo_id:"two",kind:"picture"});
});

it("adds a supplied look without prompts, then asks for the personal tool's controls",async()=>{
  vi.spyOn(stepsApi,"list").mockImplementation(filters=>Promise.resolve(filters?.kind==="tool"?
    [evening,{...evening,id:"stock",title:"Bundled",builtin:true,asks:[]}]:[db.picture]));
  show();
  await open("All");
  await open("Bundled");
  expect(slider("Brightness")).toHaveValue("7");
  tap("All");
  await open("Evening");
  inSheet("Close");
  tap("Evening");
  inSheet("Add these steps");
  await waitFor(()=>expect(db.picture.steps).toHaveLength(2));
  expect(db.picture.steps[0]?.id).not.toBe(db.picture.steps[1]?.id);
});

function batchPhotos() {
  const assets=[photo,...["two","three","four","five"].map(id=>({...photo,id,relative_path:id+".png"}))];
  vi.stubGlobal("fetch",vi.fn((url:unknown)=>Promise.resolve(Response.json(String(url).endsWith("/license")?
    {enabled:false,batch:true}:{assets,next_cursor:""}))));
  vi.mocked(stepsApi.restore).mockImplementation(id=>{
    if(id==="four")return Promise.reject(makeApiError("conflict","Changed",409));
    return Promise.resolve(original);
  });
  const apply=vi.spyOn(stepsApi,"batch").mockImplementation(id=>Promise.resolve({before:"before",picture:{
    ...original,id,revision:"after",status:id==="five"?"failed":"completed",result_ref:"out/"+id,cover:id==="three",
    error:id==="five"?"crop outside bounds":undefined,
  }}));
  db.picture={...original,steps:[{id:"one",tool:"adjust",params:{contrast:12}}]};
  return apply;
}

it("tries three first, finishes the batch and keeps any intervening edits on undo",async()=>{
  const apply=batchPhotos();
  show();
  await open("More");
  inSheet("Do this to more");
  await screen.findByRole("button",{name:"two"});
  inSheet("All");
  inSheet("Try 3 first");
  await screen.findByRole("button",{name:"Do the rest"});
  expect(apply).toHaveBeenCalledTimes(3);
  expect(sheet().getByRole("status")).toHaveTextContent("3 / 4 photos done");
  expect(sheet().getByRole("button",{name:"Show this photo"})).toBeVisible();
  expect(sheet().queryByRole("img",{name:"three"})).toBeNull();
  inSheet("Do the rest");
  expect(await screen.findByRole("button",{name:/Choose a smaller area/})).toBeVisible();
  expect(apply.mock.calls.map(call=>call[0])).toEqual(["two","three","four","five"]);
  inSheet("Undo all");
  await screen.findByRole("button",{name:/Kept the newer edits/});
  expect(sheet().getByRole("button",{name:"four"}).querySelector("i")).toBeNull();
  expect(stepsApi.restore).toHaveBeenCalledTimes(4);
  expect(stepsApi.restore).toHaveBeenCalledWith("four","before","after");
  inSheet("Done");
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("restricts the batch to the original Photos selection and offers undo after closing",async()=>{
  const apply=batchPhotos();
  const workspace=show("/studio/hill",false,{state:{assetIds:["hill","two",null]}});
  await open("Do this to more (1)");
  expect(await screen.findByRole("button",{name:"two"})).toHaveAttribute("aria-pressed","true");
  expect(sheet().queryByRole("button",{name:"three"})).toBeNull();
  inSheet("Apply");
  await sheet().findByRole("button",{name:"Done"});
  expect(sheet().getByRole("status")).toHaveTextContent("1 / 1 photo done");
  inSheet("Done");
  expect(apply).toHaveBeenCalledTimes(1);
  expect(workspace.notify).toHaveBeenCalledWith("Changes kept",expect.any(Function));
  const undo:unknown=workspace.notify.mock.calls.at(-1)?.[1];
  if(typeof undo==="function") undo();
  await waitFor(()=>expect(stepsApi.restore).toHaveBeenCalledWith("two","before","after"));
});

it("retains an incomplete tool after a failed save and lets the user retry with a different control",async()=>{
  db.picture={...original,steps:[{id:"a",tool:"inpaint",mask_ref:"out/mask",params:{prompt:"a tree"}}]};
  vi.mocked(stepsApi.create).mockRejectedValueOnce(new Error("Offline"));
  show();
  await open("More");
  inSheet("Save as a tool");
  const prompt=sheet().getByRole("checkbox",{name:"What should it be?"});
  fireEvent.click(prompt);
  fireEvent.change(sheet().getByRole("textbox",{name:"Tool name"}),{target:{value:"  Garden  "}});
  inSheet("Save as a tool");
  expect(await screen.findByRole("alert")).toHaveTextContent("Offline");
  fireEvent.click(prompt);
  inSheet("Save as a tool");
  await waitFor(()=>expect(screen.queryByRole("dialog")).toBeNull());
  expect(stepsApi.create).toHaveBeenLastCalledWith(expect.objectContaining({kind:"tool",title:"Garden",asks:[]}));
});

it("pauses a slow batch without discarding the picture already being made",async()=>{
  const apply=batchPhotos();
  const list=vi.spyOn(stepsApi,"list");
  db.picture={...original,steps:[{id:"a",tool:"inpaint",slow:true,params:{prompt:"trees"}}]};
  let finish:(value:{before:string;picture:Picture})=>void=()=>undefined;
  apply.mockReturnValueOnce(new Promise(resolve=>{finish=resolve;}));
  show();
  await open("More");
  inSheet("Do this to more");
  await screen.findByRole("button",{name:"two"});
  inSheet("All");
  inSheet("Try 3 first");
  inSheet("Pause");
  finish({before:"before",picture:{...db.picture,id:"two",status:"completed",revision:"after",result_ref:"out/two"}});
  await screen.findByRole("button",{name:"Resume selected photos"});
  expect(sheet().queryByRole("button",{name:"Do the rest"})).toBeNull();
  expect(apply).toHaveBeenCalledTimes(1);
  expect(sheet().getByRole("status")).toHaveTextContent("1 / 4 photos done");
  inSheet("two");
  await waitFor(()=>expect(list).toHaveBeenCalledWith({photo_id:"two",kind:"picture"}));
});


it("pauses only for an actual license denial and keeps completed work available to undo",async()=>{
  const apply=batchPhotos();
  db.picture.steps[0]={id:"a",tool:"inpaint",slow:true,params:{prompt:"trees"}};
  apply.mockResolvedValueOnce({before:"before",picture:{...original,id:"two",revision:"after",status:"completed",result_ref:"out/two"}})
    .mockRejectedValueOnce(makeApiError("household_license_required","File needed",403));
  show();
  await open("More");
  inSheet("Do this to more");
  await screen.findByRole("button",{name:"two"});
  inSheet("All");
  vi.stubGlobal("fetch",vi.fn(()=>Promise.resolve(Response.json({enabled:true,batch:false,status:"refunded"}))));
  inSheet("Try 3 first");
  expect(await screen.findByText(/This purchase was refunded/)).toBeVisible();
  expect(apply).toHaveBeenCalledTimes(2);
  expect(sheet().queryByRole("button",{name:"Do the rest"})).toBeNull();
  inSheet("Undo all");
  await waitFor(()=>expect(stepsApi.restore).toHaveBeenCalledWith("two","before","after"));
  expect(apply).toHaveBeenCalledTimes(2);
});


it("keeps a held photo reversible, opens its job, and stops submitting more",async()=>{
  const apply=batchPhotos();
  db.picture.steps[0]={id:"a",tool:"inpaint",slow:true,params:{prompt:"trees"}};
  apply.mockResolvedValueOnce({before:"before",picture:{...db.picture,id:"two",revision:"after",status:"running",
    active_job:{id:"waiting / 1",state:"queued",start_after:"paused",progress:0}}});
  const workspace=show();
  await open("More");
  inSheet("Do this to more");
  await screen.findByRole("button",{name:"two"});
  inSheet("All");
  inSheet("Try 3 first");
  expect(await sheet().findByRole("button",{name:"Undo all"})).toBeEnabled();
  expect(sheet().getByRole("button",{name:"Check again"})).toBeVisible();
  expect(sheet().queryByRole("button",{name:"Do the rest"})).toBeNull();
  expect(apply).toHaveBeenCalledTimes(1);
  inSheet("Open in Activity");
  expect(await screen.findByText(/activity\?job=waiting%20%2F%201/)).toBeVisible();
  expect(workspace.notify).toHaveBeenCalledWith(expect.any(String),expect.any(Function));
  const undo:unknown=workspace.notify.mock.calls.at(-1)?.[1];
  if(typeof undo==="function") undo();
  await waitFor(()=>expect(stepsApi.restore).toHaveBeenCalledWith("two","before","after"));
  expect(apply).toHaveBeenCalledTimes(1);
});

it("closes at once during submission and offers undo when the server confirms",async()=>{
  const apply=batchPhotos();
  db.picture.steps[0]={id:"a",tool:"inpaint",slow:true,params:{prompt:"trees"}};
  let finish:(value:{before:string;picture:Picture})=>void=()=>undefined;
  apply.mockReturnValueOnce(new Promise(resolve=>{finish=resolve;}));
  const workspace=show();
  await open("More");
  inSheet("Do this to more");
  await screen.findByRole("button",{name:"two"});
  inSheet("All");
  inSheet("Try 3 first");
  inSheet("Close");
  expect(screen.queryByRole("dialog")).toBeNull();
  finish({before:"before",picture:{...db.picture,id:"two",status:"running",revision:"after",
    active_job:{id:"in-flight",state:"running",progress:30}}});
  await waitFor(()=>expect(workspace.notify).toHaveBeenCalledWith(expect.any(String),expect.any(Function)));
  const undo:unknown=workspace.notify.mock.calls.at(-1)?.[1];
  if(typeof undo==="function") undo();
  await waitFor(()=>expect(stepsApi.restore).toHaveBeenCalledWith("two","before","after"));
  expect(apply).toHaveBeenCalledTimes(1);
});

it("reports partial undo to the notification when newer edits prevent a restore after closing",async()=>{
  batchPhotos();
  const workspace=show();
  await open("More");
  inSheet("Do this to more");
  await screen.findByRole("button",{name:"two"});
  inSheet("All");
  inSheet("Try 3 first");
  await sheet().findByRole("button",{name:"Do the rest"});
  inSheet("Close");
  const undo:unknown=workspace.notify.mock.calls.at(-1)?.[1];
  if(typeof undo!=="function") throw new Error("Missing undo action");
  await expect(undo()).rejects.toThrow(/Kept the newer edits/);
  expect(stepsApi.restore).toHaveBeenCalledTimes(3);
});
