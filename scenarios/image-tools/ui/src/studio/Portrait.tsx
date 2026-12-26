import { useState } from "react";
import { photoLibraryClient, type PhotoSubject } from "../api/photoLibrary";
import { useWorkspace } from "../app/workspace";
import { photoUrl, useLibraryData } from "../photos/data";
import { useWords } from "../app/words";
import { useStyles } from "./useMaker";
import { portrait } from "../photos/portrait";

export function Portrait({id,region}:{id:string;region?:PhotoSubject["cover_region"]}) {
  const {libraryId}=useWorkspace();
  const [size,measure]=useState<[number,number]>([0,0]);
  return <i className="ts-portrait">
    <img alt="" src={photoUrl(libraryId,id,true)}
      onLoad={ev=>measure([ev.currentTarget.naturalWidth,ev.currentTarget.naturalHeight])}
      style={portrait(region,size[0],size[1])}/>
  </i>;
}

export function KnownThings({choose,adapter}:{choose:(photoId:string)=>void; adapter?:(id:string)=>void}) {
  const tr = useWords();
  const {guest} = useWorkspace();
  const subjects = useLibraryData("subjects", photoLibraryClient.listSubjects,!guest);
  const adapters = useStyles();
  const learned = adapter ? adapters.data?.filter(a=>a.enabled && a.ready && a.install?.installed && a.kind==="lora") ?? [] : [];
  const people=subjects.data?.subjects.filter(s=>s.cover_asset_id).sort((a,b)=>Number(b.kind==="pet")-Number(a.kind==="pet"));
  if (!people?.length && !learned.length) return null;
  return <section className="tm-known">
    <h3>{tr("With someone or something it knows")}</h3>
    <div>{people?.map(({id,label,cover_asset_id:ref,cover_region})=>ref &&
        <button key={id} onClick={()=>choose(ref)}><Portrait id={ref} region={cover_region}/>{label}</button>)}
      {learned.map(a=><button key={a.id} onClick={()=>adapter?.(a.id)}><span>{a.name.slice(0,1)}</span>{a.name}</button>)}
    </div>
  </section>;
}

