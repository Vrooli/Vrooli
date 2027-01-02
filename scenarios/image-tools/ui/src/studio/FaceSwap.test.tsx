import { create } from "@bufbuild/protobuf";
import { ListOperationModelsResponseSchema } from "@vrooli/proto-types/image-tools/v1/models/models_pb";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { stepsApi } from "../api/steps";
import * as models from "../api/models";
import { setupStudio, show, button, open, press } from "../test-utils/studio";
import { reverseFaces } from "./faceSelection";

const db=setupStudio();

it.each([false,true])("marks a face, switches the photos and runs with the saved picks (phone %s)",async phone=>{
  vi.spyOn(models,"listOperationModels").mockResolvedValue(create(ListOperationModelsResponseSchema,{
    candidates:[{model:{id:"swap",name:"Swap",backend:"onnxruntime",enabled:true},readyState:"ready"}],
  }));
  show("/studio/hill?tool=face_swap",phone);
  await open("One of your photos");
  await open("Second");
  await screen.findByRole("button",{name:"Switch photos"});
  await press("Switch photos");
  const target=button("Tap the face to replace");
  vi.spyOn(target,"getBoundingClientRect").mockReturnValue(new DOMRect(100,50,800,400));
  fireEvent.click(target,{detail:1,clientX:800,clientY:250});
  fireEvent.keyDown(button("Tap a face to use"),{key:"ArrowLeft"});
  const expected={tool:"face_swap",input_ref:"library:two",reference_ref:"library:hill",
    params:{all_faces:false,target_point:"0.875,0.5",source_point:"0.49,0.5"}};
  await waitFor(()=>expect(db.picture.steps[0]).toMatchObject(expected));
  cleanup();
  show("/studio/hill",phone);
  await screen.findByRole("button",{name:"Tap the face to replace"});
  const consent=await screen.findByRole("checkbox",{name:"Everyone shown agreed to this use"});
  expect(consent).not.toBeChecked();
  expect(button("Swap a face")).toBeDisabled();
  fireEvent.click(consent);
  await waitFor(()=>expect(button("Swap a face")).toBeEnabled());
  await press("Swap a face");
  await waitFor(()=>expect(stepsApi.render).toHaveBeenCalledOnce());
  expect(db.picture.steps[0]).toMatchObject(expected);
  expect(db.picture.steps[0]?.params).not.toHaveProperty("consent_affirmed");
  expect(vi.mocked(stepsApi.render).mock.calls[0]?.[3]).toBe(db.picture.steps[0]?.id);
});

it("preserves a live upstream edit when reversing the two roles",()=>{
  const result=reverseFaces({id:"swap",tool:"face_swap",reference_ref:"other",params:{target_point:"0.3,0.6"}},
    "original",{id:"old",tool:"adjust"});
  expect(result).toMatchObject({input_ref:"other",reference_step:"old",params:{source_point:"0.3,0.6",all_faces:false}});
});

it("accepts both photos from the device and clears only the replaced source marker",async()=>{
  const upload=vi.spyOn(stepsApi,"upload");
  show("/studio/new?tool=face_swap");
  await screen.findByRole("button",{name:"One of your photos"});
  for(const name of ["group","portrait","other"]){
    upload.mockResolvedValueOnce({ref:"out/"+name,width:800,height:400,mime:"image/png"});
    const picker=document.querySelector<HTMLInputElement>('.ts-panel input[type="file"][accept="image/*"]');
    if (!picker) throw new Error("Missing image picker");
    fireEvent.change(picker,{target:{files:[new File(["pixels"],name+".png",{type:"image/png"})]}});
    await waitFor(()=>expect(db.picture.steps[0]).toMatchObject(name==="group"?{input_ref:"out/group"}:{reference_ref:"out/"+name}));
    if(name==="group")fireEvent.keyDown(button("Tap the face to replace"),{key:"ArrowRight"});
    if(name==="portrait")fireEvent.keyDown(button("Tap a face to use"),{key:"ArrowLeft"});
  }
  expect(db.picture.steps[0]?.params?.target_point).toBe("0.51,0.5");
  expect(db.picture.steps[0]?.params?.source_point).toBeUndefined();
});
