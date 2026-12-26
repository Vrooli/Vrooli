"""Seed an empty, disposable owner library with the invented v4.1 reference photos."""
from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
from browser import API, requests

WORK = Path(__file__).resolve().parents[4] / ".vrooli/work/image-tools-redesign"
PICTURES = Path.home()/".vrooli/data/vrooli/web-studio/works/image-tools-redesign/img"

def request(method, path, **kwargs):
    r=requests.request(method, API+path, timeout=25, **kwargs)
    assert r.ok, (method, path, r.status_code, r.text[:450])
    return r.json() if r.content else {}

def seed(choose=None, albums=True, portraits=False):
    base="/library/libraries"
    assert not request("GET", base)["libraries"], "requires an empty library"
    lib=request("POST",base,json={"name":"Photos","timezone":"UTC"})["id"]
    base+="/"+lib
    folder=request("POST",base+"/folders",json={"label":"Phone uploads","settings":{
        "recursive":True,"preserve_hierarchy":True,"max_depth":0,"suggest_categories_on_import":False,"metadata_policy":"basic"}})
    data=(WORK/"pictures/photos.js").read_text()
    entries,_=json.JSONDecoder().raw_decode(data[data.index("{"):])
    def load(pair):
        index,key=pair
        row=entries[key]
        path=PICTURES/row["src"]
        name=row["t"].replace("/"," ")+".webp"
        date=row["d"]+"T13:%02d:%02dZ"%(59-index//60,59-index%60)
        asset=request("POST",base+"/import",files={"file":(name,path.read_bytes(),"image/webp")},
            data={"source_folder_id":folder["id"],"relative_path":key+"/"+name,"capture_time_utc":date,"source_modified_at":date})["asset"]["id"]
        if key in ("cliff","kofi-cook","dog-snow","beach"):
            request("PUT",base+"/assets/"+asset+"/review",json={"favorite":True,"rating":0,"note":"","review_state":"unreviewed"})
        return key,asset
    with ThreadPoolExecutor(max_workers=3) as pool:
        ids=dict(pool.map(load,enumerate(choose or entries)))
    if albums:
        for label,keys in [("The coast",["cliff","beach","kofi-beach","waves","lighthouse","harbour"]),
                            ("Chairs", [k for k in ids if k.startswith("c0")]),("Winter",["tree","dog-snow","snow","ines-snow"]),
                            ("At home",["soup","dough","kofi-cook","dog-bath"])]:
            assets=[ids[k] for k in keys if k in ids]
            if not assets:continue
            album=request("POST",base+"/albums",json={"label":label})
            request("POST",base+"/albums/"+album["id"]+"/assets",json={"asset_ids":assets})
        for who,keys in [("Mei",["mei","mei-boat","mei-boat2","mei-tea"]),("Ines",["ines","ines-snow","cliff","ines-dinner"]),
                         ("Kofi",["kofi","kofi-beach","kofi-cook","kofi-cook2"]),("Biscuit",["dog-snow","cliff","beach","dog-bath","dog-run","dog-run2","dog-run3"])]:
            assets=[ids[k] for k in keys if k in ids]
            if not assets:continue
            person=request("POST",base+"/subjects",json={"label":who,"kind":"pet" if who=="Biscuit" else "person"})
            request("POST",base+"/subjects/"+person["id"]+"/assets/batch",json={"asset_ids":assets})
            if portraits and keys[0] in ids:
                x,y,w,h={"Mei":(.27,.08,.46,.54),"Kofi":(.28,.11,.41,.55),
                    "Ines":(.29,.12,.43,.44),"Biscuit":(.37,.2,.25,.26)}[who]
                request("PUT",base+"/subjects/"+person["id"]+"/cover",json={
                    "asset_id":ids[keys[0]],"region":{"x":x,"y":y,"width":w,"height":h}})
        for key in ("kofi-beach","beach","dog-run","dog-run2","dog-run3"):
            if key in ids: request("POST",base+"/assets/"+ids[key]+"/tags",json={"label":"beach"})
        for key,tag in (("beach","Leash"), ("dog-run","Bin"), ("dog-run3","Sea")):
            if key in ids:
                request("POST",base+"/assets/"+ids[key]+"/tags",json={"label":tag})
    return lib,ids
