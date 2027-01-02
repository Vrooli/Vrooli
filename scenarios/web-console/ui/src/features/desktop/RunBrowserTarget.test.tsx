import { setLocale } from "../../i18n";
import { useEffect, useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { discoverRunBrowser, RunBrowserTarget } from "./RunBrowserTarget";
import type { BrowserPaneSession } from "./BrowserPane";

const auth = vi.hoisted(() => ({ getAccessToken: vi.fn().mockResolvedValue(null) }));
vi.mock("../../lib/auth", () => ({ getAccessToken: auth.getAccessToken }));

class PaneSocket extends EventTarget { static CONNECTING=0; static OPEN=1; static urls:string[]=[]; static sent:string[]=[]; static instances:PaneSocket[]=[]; readyState=0; binaryType=""; constructor(url:string | URL){super();PaneSocket.urls.push(String(url));PaneSocket.instances.push(this);queueMicrotask(()=>{this.readyState=1;this.dispatchEvent(new Event("open"))})} close(){this.readyState=3;this.dispatchEvent(new Event("close"))} send(data:string){PaneSocket.sent.push(data)} message(data:string){const event=new Event("message");Object.defineProperty(event,"data",{value:data});this.dispatchEvent(event)} }
afterEach(()=>{vi.unstubAllGlobals();PaneSocket.instances=[];PaneSocket.urls=[];PaneSocket.sent=[];});

function ActiveRunBrowser({ onUnavailable = () => undefined }: { onUnavailable?: () => void }) {
  const [session, setSession] = useState<BrowserPaneSession>();
  useEffect(() => {
    const controller = new AbortController();
    void discoverRunBrowser("wc-session", controller.signal).then((next) => {
      if (!controller.signal.aborted) setSession(next);
    });
    return () => controller.abort();
  }, []);
  if (!session) return null;
  return <RunBrowserTarget conversationId="wc-session" initialSession={session}
    onClose={() => undefined} onCloseFailed={() => undefined}
    onUnavailable={() => { setSession(undefined); onUnavailable(); }} />;
}

// These tests assert the user-facing English labels and announcements.
beforeEach(async () => { await setLocale("en"); });

describe("RunBrowserTarget", () => {
  it.each([true, false])("honors shared Chrome control permission (%s)", async (allowed) => {
    const sessions = [{ pane_handle: "b".repeat(48), mode: "user_attached", can_control: allowed }];
    vi.stubGlobal("fetch", vi.fn(async () => Response.json({ sessions })));
    expect(await discoverRunBrowser("wc-session")).toMatchObject({
      mode: "user-attached", capabilities: { control: allowed, observe: true, frames: true },
    });
  });

  it("resumes a server-confirmed private step after phone sleep without replaying input", async () => {
    PaneSocket.sent = [];
    vi.stubGlobal("WebSocket", PaneSocket);
    const sessions = [{ pane_handle: "f".repeat(48), mode: "user_attached", can_control: true, controller: true }];
    vi.stubGlobal("fetch", vi.fn(async () => Response.json({ sessions })));
    render(<ActiveRunBrowser />);
    await waitFor(() => expect(PaneSocket.sent.length).toBe(2));
    expect(PaneSocket.sent.map(value => JSON.parse(value))).toEqual([
      { type: "attach", role: "control", pane_handle: sessions[0]!.pane_handle },
      { type: "subscribe_recording", session_id: sessions[0]!.pane_handle },
    ]);
  });

  it.each([401, 403, 503])("reports failed discovery (%i)", async status => {
    vi.stubGlobal("fetch", vi.fn(async () => Response.json({}, { status })));
    await expect(discoverRunBrowser("wc-session")).rejects.toThrow();
  });

  it.each([
    [200, { sessions: [] }],
    [200, { sessions: [], run_finished: true }],
    [200, { sessions: [{ pane_handle: "invalid", mode: "managed" }] }],
    [200, { sessions: [{ pane_handle: "a".repeat(48), mode: "managed" }, { pane_handle: "b".repeat(48), mode: "managed" }] }],
  ])("offers no browser without one live, authorized owner selector (%i, %j)", async (status, body) => {
    vi.stubGlobal("fetch", vi.fn(async () => Response.json(body, { status })));
    expect(await discoverRunBrowser("wc-session")).toBeUndefined();
  });

  it("rediscovers an idle viewer on return without requesting control", async () => {
    vi.stubGlobal("WebSocket", PaneSocket);
    let lookup = 0;
    vi.stubGlobal("fetch", vi.fn(async () => Response.json({ sessions: [
      { pane_handle: String(++lookup).repeat(48), mode: "user_attached", can_control: true },
    ] })));
    render(<ActiveRunBrowser />);
    await waitFor(() => expect(PaneSocket.sent[0]).toContain("1".repeat(48)));
    fireEvent.focus(window);
    expect(lookup).toBe(1);
    const now = vi.spyOn(Date, "now").mockReturnValue(Date.now() + 4 * 3600_000);
    try {
      fireEvent.focus(window);
      await waitFor(() => expect(PaneSocket.sent[2]).toContain("2".repeat(48)));
      expect(JSON.parse(PaneSocket.sent[2]!).role).toBe("observe");
    } finally {
      now.mockRestore();
    }
  });

  it("stops rotating handles after one failed recovery until the user reconnects", async () => {
    vi.stubGlobal("WebSocket", PaneSocket);
    let lookup = 0;
    vi.stubGlobal("fetch", vi.fn(async (url) => String(url).includes("/browser/pane/sessions")
      ? Response.json({ sessions: [{ pane_handle: String(++lookup).repeat(48), mode: "managed", can_control: true }] })
      : new Response(null, { status: 204 })));
    render(<ActiveRunBrowser />);
    await waitFor(() => expect(PaneSocket.instances).toHaveLength(1));
    act(() => PaneSocket.instances[0]!.close());
    await waitFor(() => expect(PaneSocket.instances).toHaveLength(2));
    act(() => PaneSocket.instances[1]!.close());
    const retry = await screen.findByRole("button", { name: "Reconnect" });
    expect(lookup).toBe(3);
    expect(PaneSocket.instances).toHaveLength(2);
    expect(screen.queryByText(/Waiting for the first browser frame/)).toBeNull();
    fireEvent.click(retry);
    await waitFor(() => expect(PaneSocket.instances).toHaveLength(3));
  });

  it("mounts the observer only for one owner-attested active session",async()=>{
    vi.stubGlobal("WebSocket",PaneSocket);
    vi.stubGlobal("fetch",vi.fn(async()=>new Response(JSON.stringify({sessions:[{pane_handle:"a".repeat(48),mode:"managed",can_control:true}]}),{status:200,headers:{"Content-Type":"application/json"}})));
    render(<ActiveRunBrowser />);
    await waitFor(()=>expect(screen.getByLabelText("Live browser surface")).toBeInTheDocument());
    const surface = screen.getByLabelText("Live browser surface");
    expect(screen.getByTestId("workspace-surface-pane")).toHaveClass("h-full", "min-h-0");
    expect(surface.style.maxHeight).toBe("");
    expect(surface.style.aspectRatio).toBe("");
    expect(screen.getByLabelText("Live browser frame")).toHaveStyle({ objectFit: "contain" });
    expect(screen.queryByText(/run-123|thread-456/)).not.toBeInTheDocument();
  });
  it("keeps browser selectors and secret payloads out of URLs, history, storage and logs",async()=>{
    PaneSocket.urls=[];PaneSocket.sent=[];
    const handle="c".repeat(48);
    const secrets=["https://node.internal/private", "grant-secret-value", "v=0\r\no=secret-sdp", "private clipboard payload", "typed password payload"];
    const storageWrites=vi.spyOn(Storage.prototype,"setItem");
    const consoleSinks=[vi.spyOn(console,"log"),vi.spyOn(console,"warn"),vi.spyOn(console,"error")];
    vi.stubGlobal("WebSocket",PaneSocket);
    vi.stubGlobal("fetch",vi.fn(async()=>new Response(JSON.stringify({sessions:[{pane_handle:handle,mode:"managed",can_control:true,node_url:secrets[0],grant:secrets[1],sdp:secrets[2],clipboard:secrets[3],input:secrets[4]}]}),{status:200,headers:{"Content-Type":"application/json"}})));
    const initialURL=window.location.href;
    render(<ActiveRunBrowser />);
    await waitFor(()=>expect(screen.getByLabelText("Live browser surface")).toBeInTheDocument());
    await waitFor(()=>expect(PaneSocket.sent.some((data)=>data.includes('"type":"attach"'))).toBe(true));
    expect(PaneSocket.urls).toEqual([expect.stringMatching(/\/api\/v1\/browser\/stream\?request_id=[0-9a-f-]{36}$/)]);
    expect(PaneSocket.urls.join(" ")).not.toContain(handle);
    expect(PaneSocket.sent[0]).toContain(handle); // ephemeral owner selector travels only in the socket frame
    expect(window.location.href).toBe(initialURL);
    const persisted=[...storageWrites.mock.calls.flatMap((call)=>call.map(String)),localStorage.getItem("browser-session"),sessionStorage.getItem("browser-session")].join(" ");
    const logged=consoleSinks.flatMap((sink)=>sink.mock.calls.flatMap((call)=>call.map(String))).join(" ");
    for(const secret of secrets) { expect(persisted).not.toContain(secret); expect(logged).not.toContain(secret); }
    for(const secret of secrets) { expect(PaneSocket.urls.join(" ")).not.toContain(secret); }
  });
  it("keeps attach, recovery, terminal denial, and close values out of durable sinks",async()=>{
    vi.stubGlobal("WebSocket",PaneSocket);
    const first="d".repeat(48), refreshed="e".repeat(48);
    const secrets=[first,refreshed,"wc-session","https://private-node.invalid/path","synthetic-grant","v=0\r\no=private-sdp","clipboard-secret","typed-secret"];
    const fetchMock=vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({sessions:[{pane_handle:first,mode:"managed",can_control:true,node_url:secrets[3],grant:secrets[4],sdp:secrets[5],clipboard:secrets[6],input:secrets[7]}]}),{status:200,headers:{"Content-Type":"application/json"}}))
      .mockResolvedValueOnce(new Response(JSON.stringify({sessions:[{pane_handle:refreshed,mode:"managed",can_control:true}]}),{status:200,headers:{"Content-Type":"application/json"}}))
      .mockResolvedValueOnce(new Response(JSON.stringify({sessions:[],run_finished:true}),{status:200,headers:{"Content-Type":"application/json"}}));
    vi.stubGlobal("fetch", (url: string | URL, init?: RequestInit) =>
      String(url).includes("/browser/pane/sessions") ? fetchMock(url, init) : Promise.resolve(new Response(null, {status: 204})));
    const storageWrites=vi.spyOn(Storage.prototype,"setItem");
    const historyPush=vi.spyOn(window.history,"pushState");
    const historyReplace=vi.spyOn(window.history,"replaceState");
    const idbOpen=vi.fn();
    vi.stubGlobal("indexedDB",{open:idbOpen});
    const analytics=vi.fn();
    vi.stubGlobal("gtag",analytics);
    const dataLayerPush=vi.fn();
    const dataLayer=Object.assign([] as unknown[],{push:dataLayerPush});
    vi.stubGlobal("dataLayer",dataLayer);
    const beacon=vi.fn();
    const fakeNavigator=new Proxy(navigator, {get: (target, key) => key === "sendBeacon" ? beacon : Reflect.get(target,key,target)});
    vi.stubGlobal("navigator",fakeNavigator);
    const consoleSinks=[vi.spyOn(console,"log"),vi.spyOn(console,"warn"),vi.spyOn(console,"error")];
    const initialURL=window.location.href;
    const onUnavailable=vi.fn();
    const {unmount}=render(<ActiveRunBrowser onUnavailable={onUnavailable} />);
    await waitFor(()=>expect(screen.getByLabelText("Live browser surface")).toBeInTheDocument());
    const telemetryAtAttach=screen.getByTestId("workspace-pane-telemetry").textContent ?? "";
    await waitFor(()=>expect(PaneSocket.instances).toHaveLength(1));
    act(()=>PaneSocket.instances[0]!.close());
    await waitFor(()=>expect(PaneSocket.instances).toHaveLength(2));
    await waitFor(()=>expect(PaneSocket.sent.filter((data)=>data.includes(refreshed))).toHaveLength(2));
    act(()=>PaneSocket.instances[1]!.message(JSON.stringify({type:"browser_stream_error"})));
    await waitFor(()=>expect(screen.queryByLabelText("Live browser surface")).not.toBeInTheDocument());
    expect(screen.queryByRole("button",{name:"Reconnect"})).not.toBeInTheDocument();
    expect(onUnavailable).toHaveBeenCalledOnce();
    unmount();

    const stored=[...storageWrites.mock.calls.flatMap((call)=>call.map(String))];
    for(const storage of [localStorage,sessionStorage]) for(const key of Object.keys(storage)) stored.push(key,storage.getItem(key) ?? "");
    const logged=consoleSinks.flatMap((sink)=>sink.mock.calls.flatMap((call)=>call.map(String))).join(" ");
    const telemetry=`${telemetryAtAttach} ${screen.queryByTestId("workspace-pane-telemetry")?.textContent ?? ""}`;
    const durable=[stored.join(" "),window.location.href,logged,telemetry,PaneSocket.urls.join(" ")].join(" ");
    for(const secret of secrets) expect(durable).not.toContain(secret);
    expect(window.location.href).toBe(initialURL);
    expect(historyPush).not.toHaveBeenCalled();
    expect(historyReplace).not.toHaveBeenCalled();
    expect(idbOpen).not.toHaveBeenCalled();
    expect(analytics).not.toHaveBeenCalled();
    expect(dataLayerPush).not.toHaveBeenCalled();
    expect(beacon).not.toHaveBeenCalled();
    expect(fetchMock).toHaveBeenCalledTimes(3);
    expect(fetchMock.mock.calls.map(([url])=>String(url)).every((url)=>url.includes("/browser/pane/sessions"))).toBe(true);
  });
  it("replaces cached reconnect with a terminal run state after owner confirmation",async()=>{
    vi.stubGlobal("WebSocket",PaneSocket);
    const fetchMock=vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({sessions:[{pane_handle:"a".repeat(48),mode:"managed",can_control:true}]}),{status:200,headers:{"Content-Type":"application/json"}}))
      .mockResolvedValueOnce(new Response(JSON.stringify({sessions:[],run_finished:true}),{status:200,headers:{"Content-Type":"application/json"}}));
    vi.stubGlobal("fetch", (url: string | URL, init?: RequestInit) =>
      String(url).includes("/browser/pane/sessions") ? fetchMock(url, init) : Promise.resolve(new Response(null, {status: 204})));
    render(<ActiveRunBrowser />);
    await waitFor(()=>expect(screen.getByLabelText("Live browser surface")).toBeInTheDocument());
    await waitFor(()=>expect(PaneSocket.instances).toHaveLength(1));
    act(()=>PaneSocket.instances[0]!.close());
    await waitFor(()=>expect(screen.queryByLabelText("Live browser surface")).not.toBeInTheDocument());
    expect(screen.queryByRole("button",{name:"Reconnect"})).not.toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("polls a revoked observer and reconnects when the owner publishes a new session",async()=>{
    vi.stubGlobal("WebSocket",PaneSocket);
    const first="a".repeat(48), second="b".repeat(48);
    const fetchMock=vi.fn()
      .mockResolvedValueOnce(Response.json({sessions:[{pane_handle:first,mode:"managed",can_control:true}]}))
      .mockResolvedValueOnce(Response.json({sessions:[{pane_handle:second,mode:"managed",can_control:true}]}));
    vi.stubGlobal("fetch",(url:string|URL,init?:RequestInit)=>
      String(url).includes("/browser/pane/sessions")?fetchMock(url,init):Promise.resolve(new Response(null,{status:204})));
    render(<ActiveRunBrowser />);
    await waitFor(()=>expect(PaneSocket.instances).toHaveLength(1));
    act(()=>PaneSocket.instances[0]!.message(JSON.stringify({type:"session_access_revoked",session_id:first})));
    expect(await screen.findByText(/browser owner revoked this stream/i)).toBeInTheDocument();
    await waitFor(()=>expect(PaneSocket.instances).toHaveLength(2),{timeout:4000});
    await waitFor(()=>expect(PaneSocket.sent.some((data)=>data.includes(second))).toBe(true));
    expect(PaneSocket.instances[0]!.readyState).toBe(3);
  });

  it("keeps recoverable network loss on the active owner path with a fresh opaque handle",async()=>{
    vi.stubGlobal("WebSocket",PaneSocket);
    const first="b".repeat(48), refreshed="c".repeat(48);
    const fetchMock=vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({sessions:[{pane_handle:first,mode:"managed",can_control:true}]}),{status:200,headers:{"Content-Type":"application/json"}}))
      .mockResolvedValueOnce(new Response(JSON.stringify({sessions:[{pane_handle:refreshed,mode:"managed",can_control:true}]}),{status:200,headers:{"Content-Type":"application/json"}}));
    vi.stubGlobal("fetch", (url: string | URL, init?: RequestInit) =>
      String(url).includes("/browser/pane/sessions") ? fetchMock(url, init) : Promise.resolve(new Response(null, {status: 204})));
    render(<ActiveRunBrowser />);
    await waitFor(()=>expect(screen.getByLabelText("Live browser surface")).toBeInTheDocument());
    await waitFor(()=>expect(PaneSocket.instances).toHaveLength(1));
    act(()=>PaneSocket.instances[0]!.close());
    await waitFor(()=>expect(PaneSocket.instances).toHaveLength(2));
    await waitFor(()=>expect(PaneSocket.sent.some((data)=>data.includes(refreshed))).toBe(true));
    expect(PaneSocket.sent.some((data)=>data.includes(first))).toBe(true);
    expect(PaneSocket.sent.filter((data)=>data.includes(refreshed))).toHaveLength(2);
    expect(screen.getByLabelText("Live browser surface")).toBeInTheDocument();
  });
});
