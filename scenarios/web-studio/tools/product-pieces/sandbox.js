/* Stand-ins for storage and network. A piece never reads the visitor's data and never calls a server. */
var __pieceStore = globalThis.__pieceStore ??= (() => { const m = new Map(); return { getItem: k => m.has(String(k)) ? m.get(String(k)) : null, setItem: (k, v) => { m.set(String(k), String(v)); }, removeItem: k => { m.delete(String(k)); }, clear: () => m.clear(), key: i => [...m.keys()][i] ?? null, get length() { return m.size; } }; })();
/* Requests are answered on the page, so their address only has to be valid. */
var __pieceLocation = { origin: "https://piece.invalid", href: "https://piece.invalid/", protocol: "https:", hostname: "piece.invalid", host: "piece.invalid", port: "", pathname: "/", search: "", hash: "" };
var __pieceBase = document.currentScript ? document.currentScript.src.replace(/[^/]*$/, "") : "";
var __pieceName = document.currentScript ? document.currentScript.src.split("/").pop().replace(/\.js.*$/, "") : "";
var __pieceFetch = (() => { const base = __pieceBase, name = __pieceName, waiting = {};
  return async (input, init) => {
    const url = String(input && input.url || input);
    // An entry may set `globalThis.__pieceAnswers[NAME] = (url, init) => data` to answer a component with sample data.
    const answer = url.startsWith("piece-binary:") ? undefined : await globalThis.__pieceAnswers?.[name]?.(url, init);
    if (answer !== undefined) return answer instanceof Response ? answer : Response.json(answer);
    if (!url.startsWith("piece-binary:")) throw new TypeError("Pieces cannot use the network: " + url.slice(0, 80));
    const key = url.slice(13);
    await (waiting[key] ??= new Promise((yes, no) => { if (globalThis.__pieceBinaries?.[key]) return yes(); const s = document.createElement("script"); s.src = base + name + "-assets/" + key + ".js"; s.onload = yes; s.onerror = no; document.head.append(s); }));
    return new Response(Uint8Array.from(atob(globalThis.__pieceBinaries[key]), c => c.charCodeAt(0)));
  };
})();
