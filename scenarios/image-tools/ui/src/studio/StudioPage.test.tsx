import { create } from "@bufbuild/protobuf";
import { SegmentResultSchema } from "@vrooli/proto-types/image-tools/v1/selection/selection_pb";
import { expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { stepsApi } from "../api/steps";
import { photoLibraryClient } from "../api/photoLibrary";
import { requireElement } from "../test-utils";
import { original, photo, user, button, slider, press, show, setupStudio, tap, open, sheet, inSheet, menu, more, drawing } from "../test-utils/studio";
import * as selection from "../api/selection";
import * as photos from "../photos/data";

const db=setupStudio();

it("brings back the light with one tap, reveals those values, compares and restores",async()=>{
  show();
  await user.click(await screen.findByRole("button",{name:"Bring back the light"}));
  expect(slider("Brightness")).toHaveValue("8");
  expect(slider("Midtones")).toHaveValue("1.5");
  await waitFor(()=>expect(stepsApi.render).toHaveBeenCalledWith("p","v2"));
  await press("More");await press("Compare two");
  fireEvent.change(slider("Compare"),{target:{value:15}});
  expect(slider("Compare")).toHaveValue("15");
  await press("Look closer");
  expect(button("Look closer")).toHaveAttribute("aria-pressed","true");
  await press("Undo");
  expect(stepsApi.restore).toHaveBeenCalledWith("p","v1",expect.any(String));
});

it("keeps the same slider through the first gesture and offers a real test strip on a phone",async()=>{
  show("/studio/hill",true);
  await user.click(await screen.findByRole("button",{name:"Light"}));
  const first=slider("Brightness");
  fireEvent.change(first,{target:{value:20}});
  expect(slider("Brightness")).toBe(first);
  fireEvent.change(first,{target:{value:38}});
  expect(first).toHaveValue("38");
  await press("Test strip · Brightness");
  expect(screen.getAllByRole("button",{name:/^-?\d+$/})).toHaveLength(5);
  await press("-50");
  expect(slider("Brightness")).toHaveValue("-50");
  await waitFor(()=>expect(stepsApi.render).toHaveBeenCalled());
  expect(db.picture.steps).toHaveLength(1);
});

it("edits and reorders the board, then saves a tool with only the requested controls",async()=>{
  show();
  await user.click(await screen.findByRole("button",{name:"Black and white"}));
  await press("Crop");await press("1:1");
  await press("Board");
  const board=screen.getByRole("region",{name:"Board"});
  expect(within(board).getByText(/Crop and straighten/)).toBeVisible();
  await press("Step options");await press("Move earlier");
  await press("More");await press("Save as a tool");
  await user.type(screen.getByRole("textbox",{name:"Tool name"}),"Album");
  await user.click(screen.getByRole("checkbox",{name:"Width"}));
  await user.click(within(screen.getByRole("dialog")).getByRole("button",{name:"Save as a tool"}));
  expect(stepsApi.create).toHaveBeenCalledWith(expect.objectContaining({kind:"tool",title:"Album",asks:[expect.stringMatching(/\/width$/)]}));
  await waitFor(()=>expect(db.picture.steps[0]?.params).toMatchObject({width:800,height:800}));
});

it("shows the stored names in this photo without starting face or pet detection",async()=>{
  vi.mocked(photoLibraryClient.listAssetSubjects).mockResolvedValue({subjects:[{id:"pet",library_id:"lib",kind:"pet",label:"Moss",created_at:"2025-12-25"}]});
  show();
  await user.click(await screen.findByRole("button",{name:"Moss"}));
  expect(screen.getByRole("button",{name:/Tap in the photo/})).toBeVisible();
  expect(fetch).not.toHaveBeenCalledWith(expect.stringMatching(/\/(faces|pets)/),expect.objectContaining({method:"POST"}));
});

const selectionResult=()=>create(SegmentResultSchema,{maskRef:"out/region",areaFraction:.1,regionClass:"Sky",
  suggestedEdits:[{operation:"adjust",label:"Lighten sky",requiresPrompt:false}]});
function selectArea() {
  return vi.spyOn(selection,"segment").mockResolvedValue(selectionResult());
}

it("turns a named detection into a targeted change and keeps the mask on the step",async()=>{
  const select=selectArea();
  vi.mocked(photoLibraryClient.listPetDetections).mockResolvedValue({detections:[{
    id:"box",library_id:"lib",asset_id:"hill",index:0,x:.25,y:.25,width:.5,height:.25,
    label:"dog",model_id:"test",model_version:"1",source_job_id:"sample",created_at:"",subject_label:"Moss"}],
    imported_evidence:[],imported_evidence_truncated:false});
  show();
  await user.click(await screen.findByRole("button",{name:"Moss"}));
  await open("Lighten sky");
  expect(select).toHaveBeenCalledWith(expect.objectContaining({inputRef:"library:hill",signal:expect.any(AbortSignal),points:[{x:.5,y:.375}]}));
  expect(button("Selected area")).toBeEnabled();
  await waitFor(()=>expect(db.picture.steps[0]?.mask_ref).toBe("out/region"));
  tap("Selected area");
  inSheet("Whole photo");
  expect(button("Whole photo")).toBeEnabled();
  tap("Whole photo");
  await press("Subject");
  await screen.findByRole("button",{name:"Selected area"});
  expect(select).toHaveBeenLastCalledWith(expect.objectContaining({mode:selection.SegmentMode.AUTO,points:[]}));
});

it("offers removal only on the detected stranger and waits for confirmation",async()=>{
  const select=selectArea();
  vi.mocked(photoLibraryClient.listFaceDetections).mockResolvedValue({faces:[{id:"box",asset_id:"hill",library_id:"lib",
    index:0,x:.125,y:0,width:.25,height:.5,confidence:.94,detector_id:"test",detector_revision:"1",created_at:""}],
    imported_evidence:[],imported_evidence_truncated:false});
  show();
  await user.click(await screen.findByRole("button",{name:"Remove someone"}));
  await waitFor(()=>expect(db.picture.steps[0]).toMatchObject({tool:"object_removal",mask_ref:"out/region"}));
  expect(select).toHaveBeenCalledWith(expect.objectContaining({points:[{x:.25,y:.25}]}));
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("supports keyboard, zoom, pinch and a normalized tap without selecting after a drag",async()=>{
  const select=selectArea();
  vi.mocked(photos.getPhoto).mockResolvedValue({...photo,things:["Sky"]});
  show();
  const stage=await screen.findByRole("button",{name:"Tap a thing"});
  const figure=requireElement(document.querySelector(".ts-figure"), HTMLDivElement);
  stage.setPointerCapture=vi.fn();
  vi.spyOn(stage,"getBoundingClientRect").mockReturnValue(new DOMRect(10,10,100,200));
  Object.defineProperty(figure,"clientWidth",{value:600});
  const key=(key:string)=>fireEvent.keyDown(document.body,{key});
  key("1");
  expect(figure.style.transform).toContain("scale(2)");
  key("+");key("-");key("0");
  tap("Zoom in");tap("Zoom out");
  fireEvent.wheel(figure,{deltaY:-30});
  fireEvent.wheel(figure,{deltaY:20});
  key("0");
  fireEvent.doubleClick(stage);
  fireEvent.pointerDown(stage,{pointerId:1,clientX:20,clientY:40});
  fireEvent.pointerMove(stage,{pointerId:1,clientX:33,clientY:40});
  fireEvent.pointerDown(stage,{pointerId:2,clientX:63,clientY:40});
  fireEvent.pointerMove(stage,{pointerId:2,clientX:93,clientY:40});
  fireEvent.pointerUp(stage,{pointerId:1});
  fireEvent.pointerCancel(stage,{pointerId:2});
  expect(figure.style.transform).toContain("scale(4)");
  fireEvent.click(stage,{detail:1});
  expect(select).not.toHaveBeenCalled();
  tap("400%");
  tap("Sky");
  tap(/Tap in the photo/);
  fireEvent.pointerDown(stage,{pointerId:3,clientX:60,clientY:60});
  fireEvent.pointerUp(stage,{pointerId:3});
  fireEvent.click(stage,{detail:1,clientX:60,clientY:60});
  await waitFor(()=>expect(select).toHaveBeenCalledWith(expect.objectContaining({points:[{x:.5,y:.25}]})));
  expect(button("Fix the edge")).toBeVisible();
  tap("Whole photo");
  tap("Take apart");
  inSheet("Whole photo");
  fireEvent.click(stage);
  expect(screen.getByRole("dialog")).toHaveAccessibleName("Choose an area");
  inSheet("Close");
});

it("previews before by holding either a pointer or a key",async()=>{
  db.picture={...original,status:"completed",steps:[{id:"s",tool:"crop",result_ref:"out/done"}]};
  show();
  const before=await screen.findByRole("button",{name:"Before"});
  before.setPointerCapture=vi.fn();
  const src=()=>document.querySelector(".ts-picture img")?.getAttribute("src");
  expect(src()).toContain("done");
  fireEvent.pointerDown(before,{pointerId:1});
  expect(src()).toContain("/assets/hill");
  fireEvent.pointerUp(before);
  expect(src()).toContain("done");
  fireEvent.keyDown(before,{key:" "});
  expect(before).toHaveAttribute("aria-pressed","true");
  fireEvent.keyUp(before,{key:" "});
  fireEvent.pointerDown(before,{pointerId:2});
  fireEvent.lostPointerCapture(before,{pointerId:2});
  fireEvent.blur(before);
  expect(before).toHaveAttribute("aria-pressed","false");
});

it("branches the same strip from the original and uses an earlier reference on the board",async()=>{
  db.picture={...original,steps:[
    {id:"light",tool:"adjust",result_ref:"out/light"},
    {id:"cut",tool:"crop",params:{width:400,height:400}},
    {id:"top",tool:"overlay",params:{text:"Hi"}},
  ]};
  show();
  await open(/^3 · /);
  tap("Turn off");tap("Turn on");
  menu("Use an earlier step");fireEvent.click(sheet().getAllByRole("button",{name:"The original"})[0]!);
  menu("Use an earlier step");
  const choices=sheet().getAllByRole("button",{name:/^1 Light/});
  fireEvent.click(choices[1]!);
  more("Board");
  const links=document.querySelectorAll(".ts-links path");
  expect(links).toHaveLength(2);
  expect(links[1]).toHaveAttribute("stroke-dasharray","4 5");
  await waitFor(()=>expect(db.picture.steps[2]).toMatchObject({from:"original",reference_step:"light"}));
  menu("Copy step");
  expect(screen.getByRole("button",{name:/^4 · /})).toBeVisible();
  menu("Remove step");
  menu("Move earlier");
  menu("Move later");
  tap("Next step");
  tap("Close");
  await press("Strip");
  tap("Insert step 2");
  expect(screen.getByRole("heading",{name:/All/})).toBeVisible();
  await waitFor(()=>expect(db.picture.steps[2]).toMatchObject({from:"original",reference_step:"light"}));
});

it("moves frames by drag, keeps a meaningful automatic order and undoes via keyboard",async()=>{
  db.picture={...original,steps:[{id:"cut",tool:"crop"},{id:"adjust",tool:"adjust"}]};
  show();
  const source=await screen.findByRole("button",{name:/^1 · /});
  const target=screen.getByRole("button",{name:/^2 · /});
  const transfer={setData:vi.fn(),getData:vi.fn(()=>"0")};
  fireEvent.dragStart(source,{dataTransfer:transfer});
  fireEvent.dragOver(target,{dataTransfer:transfer});
  fireEvent.drop(target,{dataTransfer:transfer});
  expect(transfer.setData).toHaveBeenCalledWith("text/step","0");
  expect(screen.getByRole("button",{name:/^2 · Crop/})).toBeVisible();
  more("Put in the best order");
  await waitFor(()=>expect(stepsApi.update).toHaveBeenCalled());
  expect(db.picture.steps[0]?.id).toBe("cut");
  fireEvent.keyDown(document.body,{ctrlKey:true,key:"z"});
  await waitFor(()=>expect(stepsApi.restore).toHaveBeenCalledWith("p","v1",expect.any(String)));
  fireEvent.keyDown(document.body,{metaKey:true,shiftKey:true,key:"Z"});
  await waitFor(()=>expect(stepsApi.restore).toHaveBeenLastCalledWith("p","v2","v1"));
});

it("writes trim marks from playback, adjusts the look and saves a list of frames",async()=>{
  vi.mocked(photos.getPhoto).mockResolvedValue({...photo,media_type:"video/mp4",media_kind:"video"});
  show();
  await open("Trim and tidy");
  const movie=requireElement(document.querySelector("video[controls]"),HTMLVideoElement);
  fireEvent.timeUpdate(movie,{target:{currentTime:.2}});
  tap("Start here");
  fireEvent.timeUpdate(movie,{target:{currentTime:1.1}});
  tap("End here");
  expect(screen.getByRole("spinbutton",{name:"Start"})).toHaveValue(0.2);
  expect(screen.getByRole("spinbutton",{name:"End"})).toHaveValue(1.1);
  tap("A little warmer");
  fireEvent.change(slider("Brightness"),{target:{value:17}});
  await waitFor(()=>expect(db.picture.steps[0]?.params).toMatchObject({
    start_ms:200,end_ms:1100,fps:24,frame_operations:[{operation:"adjust",params:{brightness:17,hue:-6}}]}));
  tap("Close");
  tap("Save this frame");
  fireEvent.timeUpdate(movie,{target:{currentTime:.5}});
  tap("Save this frame");
  const times=screen.getByRole("textbox",{name:"Frame times in milliseconds"});
  expect(times).toHaveValue("500");
  fireEvent.change(times,{target:{value:"500, 820"}});
  fireEvent.change(times,{target:{value:"-3"}});
  fireEvent.blur(times);
  expect(times).toHaveValue("500, 820");
  await waitFor(()=>expect(db.picture.steps[1]?.params?.timestamps_ms).toEqual([500,820]));
});

it("shows the proposed plan and tool shelves without running the selected action in advance",async()=>{
  const workspace=show("/studio/hill",true);
  const search=await screen.findByRole("textbox",{name:"Say what to change, or find a tool"});
  fireEvent.focus(search);
  fireEvent.change(search,{target:{value:"brighter, then black and white"}});
  fireEvent.click(screen.getAllByRole("button",{name:"Show the plan"})[1]!);
  expect(db.picture.steps).toHaveLength(0);
  tap("Add these steps");
  tap("Expand");
  tap("Collapse");
  tap("Close");
  tap("Effects");
  expect(document.querySelector(".ts-tiles button")).not.toBeNull();
  fireEvent.click(requireElement(document.querySelector(".ts-tiles button"),HTMLButtonElement));
  tap("Close");
  tap("Fix");
  fireEvent.click(requireElement(document.querySelector(".ts-list button"),HTMLButtonElement));
  tap("Close");
  tap("Light");tap("Fix the light for me");
  expect(slider("Brightness")).toHaveValue("8");
  tap("As taken");
  expect(slider("Brightness")).toHaveValue("0");
  fireEvent.keyDown(document.body,{key:"Escape"});
  expect(button("Effects")).toBeVisible();
  tap("Done");
  expect(await screen.findByText(/^\/$/)).toBeVisible();
  expect(workspace.notify).toHaveBeenCalledWith("Kept",expect.any(Function));
});

it("shows saved branches immediately when opening the board on a clean version",async()=>{
  db.picture={...original,status:"completed",steps:[{id:"one",tool:"adjust"},{id:"two",tool:"crop",from:"original"}]};
  show();
  await open("Board");
  expect(document.querySelectorAll(".ts-links path")).toHaveLength(1);
  const row=requireElement(document.querySelector(".ts-frames"),HTMLDivElement);
  const capture=vi.fn();
  row.setPointerCapture=capture;
  row.hasPointerCapture=vi.fn(()=>true);
  fireEvent.pointerDown(row,{pointerId:7});
  expect(capture).toHaveBeenCalledWith(7);
  const pan=new PointerEvent("pointermove",{pointerId:7,bubbles:true,buttons:1});
  Object.defineProperty(pan,"movementX",{value:-42});
  fireEvent(row,pan);
  expect(row.scrollLeft).toBe(42);
  tap("The photo");
  expect(button("The photo")).toHaveAttribute("aria-pressed","true");
  expect(stepsApi.update).not.toHaveBeenCalled();
});

it("paints an area on one step, adjusts it and reuses it on the next one",async()=>{
  const dot=drawing();
  show();
  await open("Paint an area");
  dot();
  tap("Use this area");
  await open("Light and colour");
  expect(button("Selected area")).toBeVisible();
  tap("Selected area");
  inSheet("Fix the edge");
  tap("Use this area");
  await open("Close");
  tap("Area 1");
  tap("Fix the edge");
  tap("Close");
  tap("Black and white");
  menu("Choose an area");
  inSheet("Paint an area");
  dot();
  tap("Use this area");
  await open("Selected area");
  inSheet("Area 1");
  await waitFor(()=>expect(db.picture.steps.map(s=>s.mask_ref)).toEqual(["out/paint","out/paint"]));
});

it("opens unblur from search without irrelevant inputs and resumes its pending edit",async()=>{
  show();
  const search=await screen.findByRole("textbox",{name:"Say what to change, or find a tool"});
  for (const query of ["unblur","fix blur"]) {
    fireEvent.focus(search);
    fireEvent.change(search,{target:{value:query}});
    fireEvent.submit(search.closest("form")!);
    expect(await screen.findByRole("heading",{name:"Sharpen a blurry photo"})).toBeVisible();
    expect(screen.queryByRole("button",{name:"A photo, a style, a sketch"})).toBeNull();
    expect(screen.queryByRole("button",{name:"Whole photo"})).toBeNull();
    tap("Close");
  }
  await waitFor(()=>expect(db.picture.steps.map(s=>s.tool)).toEqual(["deblur"]));
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("bases resize presets and locked edits on the source instead of a previous preview",async()=>{
  show("/studio/hill?tool=resize");
  const width=await screen.findByRole("spinbutton",{name:"Width"});
  const height=screen.getByRole("spinbutton",{name:"Height"});
  expect(width).toHaveValue(1200);
  expect(height).toHaveValue(800);
  tap("50%");
  expect(width).toHaveValue(600);
  expect(height).toHaveValue(400);
  tap("75%");
  expect(width).toHaveValue(900);
  height.focus();
  fireEvent.change(height,{target:{value:"320"}});
  await user.keyboard("{Control>}s{/Control}");
  expect(width).toHaveValue(480);
  await waitFor(()=>expect(db.picture.steps[0]?.params).toMatchObject({width:480,height:320}));
  expect(screen.queryByRole("button",{name:"Whole photo"})).toBeNull();
});

it("cancels a selection and ignores its late mask after switching tools",async()=>{
  let resolve!:(value:ReturnType<typeof selectionResult>)=>void;
  const select=vi.spyOn(selection,"segment").mockImplementation(()=>new Promise(done=>{resolve=done;}));
  show();
  await open("Take apart");
  inSheet("Subject");
  const signal=select.mock.calls[0]?.[0].signal;
  expect(signal?.aborted).toBe(false);
  tap("Light");
  expect(signal?.aborted).toBe(true);
  resolve(selectionResult());
  await screen.findByRole("slider",{name:"Brightness"});
  expect(screen.queryByRole("button",{name:"Fix the edge"})).toBeNull();
});

it("opens the command field by keyboard and clears it before leaving search",async()=>{
  show();
  const command=await screen.findByRole("textbox",{name:"Say what to change, or find a tool"});
  await user.keyboard("/");
  expect(command).toHaveFocus();
  await user.keyboard("resize{Escape}");
  expect(command).toHaveValue("");
  expect(command).toHaveFocus();
  await user.keyboard("{Escape}");
  expect(command).not.toHaveFocus();
  expect(fireEvent.keyDown(document.body,{ctrlKey:true,key:"s"})).toBe(false);
});
