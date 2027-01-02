import { useState, type ReactElement } from "react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders, requireElement } from "../test-utils";
import { WorkspaceContext } from "../app/workspace";
import { stepsApi, type Step } from "../api/steps";
import { BrushCard, BrushSurface } from "./Brush";
import { newPaint } from "./paint";
import { sample, toPNG, mediaBytes, mediaUrl, loadImage } from "./media";
import { Preview } from "./Preview";
import { SettingsList } from "./SettingsList";
import { PhotoPicker } from "./PhotoPicker";
import type { Photo } from "../photos/data";

function show(content:ReactElement) {
  const workspace={libraryId:"l",expert:false,phone:false,guest:false,changeGuest:vi.fn(),
    bringIn:vi.fn(),notify:vi.fn(),sendOut:vi.fn(),setExpert:vi.fn()};
  return {...renderWithProviders(content,{extraProviders:children=>
    <WorkspaceContext.Provider value={workspace}>{children}</WorkspaceContext.Provider>}),workspace};
}
const click=(name:string)=>fireEvent.click(screen.getByRole("button",{name}));
const imageFile=new Blob(["picked pixels"],{type:"image/png"});
function fakePixels(...rgba:number[]) {
  const data=new Uint8ClampedArray(rgba);
  const context={
    fillRect:vi.fn(),beginPath:vi.fn(),stroke:vi.fn(),lineTo:vi.fn(),drawImage:vi.fn(),
    arc:vi.fn(),fill:vi.fn(),moveTo:vi.fn(),
    getImageData:vi.fn(()=>({data})),createImageData:vi.fn(()=>({data:new Uint8ClampedArray(data.length)})),
    putImageData:vi.fn(),globalCompositeOperation:"",strokeStyle:"",lineWidth:0,
  };
  vi.spyOn(HTMLCanvasElement.prototype,"getContext").mockReturnValue(context as unknown as CanvasRenderingContext2D);
  const encode=vi.spyOn(HTMLCanvasElement.prototype,"toBlob").mockImplementation(cb=>cb(imageFile));
  return Object.assign(context,{encode});
}
const decode=vi.fn(()=>Promise.resolve());
beforeEach(()=>{
  const Constructor=window.Image;
  vi.stubGlobal("Image",Object.assign(function testImage(){
    const image=new Constructor();
    image.decode=decode;
    return image;
  },{prototype:Constructor.prototype}));
});
afterEach(()=>{vi.restoreAllMocks();vi.unstubAllGlobals();});

it("fetches fresh input bytes, preserves library paths, decodes before display and explains read errors",async()=>{
  const fetcher=vi.fn().mockResolvedValueOnce({ok:true,blob:()=>Promise.resolve(imageFile)}).mockResolvedValueOnce({ok:false});
  vi.stubGlobal("fetch",fetcher);
  const original=mediaUrl("l","library:p");
  expect(mediaUrl("l","library:p",true)).toContain("/p/thumbnail");
  expect(await mediaBytes(original)).toBe(imageFile);
  expect(fetcher).toHaveBeenCalledWith(original,{cache:"no-store"});
  const image=await loadImage(original);
  expect(image.src).toContain("/l/assets/p");
  expect(decode).toHaveBeenCalled();
  await expect(mediaBytes(original)).rejects.toThrow(/steps are safe/);
  vi.spyOn(HTMLCanvasElement.prototype,"toBlob").mockImplementation(cb=>cb(null));
  await expect(toPNG(document.createElement("canvas"))).rejects.toThrow(/Could not draw/);
});

it("weights the idea shelf by visible pixels only, ignoring transparent backgrounds",()=>{
  const pixels=fakePixels(43,45,47,255,240,90,130,0);
  const photo=new Image();
  expect(sample(photo)).toEqual({dark:true,monochrome:true});
  pixels.getImageData.mockReturnValue({data:Uint8ClampedArray.of(232,190,18,255)});
  expect(sample(photo)).toEqual({dark:false,monochrome:false});
  pixels.getImageData.mockReturnValue({data:Uint8ClampedArray.of(0,0,0,0)});
  expect(sample(photo)).toBeUndefined();
  vi.spyOn(HTMLCanvasElement.prototype,"getContext").mockReturnValue(null);
  expect(sample(photo)).toBeUndefined();
});

