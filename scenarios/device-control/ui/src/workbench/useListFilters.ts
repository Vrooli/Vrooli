import { useSearchParams } from "react-router-dom";

// Controlled inputs need their current URL value before the next input
// event. Deferred navigation can otherwise restore the old search when the
// user immediately switches categories or types several characters.
export function useListFilters() {
  const [params, setParams] = useSearchParams();
  const options = { replace: true, flushSync: true };
  function update(key: string, value: string) {
    const next = new URLSearchParams(params);
    if (key !== "offset") next.delete("offset");
    if (value) next.set(key, value);
    else next.delete(key);
    setParams(next, options);
  }
  return { params, update, clear: () => setParams({}, options) };
}
