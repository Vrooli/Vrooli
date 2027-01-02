import { useEffect, useId, useRef, useState } from "react";
import {
  ArrowUpRight, BriefcaseBusiness, CircleDollarSign, Clock3, FolderPlus, Globe, HardDrive,
  Image as Photo, KeyRound, LockKeyhole, Monitor, PanelsTopLeft, Search, SlidersHorizontal, Sparkles, Wand2,
} from "lucide-react";
import { tools } from "../api/tools.generated";
import { useLicense } from "../api/license";
import { Sheet } from "./controls";
import { useGo } from "./navigation";
import { useWords } from "./words";
import { useWorkspace } from "./workspace";
import "./quick-actions.css";

export default function QuickActions({ close }: { close: () => void }) {
  const w = useWords();
  const { bringIn, libraryId } = useWorkspace();
  const { data: license } = useLicense();
  const go = useGo();
  const id = useId();
  const [query, setQuery] = useState("");
  const [selected, select] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const items = [
    { name: "Bring photos in", Icon: FolderPlus, to: "" },
    { name: "Make", Icon: Sparkles, to: "/make" },
    { name: "Models", Icon: HardDrive, to: "/toolkit?tab=models" },
    { name: "Activity", Icon: Clock3, to: "/activity" },
    { name: "Spending", Icon: CircleDollarSign, to: "/computer#spending" },
    { name: "Appearance", Icon: Monitor, to: "/settings#appearance", note: "Language" },
    { name: "Who can open your library", Icon: LockKeyhole, to: "/settings#privacy", note: "Guest view" },
    ...(libraryId ? [{ name: "Folders", Icon: Photo, to: "/settings#library", note: "A safe copy" }] : []),
    ...(license?.enabled ? [{ name: "Household license", Icon: KeyRound, to: "/settings#household" }] : []),
    { name: "Send online", Icon: Globe, to: "/settings#online" },
    { name: "What may be made", Icon: SlidersHorizontal, to: "/settings#permissions", note: "Selling" },
    { name: "Other apps", Icon: PanelsTopLeft, to: "/settings#apps" },
    { name: "Your tools", Icon: BriefcaseBusiness, to: "/toolkit?tab=mine" },
    { name: "Learned", Icon: BriefcaseBusiness, to: "/toolkit?tab=learned" },
    { name: "This computer", Icon: Monitor, to: "/computer" },
    { name: "Collections", Icon: PanelsTopLeft, to: "/collections" },
    { name: "Photos", Icon: Photo, to: "/" },
  ];
  const term = query.trim().toLocaleLowerCase();
  const matches = term ? [
    ...items.filter(item => [w(item.name), item.name, w(item.note || "")].join(" ").toLocaleLowerCase().includes(term)),
    ...tools.filter(tool => [w(tool.name), w(tool.line), tool.name, tool.id].join(" ").toLocaleLowerCase().includes(term))
      .map(tool => ({ name: tool.name, Icon: Wand2, to: "/toolkit?tool=" + encodeURIComponent(tool.id), note: tool.line })),
  ] : items;
  const current = matches[selected] ?? matches[0];
  const pick = (to: string) => {
    close();
    if (to) go(to);
    else bringIn();
  };
  useEffect(() => input.current?.focus(), []);
  useEffect(() => {
    document.getElementById(id + String(selected))?.scrollIntoView({ block: "nearest" });
  }, [id, selected, query]);
  return (
    <Sheet title={w("Quick actions")} onClose={close}>
      <div className="tz-actions">
        <label className="find">
          <Search size={18} />
          <input ref={input} role="combobox" autoComplete="off" value={query}
            aria-label={w("Find a tool or setting")} placeholder={w("Find a tool or setting")}
            aria-controls={id} aria-expanded="true" aria-autocomplete="list"
            aria-activedescendant={current ? id + String(selected) : undefined}
            onChange={event => { select(0); setQuery(event.target.value); }}
            onKeyDown={event => {
              if (event.nativeEvent.isComposing || !current) return;
              if (event.key === "Enter") {
                event.preventDefault();
                pick(current.to);
              }
              if (event.key === "ArrowDown" || event.key === "ArrowUp") {
                event.preventDefault();
                select((selected + (event.key === "ArrowDown" ? 1 : -1) + matches.length) % matches.length);
              }
            }} />
        </label>
        <div role="listbox" id={id} aria-label={w("Quick actions")}>
          {matches.map(({ name, note, to, Icon }, index) => (
            <button type="button" role="option" aria-selected={index === selected} id={id + String(index)} tabIndex={-1}
              key={to} onClick={() => pick(to)}>
              <Icon size={19} />
              <span>{w(name)}{note && <small>{w(note)}</small>}</span>
              <ArrowUpRight size={16} />
            </button>
          ))}
        </div>
        {!current && <p role="status">{w("No matches. Try a tool name or a setting.")}</p>}
      </div>
    </Sheet>
  );
}
