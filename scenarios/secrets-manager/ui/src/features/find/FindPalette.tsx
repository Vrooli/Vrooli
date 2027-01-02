import { useEffect, useMemo, useState } from "react";
import { Search } from "lucide-react";
import type { VaultItem } from "../../lib/passwordManagerApi";
import { searchFind, type FindResult } from "./find";

// The design's Find sheet: open from anywhere, type and the star narrows, the
// arrow keys move, Enter acts (open a login, or go to a page), Escape closes.
export function FindPalette({ open, items, onClose, onPickLogin, onPickPage }: {
  open: boolean;
  items: VaultItem[];
  onClose: () => void;
  onPickLogin: (id: string) => void;
  onPickPage: (page: string) => void;
}) {
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const results = useMemo(() => searchFind(query, items), [query, items]);

  useEffect(() => { if (open) { setQuery(""); setActive(0); } }, [open]);
  useEffect(() => { if (active >= results.length) setActive(results.length === 0 ? 0 : results.length - 1); }, [results.length, active]);

  if (!open) {
    return null;
  }
  const pick = (result: FindResult | undefined) => {
    if (!result) return;
    if (result.kind === "login") onPickLogin(result.id);
    else onPickPage(result.id);
    onClose();
  };
  return <div className="modal-backdrop find-backdrop" role="dialog" aria-modal="true" aria-label="Find" onClick={onClose}>
    <div className="find-sheet" onClick={(event) => event.stopPropagation()}>
      <label className="search-box find-input"><Search size={16} /><input autoFocus value={query} aria-label="Find" placeholder="Find a login or a page" onChange={(event) => { setQuery(event.target.value); setActive(0); }} onKeyDown={(event) => {
        if (event.key === "ArrowDown") { event.preventDefault(); setActive((current) => Math.min(current + 1, results.length - 1)); }
        else if (event.key === "ArrowUp") { event.preventDefault(); setActive((current) => Math.max(current - 1, 0)); }
        else if (event.key === "Enter") { event.preventDefault(); pick(results[active]); }
        else if (event.key === "Escape") { onClose(); }
      }} /></label>
      {results.length === 0
        ? <p className="muted find-empty" data-testid="find-empty">Nothing matches “{query}”.</p>
        : <ul className="find-results" data-testid="find-results">{results.map((result, index) => <li key={`${result.kind}:${result.id}`}><button type="button" className={index === active ? "find-row active" : "find-row"} data-testid={`find-${result.kind}-${result.id}`} onMouseEnter={() => setActive(index)} onClick={() => pick(result)}><span>{result.name}</span><em>{result.meta || (result.kind === "page" ? "Page" : "Login")}</em></button></li>)}</ul>}
    </div>
  </div>;
}
