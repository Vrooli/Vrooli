import { create } from "@bufbuild/protobuf";
import { AdapterSchema, ListCompatibleAdaptersResponseSchema } from "@vrooli/proto-types/image-tools/v1/adapters/adapters_pb";
import { ListOperationModelsResponseSchema } from "@vrooli/proto-types/image-tools/v1/models/models_pb";
import { expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { stepsApi } from "../api/steps";
import { photoLibraryClient } from "../api/photoLibrary";
import { i18n } from "../i18n";
import { requireElement } from "../test-utils";
import { original, photo, user, button, slider, press, show, setupStudio, tap, open, sheet, inSheet, drawing } from "../test-utils/studio";
import * as models from "../api/models";
import * as photos from "../photos/data";
import * as evidence from "../api/evidence";

const db=setupStudio();

it("does not submit a new picture without words or a compatible model",async()=>{
  show("/make");
  const start=button("New picture");
  expect(start).toBeDisabled();
  const input=screen.getByRole("textbox",{name:"What should it be?"});
  await user.type(input,"dog on the moon");
  await user.click(start);
  expect(await screen.findByRole("textbox",{name:"What should it be?"})).toHaveValue("dog on the moon");
  expect(screen.getByRole("button",{name:/^Make 1/})).toBeDisabled();
  await press("Square");
  await waitFor(()=>expect(db.picture.steps[0]?.params).toMatchObject({prompt:"dog on the moon",width:1024,height:1024}));
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("opens an unfinished picture on its editable prompt and keeps the same draft",async()=>{
  db.picture={...original,photo_id:undefined,kind:"draft",title:"Pine forest",steps:[{id:"one",tool:"text_to_image",params:{prompt:"Pine forest"}}]};
  show("/studio/new?picture=p");
  const prompt=await screen.findByRole("textbox",{name:"What should it be?"});
  expect(prompt).toHaveValue("Pine forest");
  await user.type(prompt," in snow");
  await waitFor(()=>expect(stepsApi.update).toHaveBeenCalled());
  expect(db.picture.steps[0]?.params?.prompt).toBe("Pine forest in snow");
  expect(stepsApi.create).not.toHaveBeenCalled();
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("keeps the camera and Make navigation in the active language",async()=>{
  await i18n.changeLanguage("ar");
  show("/make",true);
  expect(screen.getByRole("heading",{name:"إنشاء"})).toBeVisible();
  expect(screen.getByRole("button",{name:/صورة من صورك/})).toBeVisible();
});

const addIngredient="A photo, a style, a sketch";
function installed(id:string,name:string,kind="lora") {
  return create(AdapterSchema,{id,name,kind,enabled:true,ready:true,install:{installed:true},architecture:"SDXL"});
}
function localModels(selectedId="small") {
  const adapters=[installed("chalk","Chalk"),installed("depth","Depth","controlnet")];
  vi.mocked(evidence.listAdapters).mockResolvedValue(adapters);
  vi.mocked(evidence.getEvidence).mockImplementation((_op,id)=>Promise.resolve({model_id:id || selectedId,reason:"Your last pick",estimated_seconds:124,picks:2,wins:1}));
  vi.spyOn(evidence.adaptersClient,"listCompatibleAdapters").mockImplementation(request=>
    Promise.resolve(create(ListCompatibleAdaptersResponseSchema,{adapters:request.modelId==="alt"?[]:adapters})));
  return vi.spyOn(models,"listOperationModels").mockResolvedValue(create(ListOperationModelsResponseSchema,{
    selectedId,candidates:[
      {model:{id:"small",name:"Swift",backend:"local",sizeMbApprox:120},readyState:"ready"},
      {model:{id:"alt",name:"Alternate",backend:"local"},readyState:"ready"},
      {model:{id:"web",name:"Hosted",backend:"openrouter"},readyState:"ready"},
      {model:{id:"heavy",backend:"local"},readyState:"insufficient"},
      {model:{id:"off",backend:"local"},readyState:"disabled"},
    ]}));
}

it("makes one picture only after an explicit request, with the chosen local model and matching style",async()=>{
  const lookup=localModels();
  show("/studio/new",false,{expert:true,state:{prompt:"A blue lighthouse"}});
  await open(/Swift.*3 min/);
  expect(lookup).toHaveBeenCalledWith("text_to_image");
  expect(sheet().getByRole("button",{name:/Hosted/})).toBeDisabled();
  // The catalog uses binary megabytes. Toolkit shows the same amount in decimal MB.
  expect(sheet().getByRole("button",{name:/Swift.*125\.8 MB/})).toHaveAttribute("aria-pressed","true");
  inSheet(/Alternate/);
  tap(addIngredient);
  fireEvent.click(await sheet().findByRole("button",{name:/Chalk/}));
  expect(await screen.findByText(/These do not work together/)).toBeVisible();
  expect(screen.getByRole("button",{name:/^Make 1/})).toBeDisabled();
  tap("Remove the style");
  tap(/Alternate.*3 min/);
  inSheet(/Swift/);
  tap(addIngredient);
  fireEvent.click(await sheet().findByRole("button",{name:/Chalk/}));
  fireEvent.change(slider("How much · Chalk"),{target:{value:.65}});
  tap("More pictures");
  expect(screen.getByRole("button",{name:/^Make 2/})).toBeVisible();
  tap("Fewer pictures");
  await waitFor(()=>expect(screen.getByRole("button",{name:/^Make 1/})).toBeEnabled());
  expect(stepsApi.render).not.toHaveBeenCalled();
  tap(/^Make 1/);
  await waitFor(()=>expect(stepsApi.render).toHaveBeenCalledWith("p","v2",true));
  expect(db.picture.steps[0]).toMatchObject({tool:"text_to_image",model:"small",params:{prompt:"A blue lighthouse",adapters:[{adapter_id:"chalk",scale:.65}]}});
  tap("Remove Chalk");
  await waitFor(()=>expect(db.picture.steps[0]?.params?.adapters).toEqual([]));
});

it.each([
  ["web",/Choose a local model/],
  ["heavy",/needs more memory/],
  ["off",/Enable this model/],
] as const)("explains the %s model's readiness and keeps the draft while opening Toolkit",async(id,reason)=>{
  localModels(id);
  show("/studio/new");
  expect(await screen.findByText(reason)).toBeVisible();
  tap("Change model");
  inSheet("Manage models");
  expect(await screen.findByText(/^\/toolkit\?tab=models&operation=text_to_image$/)).toBeVisible();
  expect(stepsApi.create).toHaveBeenCalledWith(expect.objectContaining({kind:"draft"}));
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("retries a rejected upload, uses the image as the starting picture and keeps its subject when adding a pose",async()=>{
  localModels();
  const file=new File(["bytes"],"subject.png",{type:"image/png"});
  const upload=vi.spyOn(stepsApi,"upload").mockRejectedValueOnce(new Error("Bad file"))
    .mockResolvedValue({ref:"out/subject",width:64,height:80,mime:"image/png"});
  show("/studio/new");
  await open(addIngredient);
  const input=sheet().getByLabelText(/From this device/);
  fireEvent.change(input,{target:{files:[file]}});
  expect(await screen.findByRole("alert")).toHaveTextContent("Bad file");
  fireEvent.change(sheet().getByLabelText(/From this device/),{target:{files:[file]}});
  await open("Use as the starting picture");
  expect(upload).toHaveBeenCalledWith(file,expect.any(AbortSignal));
  expect(button("Remove Input photo")).toBeVisible();
  const pickSecond=async()=>{
    tap(addIngredient);
    inSheet("One of your photos");
    await open("Second");
  };
  await pickSecond();
  inSheet("A pose");
  await waitFor(()=>expect(db.picture.steps[0]).toMatchObject({tool:"pose_generate",input_ref:"library:two",reference_ref:"out/subject"}));
  tap("Remove Subject");
  await pickSecond();
  inSheet("Subject");
  expect(button("Remove Subject")).toBeVisible();
  await pickSecond();
  inSheet(/Depth/);
  await waitFor(()=>expect(db.picture.steps[0]?.params?.adapters).toEqual([{adapter_id:"depth",scale:1,conditioning_image_key:"library:two"}]));
  tap("Remove Depth");
  tap("Remove A pose");
  await pickSecond();
  inSheet("Use as the starting picture");
  await waitFor(()=>expect(db.picture.steps[0]).toMatchObject({input_ref:"library:two",reference_ref:"library:two",params:{adapters:[]}}));
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("opens several photos as a covered collage, retries an interrupted save and swaps the two source refs",async()=>{
  vi.mocked(photos.getPhoto).mockImplementation((_lib,id)=>Promise.resolve({...photo,id,cover:id==="two"}));
  vi.mocked(stepsApi.create).mockRejectedValueOnce(new Error("Storage offline")).mockImplementation(input=>{
    db.picture={...original,...input,id:"collage",photo_id:undefined,kind:"draft"};
    return Promise.resolve(db.picture);
  });
  show("/make");
  tap(/Several photos/);
  await open("Second");
  inSheet("the hill");
  inSheet("Choose");
  const reveal=await screen.findByRole("button",{name:"Show this photo"});
  expect(button("Make")).toBeDisabled();
  expect(document.querySelectorAll(".tm-collage img")).toHaveLength(1);
  fireEvent.click(reveal);
  expect(document.querySelectorAll(".tm-collage img")).toHaveLength(2);
  fireEvent.change(slider("Columns"),{target:{value:1}});
  fireEvent.change(slider("Gap"),{target:{value:18}});
  inSheet("Make");
  expect(await screen.findByRole("alert")).toHaveTextContent("Storage offline");
  inSheet("Make");
  await screen.findByText(/swap it with the first/);
  expect(stepsApi.render).toHaveBeenCalledWith("collage","v1");
  expect(db.picture.steps[0]).toMatchObject({params:{width:1536,height:3072},plates:[
    {ref:"library:two",width:1518},{ref:"library:hill",width:1518},
  ]});
  fireEvent.click(requireElement(document.querySelector(".ts-grid button:nth-child(2)"),HTMLButtonElement));
  await waitFor(()=>expect(db.picture.steps[0]?.plates?.map(p=>p.ref)).toEqual(["library:hill","library:two"]));
});

it("rejects an oversized collage selection from Photos before loading any originals",async()=>{
  show("/make",false,{state:{collageIds:Array.from({length:33},(_,i)=>String(i))}});
  expect(await screen.findByRole("alert")).toHaveTextContent("Choose up to 32 photos.");
  expect(button("Make")).toBeDisabled();
  expect(photos.getPhoto).not.toHaveBeenCalled();
  inSheet("Close");
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("keeps promoted pictures beside drafts with current status and hides covered previews",async()=>{
  const made={...original,status:"completed" as const,result_ref:"out/ready",steps:[{id:"one",tool:"text_to_image",params:{prompt:"Blue sky"}}]};
  db.picture=made;
  vi.spyOn(stepsApi,"list").mockImplementation(filters=>Promise.resolve(filters?.kind==="creations"?[
    made,{...made,id:"private",photo_id:"private",cover:true,title:"Private"},
    {...made,id:"problem",kind:"draft",status:"stale",photo_id:undefined,title:"Old",steps:[{id:"edit",tool:"resize"}]},
    {...original,id:"upload",kind:"draft",photo_id:undefined,input_ref:"out/device",title:"Upload"},
  ]:[]));
  show("/make");
  const result=await screen.findByRole("button",{name:/Blue sky.*In the library/});
  expect(result.querySelector("img")?.src).toContain("/hill/thumbnail");
  expect(screen.getByRole("button",{name:/Covered photo/}).querySelector("img")).toBeNull();
  expect(screen.getByRole("button",{name:/Old.*Needs attention/})).toBeVisible();
  expect(screen.getByRole("button",{name:/Upload.*Draft saved/})).toBeVisible();
  await user.click(result);
  await waitFor(()=>expect(stepsApi.load).toHaveBeenCalledWith("p"));
  expect(photos.getPhoto).toHaveBeenCalledWith("lib","hill");
  expect(stepsApi.create).not.toHaveBeenCalled();
});

it("recovers an unfinished picture after the first library request failed",async()=>{
  db.picture={...original,kind:"draft",photo_id:undefined,title:"First snow",steps:[{id:"make",tool:"text_to_image",params:{prompt:"Snow"}}]};
  vi.spyOn(stepsApi,"list").mockRejectedValueOnce(new Error("No library")).mockImplementation(filters=>Promise.resolve(filters?.kind==="creations"?[db.picture]:[]));
  show("/make");
  expect(await screen.findByRole("alert")).toHaveTextContent("No library");
  tap("Try again");
  await open(/Snow.*Draft saved/);
  await waitFor(()=>expect(stepsApi.load).toHaveBeenCalledWith("p"));
  expect(await screen.findByRole("textbox",{name:"What should it be?"})).toHaveValue("Snow");
  expect(stepsApi.create).not.toHaveBeenCalled();
});

it.each([
  [/One of your photos/,"edit_instruct"],
  [/A pose/,"pose_generate"],
] as const)("uses the selected photo to start %s",async(name,tool)=>{
  show("/make");
  if(tool==="edit_instruct") fireEvent.change(screen.getByRole("textbox",{name:"What should it be?"}),{target:{value:"Make the sky blue"}});
  tap(name);
  inSheet("Close");
  tap(name);
  await open("Second");
  await waitFor(()=>expect(db.picture.steps[0]?.tool).toBe(tool));
  if(tool==="pose_generate") expect(db.picture.steps[0]?.input_ref).toBe("library:two");
  else expect(photos.getPhoto).toHaveBeenCalledWith("lib","two");
});

it("borrows a known subject's cover photo from Make and reuses it as a pose",async()=>{
  vi.mocked(photoLibraryClient.listSubjects).mockResolvedValue({subjects:[
    {id:"person",label:"Ari",kind:"person",library_id:"lib",created_at:"",cover_asset_id:"two"},
    {id:"dog",label:"Moss",kind:"pet",library_id:"lib",created_at:"",cover_asset_id:"hill",cover_region:{x:0,y:0,width:.5,height:.5}},
  ]});
  show("/make");
  const dog=await screen.findByRole("button",{name:"Moss"});
  const portrait=requireElement(dog.querySelector("img"),HTMLImageElement);
  Object.defineProperties(portrait,{naturalWidth:{value:100},naturalHeight:{value:80}});
  fireEvent.load(portrait);
  expect(portrait.src).toContain("/hill/thumbnail");
  fireEvent.click(dog);
  await open(addIngredient);
  await open("Ari");
  inSheet("A pose");
  await waitFor(()=>expect(db.picture.steps[0]).toMatchObject({tool:"pose_generate",input_ref:"library:two",reference_ref:"library:hill"}));
});

it("starts from a learned style in Make without applying it until the user asks",async()=>{
  localModels();
  show("/make");
  await open(/Chalk/);
  expect(await screen.findByRole("button",{name:"Remove Chalk"})).toBeEnabled();
  await waitFor(()=>expect(db.picture.steps[0]?.params?.adapters).toEqual([{adapter_id:"chalk",scale:1}]));
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("keeps the sketch as the model's source and lets the maker redraw it",async()=>{
  const dot=drawing();
  show("/make");
  tap(/A sketch/);
  await screen.findByRole("button",{name:"Use this sketch"});
  dot();
  tap("Use this sketch");
  await screen.findByRole("button",{name:"Remove Input photo"});
  tap(addIngredient);
  inSheet("A sketch");
  tap("Close");
  await waitFor(()=>expect(db.picture.steps[0]).toMatchObject({tool:"image_to_image",input_ref:"out/paint"}));
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("asks for a missing input before making the second step, then keeps the first off when requested",async()=>{
  localModels();
  db.picture={...original,steps:[
    {id:"one",tool:"inpaint",state:"waiting",error:"Paint an area."},
    {id:"two",tool:"text_to_image",state:"waiting",params:{prompt:"cloud"}},
  ]};
  show();
  await open(/^2 · /);
  expect(screen.getByRole("button",{name:/^Make 1/})).toBeDisabled();
  tap("Review before making");
  expect(screen.getByRole("button",{name:/^1 · /})).toHaveAttribute("aria-pressed","true");
  tap("Turn off");
  tap(/^Review before making · /);
  await waitFor(()=>expect(db.picture.steps[0]?.off).toBe(true));
  expect(screen.getByRole("button",{name:/^2 · /})).toHaveAttribute("aria-pressed","true");
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("opens a chosen photo with no unsolicited pending model step",async()=>{
  show("/make");
  tap(/One of your photos/);
  await open("Second");
  await screen.findByRole("button",{name:"Light"});
  expect(stepsApi.create).not.toHaveBeenCalled();
  expect(stepsApi.update).not.toHaveBeenCalled();
});

it("asks for the subject of an edit command instead of creating a picture of its name",async()=>{
  const upload=vi.spyOn(stepsApi,"upload");
  show("/make");
  const input=screen.getByRole("textbox",{name:"What should it be?"});
  fireEvent.change(input,{target:{value:"unblur"}});
  fireEvent.keyDown(input,{key:"Enter"});
  expect(await screen.findByRole("dialog")).toHaveTextContent("Sharpen a blurry photo");
  expect(stepsApi.create).not.toHaveBeenCalled();
  fireEvent.paste(input,{clipboardData:{files:[new File(["pixels"],"paste.png",{type:"image/png"})]}});
  expect(upload).not.toHaveBeenCalled();
  await sheet().findByRole("button",{name:"the hill"});
  inSheet("the hill");
  await waitFor(()=>expect(db.picture.steps.at(-1)?.tool).toBe("deblur"));
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("accepts a pasted image with the same intent and upload path as a file",async()=>{
  const file=new File(["pixels"],"image.png",{type:"image/png"});
  const upload=vi.spyOn(stepsApi,"upload").mockResolvedValue({ref:"out/paste",width:1200,height:800,mime:"image/png"});
  show("/make");
  const input=screen.getByRole("textbox",{name:"What should it be?"});
  fireEvent.change(input,{target:{value:"unblur"}});
  fireEvent.paste(input,{clipboardData:{files:[file]}});
  expect(upload).toHaveBeenCalledWith(file,expect.any(AbortSignal));
  await waitFor(()=>expect(db.picture.steps.at(-1)?.tool).toBe("deblur"));
  expect(stepsApi.render).not.toHaveBeenCalled();
});
