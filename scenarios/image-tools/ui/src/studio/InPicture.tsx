import { Pen, UserRoundMinus } from "lucide-react";
import { photoLibraryClient as library, type PhotoFaceDetection, type PhotoPetDetection } from "../api/photoLibrary";
import { useLibraryData } from "../photos/data";
import { Portrait } from "./Portrait";
import { Preview } from "./Preview";
import type { Editor } from "./useEditor";

type Box = PhotoFaceDetection | PhotoPetDetection;

function Region({editor:e,box}:{editor:Editor;box:Box}) {
  const name=box.subject_label || ("label" in box ? e.tr(box.label) : e.tr("Person"));
  const {x,y,width,height}=box;
  const point={x:x+width/2,y:y+height/2};
  return <button onClick={()=>void e.tap(point.x,point.y,name)}>
    <Portrait id={box.asset_id} region={box}/>{name}
  </button>;
}

// Read only boxes that already exist in the library. A name assigned to a
// whole picture has no geometry, so ask the owner where to start the mask.
export function InPicture({editor:e}:{editor:Editor}) {
  const {tr}=e;
  const id=e.source.photo_id??"";
  const known=!!id && !e.guest && e.current===e.original;
  const subjects=useLibraryData("subjects/"+id,k=>library.listAssetSubjects(k,id),known);
  const covers=useLibraryData("subjects", library.listSubjects,known);
  const faces=useLibraryData("faces/"+id,k=>library.listFaceDetections(k,id),known);
  const pets=useLibraryData("pets/"+id,k=>library.listPetDetections(k,id),known);
  const boxes:Box[]=known?[...(faces.data?.faces??[]),...(pets.data?.detections??[])]:[];
  const others=subjects.data?.subjects.filter(s=>!boxes.some(box=>box.subject_id===s.id))
    .map(s=>covers.data?.subjects.find(cover=>cover.id===s.id) ?? s);
  const unknown=known && faces.data?.faces.find(face=>!face.subject_id);
  const things=known ? e.opening.photo?.things??[] : [];
  return <div className="ts-section">
    <h3>{tr("In it")}</h3>
    <div className="ts-in">
      {boxes.map(box=><Region key={box.id} box={box} editor={e}/>)}
      {known && others?.map(s=><button key={s.id} onClick={()=>e.locate(s.label)}>
        <Portrait id={s.cover_asset_id || id} region={s.cover_region}/>{s.label}
      </button>)}
      {things.map(label=><button key={label} onClick={()=>e.locate(label)}><i><Preview source={e.current}/></i>{tr(label)}</button>)}
      {!boxes.length && (!others?.length || !known) && <button onClick={()=>void e.tap()}><i><Preview source={e.current}/></i>{tr("Subject")}</button>}
      {e.steps.filter(s=>s.mask_ref).map((s,i)=><button key={s.id} onClick={()=>e.chooseArea({ref:s.mask_ref ?? "",name:tr("Area")+" "+String(i+1)})}>
        <i><Preview source={s.mask_ref ?? ""}/></i>{tr("Area")} {i+1}</button>)}
      <button onClick={()=>e.brush()}><i><Pen size={15}/></i>{tr("Paint an area")}</button>
    </div>
    {unknown && <button className="ts-pick" onClick={()=>void e.tap(unknown.x+unknown.width/2,unknown.y+unknown.height/2,tr("Person"),true)}>
      <UserRoundMinus size={17}/>{tr("Remove someone")}
    </button>}
  </div>;
}
