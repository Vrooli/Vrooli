import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ArrowUp, ChevronRight, Folder, Home } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { filePreviewClient } from "../../api/filePreview";

interface Props {
  local: boolean;
  current: string;
  recent: string[];
  choose: (path: string) => void;
}

export function ProjectPicker({ local, current, recent, choose }: Props) {
  const [path, setPath] = useState(current);
  const [manual, setManual] = useState(current);
  const [search, setSearch] = useState("");
  const {data, isLoading, isError, refetch} = useQuery({
    queryKey: ["launcher-project-folders", path],
    queryFn: ({signal}) => filePreviewClient.listProjectFolders({path}, {signal}),
    enabled: local,
    retry: false,
    gcTime: 0,
  });
  const visit = (next: string) => { setPath(next); setSearch(""); };
  const folders = (data?.folders ?? []).filter(name => name.toLowerCase().includes(search.toLowerCase()))
    .sort((a,b) => a.localeCompare(b, undefined, {numeric:true}));
  const [count,setCount] = useState(60);
  return <div className="grid min-w-0 gap-4">
    {local && <>
      <div className="flex items-center gap-3">
        <button type="button" aria-label="Home folder" className="grid size-11 shrink-0 place-items-center rounded-lg bg-wc-surface-input" onClick={() => visit("")}><Home className="size-5" /></button>
        <span className="min-w-0 flex-1 break-all text-sm font-medium" dir="auto">{data?.path || path || "Home"}</span>
        {data?.parent && <button type="button" aria-label="Parent folder" className="grid size-11 shrink-0 place-items-center rounded-lg bg-wc-surface-input" onClick={() => visit(data.parent)}><ArrowUp className="size-5" /></button>}
      </div>
      {isLoading && <p role="status">Loading folders…</p>}
      {isError && <div role="alert" className="text-sm">Couldn’t browse this folder. Try Home or enter a path. <button className="min-h-11 text-wc-accent" onClick={() => void refetch()}>Retry</button></div>}
      {data && <>
        {data.folders.length > 6 && <Input aria-label="Filter folders" placeholder="Filter folders" value={search} onChange={e=>setSearch(e.target.value)} />}
        <div key={path} className="max-h-[33dvh] overflow-y-auto overscroll-contain">
          {folders.slice(0,count).map(name => <button type="button" key={name}
            className="flex min-h-12 w-full items-center gap-3 rounded-lg px-2 py-2 text-start text-sm hover:bg-wc-surface-input"
            onClick={() => visit(data.path + (data.path.includes("\\") ? "\\" : "/") + name)}>
            <Folder className="size-5 shrink-0 text-wc-accent" /><bdi className="min-w-0 flex-1 break-all">{name}</bdi><ChevronRight className="size-4 shrink-0" />
          </button>)}
          {!folders.length && <p className="py-3 text-center text-sm text-wc-text-muted">{search ? "No matching folders" : "No subfolders"}</p>}
          {count < folders.length && <Button variant="ghost" onClick={() => setCount(count+60)}>Show more</Button>}
          {data.truncated && <p>Some folders are omitted. Enter a path to open one.</p>}
        </div>
        <Button size="lg" onClick={() => choose(data.path)}>Use this folder</Button>
      </>}
    </>}
    {recent.length > 0 && <div><h3 className="text-sm font-semibold">Recent folders</h3>
      {recent.slice(0,5).map(item => <button key={item} className="block min-h-11 w-full break-all text-start text-sm" onClick={() => choose(item)}>{item}</button>)}
    </div>}
    <details open={!local}>
      <summary className="cursor-pointer py-3 text-sm text-wc-text-secondary">Enter a folder path</summary>
      <div className="grid gap-3">
        {!local && <p className="text-sm text-wc-text-muted">Choose a recent folder or enter a path on the remote machine.</p>}
        <Input aria-label="Working directory" data-testid="launcher-working-dir" value={manual} onChange={e => setManual(e.target.value)} />
        <Button variant="secondary" disabled={!manual.trim()} onClick={() => choose(manual.trim())}>Use path</Button>
      </div>
    </details>
    <Button variant="ghost" onClick={() => choose("")}>Use default folder</Button>
  </div>;
}