function PaintSurface({sketch,done}:{sketch?:boolean;done:(ref:string)=>void}) {
  const [paint,change]=useState(newPaint(sketch?undefined:"out/earlier",sketch));
  const shared={paint,change,size:{width:3600,height:2400}};
  return <><BrushSurface {...shared}/><BrushCard {...shared} done={done}/></>;
}
function stroke() {
  const canvas=requireElement(document.querySelector("canvas"), HTMLCanvasElement);
  canvas.setPointerCapture=vi.fn();
  canvas.hasPointerCapture=vi.fn((id:number)=>id===1);
  vi.spyOn(canvas,"getBoundingClientRect").mockReturnValue(new DOMRect(0,0,360,240));
  fireEvent.pointerDown(canvas,{pointerId:1,clientX:18,clientY:24});
  fireEvent.pointerMove(canvas,{pointerId:2,clientX:99,clientY:99});
  fireEvent.pointerMove(canvas,{pointerId:1,clientX:90,clientY:120});
  return canvas;
}

it("paints at display scale and uploads the full-size corrected mask after invert, erase and undo",async()=>{
  const ctx=fakePixels();
  const done=vi.fn();
  const upload=vi.spyOn(stepsApi,"upload").mockResolvedValue({ref:"out/new",width:3600,height:2400,mime:"image/png"});
  show(<PaintSurface done={done}/>);
  await waitFor(()=>expect(ctx.drawImage).toHaveBeenCalled());
  fireEvent.change(screen.getByRole("slider",{name:"Brush size"}),{target:{value:24}});
  const canvas=stroke();
  expect([canvas.width,canvas.height]).toEqual([1800,1200]);
  expect(ctx.lineTo).toHaveBeenLastCalledWith(450,600);
  expect(ctx.strokeStyle).toBe("#fff");
  click("Everything else");
  expect(ctx.globalCompositeOperation).toBe("source-over");
  click("Undo");
  click("Rub out");
  stroke();
  expect(ctx.strokeStyle).toBe("#000");
  click("Paint");
  click("Use this area");
  await waitFor(()=>expect(done).toHaveBeenCalledWith("out/new"));
  expect(ctx.lineTo).toHaveBeenLastCalledWith(900,1200);
  expect(ctx.lineWidth).toBe(240);
  expect(upload).toHaveBeenCalledWith(imageFile,expect.any(AbortSignal));
  expect(ctx.encode).toHaveBeenCalledWith(expect.any(Function),"image/png");
});

it("lets a failed sketch upload retry the same marks",async()=>{
  const ctx=fakePixels();
  const done=vi.fn();
  vi.spyOn(stepsApi,"upload").mockRejectedValueOnce(new Error("Offline"))
    .mockResolvedValue({ref:"out/sketch",width:3600,height:2400,mime:"image/png"});
  show(<PaintSurface sketch done={done}/>);
  expect(screen.getByRole("button",{name:"Use this sketch"})).toBeDisabled();
  stroke();
  expect(ctx.strokeStyle).toBe("#000");
  click("Use this sketch");
  expect(await screen.findByRole("alert")).toHaveTextContent("Offline");
  click("Use this sketch");
  await waitFor(()=>expect(done).toHaveBeenCalledWith("out/sketch"));
});

it("reuses the original preview bytes when a second slider gesture arrives",()=>{
  const ctx=fakePixels(10,20,30,255);
  const step=(brightness:number):Step=>({id:"light",tool:"adjust",params:{brightness},mask_ref:"out/area"});
  const next=(brightness:number)=><Preview source="library:p" step={step(brightness)} size={1024}/>;
  const {rerender}=show(next(10));
  const image=requireElement(document.querySelector("canvas img"),HTMLImageElement);
  Object.defineProperties(image,{naturalWidth:{value:2000},naturalHeight:{value:1200},complete:{value:true}});
  fireEvent.load(image);
  expect(ctx.drawImage).toHaveBeenCalledWith(image,0,0,640,384);
  rerender(next(10));
  rerender(next(20));
  expect(ctx.drawImage).toHaveBeenCalledTimes(1);
  expect(ctx.putImageData).toHaveBeenCalledTimes(2);
  expect(ctx.putImageData).toHaveBeenLastCalledWith({data:Uint8ClampedArray.of(61,71,81,255)},0,0);
  expect(document.querySelector(".ts-masked")?.getAttribute("style")).toContain("area");
});

