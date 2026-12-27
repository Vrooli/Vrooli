import { create } from "@bufbuild/protobuf";
import { ListOperationModelsResponseSchema } from "@vrooli/proto-types/image-tools/v1/models/models_pb";
import { CancelJobResponseSchema } from "@vrooli/proto-types/image-tools/v1/jobs/jobs_pb";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { jobsClient } from "../api/jobs";
import { makeApiError } from "../api/client";
import * as photos from "../photos/data";
import * as models from "../api/models";
import { stepsApi, type Picture } from "../api/steps";
import { original, photo, button, drawing, inSheet, open, setupStudio, show, slider, tap, user } from "../test-utils/studio";

const db = setupStudio();

const ready = create(ListOperationModelsResponseSchema, {
  selectedId:"swift",
  candidates:[
    {model:{id:"swift",name:"Swift",backend:"local"},readyState:"ready"},
    {model:{id:"alt",name:"Cedar",backend:"local"},readyState:"ready"},
    {model:{id:"away",name:"Hosted",backend:"openrouter"},readyState:"ready"},
    {model:{id:"large",name:"Ocean",backend:"local",sizeMbApprox:280},readyState:"needs_model_install"},
  ],
});
const draft:Picture = {...original,photo_id:undefined,kind:"draft",title:"Rock pools",steps:[
  {id:"a",tool:"text_to_image",params:{prompt:"Rock pools"},state:"waiting",slow:true},
]};

