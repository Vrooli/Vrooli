import { renderWithProviders } from "./renderWithProviders";
import { requireElement } from "./requireElement";
import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Navigate, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, vi } from "vitest";
import { WorkspaceContext } from "../app/workspace";
import { stepsApi, type Picture } from "../api/steps";
import { photoLibraryClient } from "../api/photoLibrary";
import * as photos from "../photos/data";
import * as evidence from "../api/evidence";
import * as media from "../studio/media";
import { Destination } from "./Destination";
import { StudioPage, MakePage } from "../studio";

export const photo:photos.Photo = {
  id:"hill", library_id:"lib", sha256:"aa", blob_ref:"fixture", media_type:"image/png", format:"png",
  width:1200,height:800,orientation:1,size_bytes:2048,relative_path:"the-hill.png",location_count:1,imported_at:"2026-12-24",
};
export const version = {revision:"v1",created_at:"2026-12-26"};
export const original:Picture = {id:"p", photo_id:"hill",kind:"picture",title:"The hill",status:"draft",steps:[],versions:[version],...version};
export const user = userEvent.setup();
export const button = (name:string) => screen.getByRole("button",{name});
export const slider = (name:string) => screen.getByRole("slider",{name});
export const press = (name:string) => user.click(button(name));
export const show = (path="/studio/hill", phone=false, settings:Partial<{expert:boolean; guest:boolean; state:Record<string,unknown>}>={}) => {
  const workspace = {libraryId:"lib",phone,guest:settings.guest??false,expert:settings.expert??false,notify:vi.fn(),sendOut:vi.fn(),setExpert:vi.fn(),bringIn:vi.fn(),changeGuest:vi.fn()};
  renderWithProviders(<WorkspaceContext.Provider value={workspace}>
        <Routes>
          <Route path="/entry" element={<Navigate replace to={path} state={settings.state}/>}/>
          <Route path="/studio/:id" element={<StudioPage/>}/>
          <Route path="/make" element={<MakePage/>}/>
          <Route path="*" element={<Destination/>}/>
        </Routes>
    </WorkspaceContext.Provider>,{route:settings.state?"/entry":path});
  return workspace;
};

export const tap=(name:string|RegExp)=>fireEvent.click(screen.getByRole("button",{name}));
export const open=async(name:string|RegExp)=>fireEvent.click(await screen.findByRole("button",{name}));
export const sheet=()=>within(screen.getByRole("dialog"));
export const inSheet=(name:string|RegExp)=>fireEvent.click(sheet().getByRole("button",{name}));
export const menu=(name:string)=>{tap("Step options");inSheet(name);};
export const more=(name:string)=>{tap("More");inSheet(name);};

export function drawing() {
  vi.spyOn(media,"toPNG").mockResolvedValue(new Blob(["painted"]));
  vi.spyOn(stepsApi,"upload").mockResolvedValue({ref:"out/paint",width:1200,height:800,mime:"image/png"});
  return ()=>{
    const canvas=requireElement(document.querySelector(".ts-draw"),HTMLCanvasElement);
    vi.spyOn(canvas,"getBoundingClientRect").mockReturnValue(new DOMRect(0,0,600,400));
    canvas.setPointerCapture=vi.fn();
    fireEvent.pointerDown(canvas,{pointerId:1,clientX:125,clientY:60});
  };
}

// Each suite runs the real routes against an independent, disposable library.
export function setupStudio() {
  const db={picture:original};
  beforeEach(()=>{
    db.picture=original;
    vi.spyOn(HTMLCanvasElement.prototype,"getContext").mockReturnValue(null);
    if(!("showModal" in HTMLDialogElement.prototype))Object.defineProperties(HTMLDialogElement.prototype,{
      showModal:{configurable:true,value(this:HTMLDialogElement){this.open=true;}},
      close:{configurable:true,value(this:HTMLDialogElement){this.open=false;}},
    });
    vi.spyOn(photos,"getPhoto").mockResolvedValue(photo);
    const list={assets:[photo,{...photo,id:"two",relative_path:"Second.png"}],next_cursor:""};
    vi.spyOn(photoLibraryClient,"listAssetSubjects").mockResolvedValue({subjects:[]});
    vi.spyOn(photoLibraryClient,"listFaceDetections").mockResolvedValue({faces:[],imported_evidence:[],imported_evidence_truncated:false});
    vi.spyOn(photoLibraryClient,"listPetDetections").mockResolvedValue({detections:[],imported_evidence:[],imported_evidence_truncated:false});
    vi.spyOn(photoLibraryClient,"listSubjects").mockResolvedValue({subjects:[]});
    vi.spyOn(evidence,"listAdapters").mockResolvedValue([]);
    vi.spyOn(evidence,"getEvidence").mockResolvedValue({model_id:"",reason:"",estimated_seconds:0,picks:0,wins:0});
    vi.stubGlobal("fetch",vi.fn((url:unknown)=>Promise.resolve(Response.json(String(url).endsWith("/license") ? {enabled:false,batch:true} : String(url).includes("/assets?")?list:{candidates:[],selectedId:""}))));
    const img=new Image(1200,800);
    Object.defineProperties(img,{naturalWidth:{value:1200},naturalHeight:{value:800}});
    vi.spyOn(media,"loadImage").mockResolvedValue(img);
    vi.spyOn(media,"sample").mockReturnValue({dark:true,monochrome:false});
    vi.spyOn(stepsApi,"preview").mockResolvedValue(new Blob(["bytes"]));
    vi.spyOn(stepsApi,"list").mockImplementation(filters=>Promise.resolve(filters?.kind==="picture"?[db.picture]:[]));
    vi.spyOn(stepsApi,"load").mockImplementation(()=>Promise.resolve(db.picture));
    vi.spyOn(stepsApi,"create").mockResolvedValue(original);
    vi.spyOn(stepsApi,"update").mockImplementation((_id,input)=>{
      db.picture={...db.picture,...input,revision:"v2",status:"draft",versions:[version,{...version,revision:"v2"}]};
      return Promise.resolve(db.picture);
    });
    vi.spyOn(stepsApi,"render").mockImplementation(()=>{
      const ref="out/result.png";
      db.picture={...db.picture,steps:db.picture.steps.map(s=>({...s,result_ref:ref})),result_ref:ref,status:"completed"};
      return Promise.resolve(db.picture);
    });
    vi.spyOn(stepsApi,"restore").mockResolvedValue(original);
  });
  afterEach(()=>{
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });
  return db;
}