it("places a crop without stretching and restores the original on invalid bounds",()=>{
  const crop=(x:number)=><Preview source="out/start" size={1024} step={{id:"c",tool:"crop",params:{x,y:100,width:400,height:400}}}/>;
  const {rerender}=show(crop(200));
  const image=requireElement(document.querySelector("img"),HTMLImageElement);
  Object.defineProperties(image,{naturalWidth:{value:1200},naturalHeight:{value:800}});
  fireEvent.load(image);
  expect(image).toHaveStyle({left:"-50%",top:"-25%",width:"300%",height:"200%"});
  rerender(crop(900));
  expect(image.style.left).toBe("");
  rerender(<Preview source=""/>);
  expect(document.querySelector("img")).toBeNull();
});

it("revokes an operation thumbnail on replacement and substitutes an icon for a failed preview",async()=>{
  const send=vi.fn().mockResolvedValueOnce(new Response("ok")).mockResolvedValueOnce(new Response("invalid",{status:422}));
  const revoke=vi.spyOn(URL,"revokeObjectURL");
  vi.stubGlobal("fetch",send);
  const tile=(width:number)=><Preview source="library:pic" step={{id:"r",tool:"resize",params:{width}}}/>;
  const {rerender}=show(tile(100));
  await waitFor(()=>expect(document.querySelector("img")?.src).toMatch(/^blob:/));
  expect(send).toHaveBeenCalledWith(expect.stringMatching(/steps\/preview$/),expect.objectContaining({
    method:"POST",body:expect.stringMatching(/"max_edge":256/)}));
  rerender(tile(135));
  await waitFor(()=>expect(document.querySelector("svg")).not.toBeNull());
  expect(revoke).toHaveBeenCalledOnce();
  rerender(<Preview source="library:pic" step={{id:"f",tool:"filter",params:{filter:"invert"}}}/>);
  expect(document.querySelector("img")?.style.filter).toBe("invert(1)");
});

it("sends typed settings with defaults, units and exact wire values",()=>{
  const change=vi.fn();
  show(<SettingsList onChange={change} values={{colour:"invalid",n:"",toggle:true,raw:{}}}
    settings={[
      {id:"n",name:"Number",type:"number",default:8,unit:"px"},
      {id:"toggle",name:"Enabled",type:"switch",default:false},
      {id:"anchor",name:"Position",type:"pos",default:"center"},
      {id:"colour",name:"Tint",type:"colour",default:"#123456"},
      {id:"raw",name:"Words",type:"text",default:""},
      {id:"amount",name:"Level",type:"slider",min:0,max:10,default:4},
    ]}/>);
  const number=screen.getByRole("spinbutton",{name:"Number"});
  fireEvent.change(number,{target:{value:"42"}});
  fireEvent.blur(number);
  fireEvent.click(screen.getByRole("checkbox"));
  fireEvent.click(screen.getByRole("radio",{name:"Top-right"}));
  const tint=screen.getByLabelText(/Tint/);
  expect(tint).toHaveValue("#000000");
  fireEvent.change(tint,{target:{value:"#ff22ee"}});
  fireEvent.change(screen.getByRole("textbox"),{target:{value:"hello"}});
  fireEvent.doubleClick(screen.getByRole("slider"));
  expect(change.mock.calls).toEqual([["n",42],["toggle",false],["anchor","top-right"],["colour","#ff22ee"],["raw","hello"],["amount",4]]);
});

