import { fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { stepsApi } from "../api/steps";
import { button, inSheet, open, original, setupStudio, sheet, show, tap } from "../test-utils/studio";
import { centered, dragFrame, frameOf } from "./crop";
import * as media from "./media";

const db=setupStudio();
const size={width:600,height:400};

it("never submits a fallback-size crop while the uploaded photo is still decoding",async()=>{
  const image=new Image();
  Object.defineProperties(image,{naturalWidth:{value:640},naturalHeight:{value:480}});
  let finish:()=>void=()=>undefined;
  vi.mocked(media.loadImage).mockReturnValueOnce(new Promise(resolve=>{finish=()=>resolve(image);})).mockResolvedValue(image);
  show("/studio/new?input=out%2Fcup.png");
  const crop=await screen.findByRole("button",{name:"Crop"});
  expect(crop).toBeDisabled();
  expect(stepsApi.update).not.toHaveBeenCalled();
  finish();
  await waitFor(()=>expect(crop).toBeEnabled());
  tap("Crop");
  await waitFor(()=>expect(db.picture.steps[0]?.params).toMatchObject({width:640,height:480}));
});

it("bounds each crop corner in source pixels, including a gravity-anchored version",()=>{
  const square=centered(size,1);
  expect(square).toEqual({x:100,y:0,width:400,height:400});
  expect(frameOf({gravity:"bottom-right",width:400,height:300},size)).toEqual({x:200,y:100,width:400,height:300});
  expect(dragFrame(square,size,"move",320,-5)).toEqual({...square,x:200});
  expect(dragFrame(square,size,"nw",30,45)).toEqual({x:130,y:45,width:370,height:355});
  expect(dragFrame(square,size,"se",101,-1000)).toEqual({x:100,y:0,width:500,height:1});
  expect(dragFrame(square,size,"sw",-1000,-2)).toEqual({x:0,y:0,width:500,height:398});
  expect(dragFrame(square,size,"ne",10,10)).toEqual({x:100,y:10,width:410,height:390});
});

it("sizes a crop against the previous result, previews changes by keyboard and commits once",async()=>{
  const resized=new Image();
  Object.defineProperties(resized,{naturalWidth:{value:600},naturalHeight:{value:400}});
  vi.mocked(media.loadImage).mockResolvedValue(resized);
  db.picture={...original,steps:[
    {id:"a",tool:"resize",result_ref:"out/small"},
    {id:"b",tool:"crop",params:{width:300,height:300,x:0,y:0}},
  ]};
  show();
  await open(/^2 · /);
  await open("Frame the crop");
  inSheet("1:1");
  fireEvent.keyDown(sheet().getByRole("button",{name:"Move the crop"}),{key:"ArrowRight",shiftKey:true});
  fireEvent.keyDown(sheet().getByRole("button",{name:"Resize from bottom right"}),{key:"ArrowUp"});
  expect(stepsApi.update).not.toHaveBeenCalled();
  fireEvent.keyDown(document.body,{ctrlKey:true,key:"z"});
  expect(stepsApi.restore).not.toHaveBeenCalled();
  inSheet("Use this crop");
  expect(screen.queryByRole("dialog")).toBeNull();
  await waitFor(()=>expect(db.picture.steps[1]?.params).toMatchObject({width:400,height:399,x:110,y:0}));
  await open("Frame the crop");
  inSheet("As taken");
  inSheet("Cancel");
  expect(button("Frame the crop")).toBeVisible();
  expect(stepsApi.update).toHaveBeenCalledTimes(1);
});