it("keeps the draft and offers a ready local alternative without mislabeling hosted work",async()=>{
  vi.spyOn(models,"listOperationModels").mockResolvedValue(ready);
  show("/studio/new?tool=text_to_image&model=away",true,{state:{prompt:"Rock pools"}});
  expect(await screen.findByText(/Choose a local model/)).toBeVisible();
  expect(screen.getByRole("button",{name:/^Make 1/})).toBeDisabled();
  expect(screen.queryByText(/^free$/)).toBeNull();
  await open(/Use Swift/);
  expect(screen.getByRole("textbox",{name:"What should it be?"})).toHaveValue("Rock pools");
  await waitFor(()=>expect(db.picture.steps[0]?.model).toBe("swift"));
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("accepts a Toolkit choice on the correct existing step once without adding a card or rendering",async()=>{
  vi.spyOn(models,"listOperationModels").mockResolvedValue(ready);
  db.picture={...draft,steps:[...draft.steps,{id:"b",tool:"adjust",params:{brightness:5}}]};
  show("/studio/new?picture=p&step=a&model=alt");
  await waitFor(()=>expect(db.picture.steps[0]?.model).toBe("alt"));
  expect(db.picture.steps).toHaveLength(2);
  expect(db.picture.steps[1]?.params?.brightness).toBe(5);
  expect(stepsApi.update).toHaveBeenCalledTimes(1);
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("recovers a failed model inventory without replaying the edit or disclosing a path",async()=>{
  const lookup=vi.spyOn(models,"listOperationModels").mockRejectedValueOnce(new Error("fetch /home/alex/private")).mockResolvedValue(ready);
  show("/studio/new",true,{state:{prompt:"Rock pools"}});
  await open("Check again");
  await waitFor(()=>expect(lookup).toHaveBeenCalledTimes(2));
  await waitFor(()=>expect(screen.getByRole("button",{name:/^Make 1/})).toBeEnabled());
  expect(document.body).not.toHaveTextContent("private");
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("confirms cancellation of the displayed child and keeps its prompt on return",async()=>{
  const pending:Picture = {...draft,status:"running",active_job:{id:"j1",state:"running",progress:31}};
  db.picture=pending;
  const cancel=vi.spyOn(jobsClient,"cancelJob").mockResolvedValue(create(CancelJobResponseSchema));
  show("/studio/new?picture=p",true);
  expect(await screen.findByRole("progressbar")).toHaveAttribute("value","31");
  await open("Cancel job");
  expect(cancel).not.toHaveBeenCalled();
  inSheet("Cancel job");
  await waitFor(()=>expect(cancel).toHaveBeenCalledWith({id:"j1"}));
  db.picture={...draft,status:"failed",error:"the job was canceled"};
  expect(await screen.findByText(/Stopped/)).toBeVisible();
  expect(screen.getByRole("textbox",{name:"What should it be?"})).toHaveValue("Rock pools");
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("never cancels a child that started after the confirmation appeared",async()=>{
  db.picture={...draft,status:"running",active_job:{id:"j1",state:"running",progress:41}};
  const cancel=vi.spyOn(jobsClient,"cancelJob");
  show("/studio/new?picture=p",true);
  await open("Cancel job");
  db.picture={...db.picture,active_job:{id:"j2",state:"running",progress:7}};
  expect(await screen.findByText(/This job is no longer running/,{},{timeout:2300})).toBeVisible();
  inSheet("Done");
  expect(cancel).not.toHaveBeenCalled();
});

it("tracks a fresh attempt on the same revision after a failed poll",async()=>{
  const pending:Picture={...draft,status:"running",active_job:{id:"j1",state:"running",progress:31}};
  db.picture={...draft,status:"failed",error:"the job was canceled"};
  vi.mocked(stepsApi.load).mockResolvedValueOnce(pending);
  vi.mocked(stepsApi.render).mockImplementation(()=>{
    db.picture={...pending,active_job:{id:"j2",state:"running",progress:42}};
    return Promise.resolve(db.picture);
  });
  show("/studio/new?picture=p",true);
  await user.click(await screen.findByRole("button",{name:"Try again"}));
  await waitFor(()=>{
    expect(stepsApi.load).toHaveBeenCalledTimes(3);
    expect(screen.getByRole("progressbar")).toHaveAttribute("value","42");
  });
  expect(stepsApi.render).toHaveBeenCalledTimes(1);
  expect(screen.queryByText(/Stopped/)).toBeNull();
  db.picture={...draft,status:"completed"};
  await waitFor(()=>expect(screen.queryByRole("progressbar")).toBeNull(),{timeout:2200});
  expect(screen.queryByText(/Stopped/)).toBeNull();
});

it("keeps an empty prompt from running even after the model is ready",async()=>{
  vi.spyOn(models,"listOperationModels").mockResolvedValue(ready);
  show("/studio/new?model=swift",true,{state:{prompt:"   "}});
  expect(await screen.findByText(/Describe the picture first/)).toBeVisible();
  expect(screen.getByRole("button",{name:/^Make 1/})).toBeDisabled();
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("protects a sketch from accidental dismissal and keeps undo and redo inside the drawing",async()=>{
  const draw=drawing();
  const upload=vi.spyOn(stepsApi,"upload");
  show("/studio/new");
  await open(/Sketch on this canvas/);
  draw();
  expect(button("Use this sketch")).toBeEnabled();
  fireEvent.keyDown(document.body,{ctrlKey:true,key:"z"});
  expect(button("Use this sketch")).toBeDisabled();
  fireEvent.keyDown(document.body,{metaKey:true,shiftKey:true,key:"Z"});
  expect(button("Use this sketch")).toBeEnabled();
  fireEvent.keyDown(document.body,{key:"Escape"});
  inSheet("Keep working");
  expect(button("Use this sketch")).toBeEnabled();
  tap("Close");
  inSheet("Discard");
  expect(screen.getByRole("button",{name:/Sketch on this canvas/})).toBeVisible();
  expect(stepsApi.restore).not.toHaveBeenCalled();
  expect(upload).not.toHaveBeenCalled();
});

it("aborts an upload and ignores its late result before choosing the same file again",async()=>{
  const file=new File(["bytes"],"cup.png",{type:"image/png"});
  const asset={ref:"out/photo",width:50,height:40,mime:"image/png"};
  let sent:(value:typeof asset)=>void=()=>undefined;
  const upload=vi.spyOn(stepsApi,"upload").mockReturnValueOnce(new Promise(resolve=>{sent=resolve;})).mockResolvedValue(asset);
  show("/make",true);
  const input=screen.getByLabelText(/From this device/);
  fireEvent.change(input,{target:{files:[file]}});
  tap("Cancel");
  expect(upload.mock.calls[0]?.[1]?.aborted).toBe(true);
  sent(asset);
  await waitFor(()=>expect(input).toBeEnabled());
  expect(stepsApi.create).not.toHaveBeenCalled();
  fireEvent.change(input,{target:{files:[file]}});
  expect(await screen.findByRole("button",{name:"Crop"})).toBeVisible();
  expect(upload).toHaveBeenCalledTimes(2);
});

it("opens the exact job from a paused quick edit without waiting for it to finish",async()=>{
  db.picture={...original,status:"running",active_job:{id:"job1",state:"queued",progress:0,start_after:"paused"},steps:[{id:"q",tool:"adjust"}]};
  show();
  await open("Paused");
  expect(await screen.findByText(/^\/activity\?job=job1$/)).toBeVisible();
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("keeps a newer revision before adding the user's own changes after a write conflict",async()=>{
  const conflict = makeApiError("invalid_request","this picture changed in another window",409);
  vi.mocked(stepsApi.update).mockRejectedValueOnce(conflict);
  db.picture={...original,status:"running",active_job:{id:"prior",state:"running",progress:23}};
  show();
  expect(await screen.findByRole("progressbar")).toHaveAttribute("value","23");
  await open("Light");
  fireEvent.change(slider("Brightness"),{target:{value:19}});
  db.picture={...original,revision:"theirs"};
  const keep=await screen.findByRole("button",{name:"Keep both versions"});
  expect(screen.queryByRole("progressbar")).toBeNull();
  await user.click(keep);
  await waitFor(()=>expect(stepsApi.update).toHaveBeenLastCalledWith("p",expect.objectContaining({base_revision:"theirs"})));
  expect(db.picture.steps[0]?.params?.brightness).toBe(19);
  expect(stepsApi.restore).not.toHaveBeenCalled();
});

it("blocks a repeated save from creating a duplicate collage when its render response is lost",async()=>{
  vi.mocked(photos.getPhoto).mockImplementation((_lib,id)=>Promise.resolve({...photo,id}));
  vi.mocked(stepsApi.create).mockResolvedValue(draft);
  vi.mocked(stepsApi.render).mockRejectedValueOnce(new Error("Network timeout"));
  show("/make",false,{state:{collageIds:["hill","two"]}});
  await waitFor(()=>expect(button("Make")).toBeEnabled());
  tap("Make");
  await user.click(await screen.findByRole("button",{name:"Try again"}));
  await screen.findByRole("button",{name:"Done"});
  await waitFor(()=>expect(stepsApi.render).toHaveBeenCalledTimes(2));
  expect(stepsApi.create).toHaveBeenCalledTimes(1);
});