function pick(multiple=true) {
  Object.defineProperties(HTMLDialogElement.prototype,{
    showModal:{configurable:true,value(this:HTMLDialogElement){this.open=true;}},
    close:{configurable:true,value(this:HTMLDialogElement){this.open=false;}},
  });
  const choose=vi.fn(),close=vi.fn();
  const result=show(<PhotoPicker choose={choose} onClose={close} multiple={multiple} omit="omit" restrict={["omit","one","two","held","clip"]}/>);
  return {...result,choose,close};
}
function photo(id:string, fields:Partial<Photo>={}):Photo {
  return {id,library_id:"l",sha256:"a",blob_ref:id,media_type:"image/png",format:"png",
    width:100,height:80,orientation:1,size_bytes:14,relative_path:id+".png",location_count:1,imported_at:"2026-12-24",...fields};
}

it("reads all matching pages for All, excluding the source, movies and hidden or unlisted photos",async()=>{
  const fetcher=vi.fn((url:string)=>Promise.resolve(Response.json(url.includes("cursor=next")?
    {assets:[photo("two")],next_cursor:""} :
    {assets:[photo("one"),photo("omit"),photo("else"),photo("clip",{media_type:"video/mp4"}),photo("held",{cover:true})],next_cursor:"next"})));
  vi.stubGlobal("fetch",fetcher);
  const {choose}=pick();
  await screen.findByRole("button",{name:"one"});
  const img=screen.getByRole("img",{name:"one"});
  fireEvent.error(img);
  expect(img.getAttribute("src")).toMatch(/assets\/one$/);
  fireEvent.error(img);
  click("All");
  await screen.findByText(/2 chosen/);
  click("Choose");
  expect(choose).toHaveBeenCalledWith(["one","two"]);
  click("Show this photo");
  click("held");
  click("one");
  click("Show more");
  await screen.findByRole("button",{name:"two"});
  click("Choose");
  expect(choose).toHaveBeenLastCalledWith(["two","held"]);
  fireEvent.change(screen.getByRole("searchbox"),{target:{value:"deep sky"}});
  await waitFor(()=>expect(fetcher).toHaveBeenCalledWith(expect.stringContaining("q=deep+sky"),expect.anything()));
});

it("shows a second-page error without picking partial results",async()=>{
  vi.stubGlobal("fetch",vi.fn().mockResolvedValueOnce(Response.json({assets:[photo("one")],next_cursor:"next"}))
    .mockResolvedValueOnce(Response.json({message:"Connection lost"},{status:503})));
  pick();
  await screen.findByRole("button",{name:"one"});
  click("All");
  expect(await screen.findByRole("alert")).toHaveTextContent("Connection lost");
  expect(screen.getByRole("button",{name:"Choose"})).toBeDisabled();
});

it("lets an owner bring in missing photos, or choose a single image",async()=>{
  vi.stubGlobal("fetch",vi.fn().mockResolvedValueOnce(Response.json({assets:[],next_cursor:""}))
    .mockResolvedValueOnce(Response.json({assets:[photo("one")],next_cursor:""})));
  const {workspace,close,choose}=pick(false);
  fireEvent.click(await screen.findByRole("button",{name:"Bring in photos"}));
  expect(workspace.bringIn).toHaveBeenCalled();
  expect(close).toHaveBeenCalled();
  fireEvent.change(screen.getByRole("searchbox"),{target:{value:"mountain"}});
  fireEvent.click(await screen.findByRole("button",{name:"one"}));
  expect(choose).toHaveBeenCalledWith(["one"]);
});

it("coalesces a burst of full-size edits and cancels obsolete server work",async()=>{
  const send=vi.spyOn(stepsApi,"preview").mockImplementation(()=>new Promise<Blob>(()=>{}));
  const tile=(width:number)=><Preview source="library:pic" size={1024} step={{id:"r",tool:"resize",params:{width}}}/>;
  const {rerender,unmount}=show(tile(100));
  for(let width=101;width<=120;width++) rerender(tile(width));
  await waitFor(()=>expect(send).toHaveBeenCalledOnce());
  expect(send.mock.calls[0]?.[1].params).toMatchObject({width:120});
  const signal=send.mock.calls[0]?.[3];
  expect(signal?.aborted).toBe(false);
  rerender(tile(130));
  expect(signal?.aborted).toBe(true);
  await waitFor(()=>expect(send).toHaveBeenCalledTimes(2));
  unmount();
  expect(send.mock.calls[1]?.[3]?.aborted).toBe(true);
});
