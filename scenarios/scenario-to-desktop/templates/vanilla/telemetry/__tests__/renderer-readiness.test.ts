import { readFileSync } from "node:fs";
import vm from "node:vm";
import ts from "typescript";
import { afterEach, describe, expect, it, vi } from "vitest";

// Exercise the actual preload in isolation. Sandboxed Electron preload cannot
// import another local file or replace the renderer world's fetch function.
function fixture() {
    vi.useFakeTimers();
    const source = readFileSync(new URL("../../preload.ts", import.meta.url), "utf8");
    const script = source.slice(source.indexOf("(() => {"), source.indexOf("// ===== DESKTOP API BRIDGE"));
    const emitted: { name: string; source: string; observed_at: string }[] = [];
    type Entries = { getEntries(): Partial<PerformanceResourceTiming>[] };
    const observers = new Map<string, (entries: Entries) => void>();
    class Observer {
        private type = "";
        constructor(private readonly callback: (entries: Entries) => void) {}
        observe({ type }: { type: string }) {
            this.type = type;
            observers.set(type, this.callback);
        }
        disconnect() { observers.delete(this.type); }
    }
    const emit = (type: string, entry: Partial<PerformanceResourceTiming>) =>
        observers.get(type)?.({ getEntries: () => [entry] });
    const window = Object.freeze({ setTimeout, clearTimeout });
    vm.runInNewContext(ts.transpileModule(script, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText, {
        PerformanceObserver: Observer, URL, window, location: new URL("http://fixture.invalid/"),
        performance: { now: () => 100, timeOrigin: 1_700_000_000_000 },
        ipcRenderer: { send: (_channel: string, payload: typeof emitted[number]) => emitted.push(payload) },
    });
    return {
        paint: () => emit("paint", { name: "first-contentful-paint", startTime: 80 }),
        declare: () => emit("mark", { name: "app-interactive", startTime: 140 }),
        task: () => emit("longtask", {}),
        resource: (name: string, responseStatus: number) => emit("resource", { name, initiatorType: "fetch", responseStatus }),
        emitted,
    };
}

afterEach(() => vi.useRealTimers());

describe("isolated preload timing", () => {
    it("reports only the splash renderer's buffered first paint", () => {
        const source = readFileSync(new URL("../../splash-preload.ts", import.meta.url), "utf8");
        const script = ts.transpileModule(source, { compilerOptions: {
            target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS,
        } }).outputText;
        const send = vi.fn();
        const observe = vi.fn();
        const disconnect = vi.fn();
        const exposeInMainWorld = vi.fn();
        let receive: (list: { getEntriesByName: typeof entries }) => void;
        const entries = vi.fn();
        class Observer {
            static supportedEntryTypes = ["paint"];
            observe = observe;
            disconnect = disconnect;
            constructor(callback: typeof receive) { receive = callback; }
        }
        vm.runInNewContext(script, {
            exports: {}, PerformanceObserver: Observer, performance: { timeOrigin: 1_700_000_000_000 },
            require: () => ({ contextBridge: { exposeInMainWorld }, ipcRenderer: { send } }),
        });
        expect(observe).toHaveBeenCalledWith({ type: "paint", buffered: true });
        expect(exposeInMainWorld.mock.calls[0]?.[1]).not.toHaveProperty("notifyReady");
        entries.mockReturnValue([]);
        receive!({ getEntriesByName: entries });
        expect(entries).toHaveBeenCalledWith("first-paint", "paint");
        expect(send).not.toHaveBeenCalled();
        entries.mockReturnValue([{ startTime: 72 }]);
        receive!({ getEntriesByName: entries });
        expect(send).toHaveBeenCalledWith("splash:first-paint", new Date(1_700_000_000_072).toISOString());
        expect(disconnect).toHaveBeenCalledOnce();
    });

    it("requires paint, a successful same-origin API response and a fresh quiet interval", () => {
        const f = fixture();
        f.paint();
        f.resource("http://foreign.invalid/api/something", 200);
        f.resource("http://fixture.invalid/api/something", 403);
        f.resource("http://fixture.invalid/config.json", 200);
        vi.advanceTimersByTime(600);
        expect(f.emitted.map(value => value.name)).toEqual(["first_contentful_paint"]);
        f.resource("http://fixture.invalid/api/v1/surfaces?private=value", 200);
        vi.advanceTimersByTime(440);
        f.task();
        vi.advanceTimersByTime(499);
        expect(f.emitted).toHaveLength(1);
        vi.advanceTimersByTime(1);
        expect(f.emitted[1]).toMatchObject({ name: "app_interactive", source: "fallback" });
        expect(JSON.stringify(f.emitted)).not.toContain("private");
        f.declare();
        expect(f.emitted).toHaveLength(2);
    });

    it("honors a declared mark without a second fallback event", () => {
        const f = fixture();
        f.resource("http://fixture.invalid/vrooli.demo.v1.Service/Check", 204);
        vi.advanceTimersByTime(800);
        expect(f.emitted).toEqual([]);
        f.paint();
        f.declare();
        vi.advanceTimersByTime(1000);
        expect(f.emitted.map(value => value.source)).toEqual(["renderer_paint", "declared_mark"]);
    });
});
