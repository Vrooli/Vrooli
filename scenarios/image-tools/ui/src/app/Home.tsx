import { useGo } from "../app/navigation";
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, Navigate, Route, Routes, useLocation } from "react-router-dom";
import {
  BriefcaseBusiness,
  Clock3,
  Cpu,
  GalleryHorizontalEnd,
  Image as ImageIcon,
  LockOpen,
  Search,
  SlidersHorizontal,
  Sparkles,
} from "lucide-react";
import { useTheme } from "../theme/themeContext";
import { photoLibraryClient as library } from "../api/photoLibrary";
import { jsonRequest } from "../photos/data";
import { Photos } from "../photos/Photos";
import { Viewer } from "../photos/Viewer";
import { Collections } from "../photos/Collections";
import { useImports } from "../photos/useImports";
import { BringIn } from "../photos/BringIn";
import { SendOut } from "../photos/SendOut";
import { Sheet } from "./controls";
import { ErrorBoundary } from "../components/AppErrorBoundary";
import { type Access, useAccess } from "./access";
import { useNotifications } from "./notifications";
import { explainError } from "./problems";
import { Opening, Reconnecting } from "./Opening";
import { WorkspaceContext, type SendSource } from "./workspace";
import { brand, useWords } from "./words";

const QuickActions = lazy(() => import("./QuickActions"));
const ActivitySignal = lazy(() => import("./ActivitySignal"));
const Studio = lazy(() => import("../studio").then((m) => ({ default: m.StudioPage })));
const Make = lazy(() => import("../studio").then((m) => ({ default: m.MakePage })));
const Toolkit = lazy(() => import("../house").then((m) => ({ default: m.ToolkitPage })));
const Computer = lazy(() => import("../house").then((m) => ({ default: m.ComputerPage })));
const Activity = lazy(() => import("../house").then((m) => ({ default: m.ActivityPage })));
const Settings = lazy(() => import("../house").then((m) => ({ default: m.SettingsPage })));
const Rules = lazy(() => import("../house").then((m) => ({ default: m.RulesPage })));
const places = [
  ["/", "Photos", ImageIcon],
  ["/collections", "Collections", GalleryHorizontalEnd],
  ["/make", "Make", Sparkles],
  ["/toolkit", "Toolkit", BriefcaseBusiness],
  ["/computer", "This computer", Cpu],
  ["/activity", "Activity", Clock3],
  ["/settings", "Settings", SlidersHorizontal],
] as const;

function usePhone() {
  const [phone, set] = useState(() => window.innerWidth < 760);
  useEffect(() => {
    if (typeof window.matchMedia !== "function") return;
    const media = window.matchMedia("(max-width: 759px)");

    const update = () => set(media.matches);
    update();
    media.addEventListener("change", update);
    return () => media.removeEventListener("change", update);
  }, []);
  return phone;
}

// Access is established before mounting any component that can read a photo.
// A changed owner mode discards every cached page and any open detail sheet.
export function Home() {
  const access = useAccess();
  // Take the device preference once. A switch in another tab must never
  // change the library behind an open edit.
  const [preferred, setPreferred] = useState(() => localStorage.getItem("tarazed.library") || "");
  const navigate = useGo();
  const selectLibrary = useCallback((id: string) => {
    localStorage.setItem("tarazed.library", id);
    navigate("/", { replace: true });
    setPreferred(id);
  }, [navigate]);
  const locked = Boolean(access.error);
  const state = access.data;
  const denied = locked && !explainError(access.error).retryable;
  const Recovery = state && !denied ? Reconnecting : Opening;
  return (
    <>
      {state && !denied && (
        <LibraryShell key={JSON.stringify([state.guest, state.mode, preferred])} guest={state.guest}
          preferred={preferred} selectLibrary={selectLibrary} locked={locked} />
      )}
      {(locked || !state) && <Recovery error={access.error} busy={access.isFetching} retry={() => void access.refetch()} />}
    </>
  );
}

function LibraryShell({ guest, locked, preferred, selectLibrary }: {
  guest: boolean; locked: boolean; preferred: string; selectLibrary: (id: string) => void;
}) {
  const client = useQueryClient();
  const { resolved } = useTheme();
  const phone = usePhone();
  const w = useWords();
  const location = useLocation();
  const navigate = useGo();
  const [expert, changeExpert] = useState(() => localStorage.getItem("tarazed.expert") === "true");
  const setExpert = useCallback((v: boolean) => {
    changeExpert(v);
    localStorage.setItem("tarazed.expert", String(v));
  }, []);
  const { notify, notification } = useNotifications(location.pathname.startsWith("/studio/") ? location.pathname : "");
  const [sending, sendOut] = useState<SendSource>();
  const [showGuest, setShowGuest] = useState(false);
  const [dropping, setDropping] = useState(false);
  const [showImport, setShowImport] = useState(false);
  const [welcome, setWelcome] = useState<boolean>();
  const libraries = useQuery({
    queryKey: ["libraries", guest],
    queryFn: library.listLibraries,
    retry: false,
    staleTime: 60_000,
  });
  const libraryId =
    libraries.data?.libraries.find((l) => l.id === preferred)?.id ||
    libraries.data?.libraries[0]?.id ||
    "";
  const ensure = useRef<Promise<string>>();
  const ensureLibrary = useCallback(async () => {
    if (libraryId) return libraryId;
    if (guest) throw new Error(w("Guest view"));
    ensure.current ??= library
      .createLibrary(w("Photos"), Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC")
      .then((created) => {
        client.setQueryData(["libraries", false], { libraries: [created] });
        return created.id;
      })
      .catch((error: unknown) => {
        ensure.current = undefined;
        throw error;
      });
    return ensure.current;
  }, [libraryId, guest, w, client]);
  const imports = useImports(ensureLibrary, notify, guest ? "" : libraryId);
  useEffect(() => {
    if (libraries.data && welcome === undefined) setWelcome(!libraryId);
  }, [libraries.data, libraryId, welcome]);
  const first = (welcome ?? !libraryId) && !guest && location.pathname === "/";
  const low = /^\/(studio|photo)\//.test(location.pathname);
  const [quick, showQuick] = useState(false);
  const allowQuick = !guest && !locked && !first && !low;
  useEffect(() => {
    if (!allowQuick) return;
    const open = (event: KeyboardEvent) => {
      if (!(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== "k" ||
          event.altKey || event.isComposing || event.defaultPrevented || document.querySelector("dialog[open]")) return;
      event.preventDefault();
      showQuick(true);
    };
    window.addEventListener("keydown", open);
    return () => window.removeEventListener("keydown", open);
  }, [allowQuick]);
  const resources = useMemo(
    () => ({
      libraryId,
      phone,
      guest,
      expert,
      setExpert,
      notify,
      selectLibrary: guest || locked || imports.busy ? undefined : selectLibrary,
      quickActions: () => showQuick(true),
      changeGuest: () => setShowGuest(true),
      bringIn: () => setShowImport(true),
      sendOut,
    }),
    [libraryId, phone, guest, expert, setExpert, notify, locked, imports.busy, selectLibrary],
  );
  // Prevent a dropped file from replacing the app even when the library
  // cannot accept a transfer. The file chooser remains the keyboard path.
  const canDrop = !locked && !!libraryId && !first && !guest && location.pathname === "/" && !imports.busy && !showImport;
  useEffect(() => {
    function accepts(target: EventTarget | null) {
      return canDrop && target instanceof Element && !!target.closest(".main") && !document.querySelector("dialog[open]");
    }
    function over(event: DragEvent) {
      const data = event.dataTransfer;
      if (!data || !Array.from(data.types).includes("Files")) return;
      event.preventDefault();
      const enabled = accepts(event.target);
      data.dropEffect = enabled ? "copy" : "none";
      setDropping(enabled);
    }
    function leave(event: DragEvent) {
      if (!event.relatedTarget) setDropping(false);
    }
    function drop(event: DragEvent) {
      setDropping(false);
      if (!event.dataTransfer?.files.length) return;
      event.preventDefault();
      if (accepts(event.target)) void imports.submit(Array.from(event.dataTransfer.files), "folder");
    }
    window.addEventListener("dragover", over);
    window.addEventListener("dragleave", leave);
    window.addEventListener("drop", drop);
    return () => {
      window.removeEventListener("dragover", over);
      window.removeEventListener("dragleave", leave);
      window.removeEventListener("drop", drop);
    };
  }, [canDrop, imports]);

  if (!libraries.data) {
    return locked ? null : <Opening error={libraries.error} busy={libraries.isFetching} retry={() => void libraries.refetch()} />;
  }
  const collection = /^\/(album|person|saved|private|trash|videos|tidy)(\/|$)/.test(location.pathname);
  const section = collection ? "/collections" : location.pathname;
  const activity = !guest && !locked && (
    <ErrorBoundary fallback={<Link to="/activity">{w("Activity")}</Link>}>
      <Suspense fallback={null}>
        <ActivitySignal silent={section === "/activity" || section === "/computer"} />
      </Suspense>
    </ErrorBoundary>
  );
  const content = (
    <Suspense fallback={<p role="status">{w("Opening…")}</p>}>
      <Routes>
        <Route path="/" element={<Photos />} />
        <Route path="/collections" element={<Collections />} />
        <Route path="/album/:albumId" element={<Photos />} />
        <Route path="/photo/:id" element={<Viewer />} />
        {!guest && (
          <>
            <Route path="/person/:personId" element={<Photos />} />
            <Route path="/saved/:savedId" element={<Photos />} />
            <Route path="/private" element={<Photos />} />
            <Route path="/trash" element={<Photos />} />
            <Route path="/videos" element={<Photos />} />
            <Route path="/tidy" element={<Collections />} />
            <Route path="/studio/:id" element={<Studio />} />
            <Route path="/make" element={<Make />} />
            <Route path="/toolkit" element={<Toolkit />} />
            <Route path="/activity" element={<Activity />} />
            <Route path="/settings" element={<Settings />} />
            <Route path="/rules" element={<Rules />} />
            <Route path="/computer" element={<Computer />} />
          </>
        )}
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Suspense>
  );
  return (
    <WorkspaceContext.Provider value={resources}>
      <div
        className="app"
        hidden={locked}
        data-theme={resolved === "dark" ? "night" : "day"}
        data-dev={phone ? "phone" : "wide"}
        data-lights={low ? "low" : "high"}
        data-view={location.pathname.split("/")[1] || "photos"}
      >
        {first ? null : low ? (
          content
        ) : (
          <div className="tz-house">
            <nav aria-label={brand} className="tz-nav">
              <b className="tz-brand">{brand}</b>
              {places.slice(0, guest ? 2 : phone ? 5 : places.length).map(([to, label, Icon]) => (
                <Link key={to} to={to} aria-current={section === to ? "page" : undefined}>
                  <Icon size={20} />
                  <span>{w(phone && to === "/computer" ? "Computer" : label)}</span>
                </Link>
              ))}
              {guest && (
                <button className="line" onClick={resources.changeGuest}>
                  <LockOpen size={19} />
                  {w("Leave guest view")}
                </button>
              )}
              {!phone && activity}
              {!phone && !guest && (
                <button type="button" className="tz-quick" onClick={resources.quickActions} aria-keyshortcuts="Control+k Meta+k">
                  <Search size={18} /> {w("Quick actions")}
                  <kbd dir="ltr" aria-hidden="true">{/Mac|iPhone|iPad/.test(navigator.userAgent) ? "⌘ K" : "Ctrl K"}</kbd>
                </button>
              )}
            </nav>
            <main className="main">
              {dropping && canDrop && (
                <div role="status" className="tz-drop">
                  {w("Drop to add a copy to Photos")}
                </div>
              )}
              {libraries.error && !guest && <div className="tz-reconnect" role="alert">
                {w("Unable to refresh the library list.")}
                <button type="button" className="line" disabled={libraries.isFetching} onClick={() => void libraries.refetch()}>
                  {w(libraries.isFetching ? "Checking…" : "Try again")}
                </button>
              </div>}
              {imports.progress}
              <ErrorBoundary resetKeys={[location.pathname]}>{content}</ErrorBoundary>
              {phone && activity}
            </main>
          </div>
        )}
        {(first || showImport) && !guest && (
          <BringIn
            first={first}
            imports={imports}
            close={() => {
              setShowImport(false);
              setWelcome(false);
            }}
          />
        )}
        {sending && !guest && <SendOut source={sending} close={() => sendOut(undefined)} />}
        {showGuest && (
          <GuestPrompt
            guest={guest}
            close={() => setShowGuest(false)}
            changed={() => {
              client.clear();
              setShowGuest(false);
              navigate("/", { replace: true });
              if (typeof BroadcastChannel === "function") {
                const channel = new BroadcastChannel("tarazed-view");
                channel.postMessage("switch");
                channel.close();
              }
              window.location.reload();
            }}
          />
        )}
        {allowQuick && quick && (
          <ErrorBoundary fallback={
            <Sheet title={w("Quick actions")} onClose={() => showQuick(false)}>
              <div className="tz-form">
                <p role="alert">{w("Quick actions couldn’t open. Finish your changes before reloading.")}</p>
                <button className="solid" onClick={() => window.location.reload()}>{w("Reload")}</button>
              </div>
            </Sheet>
          }>
            <Suspense fallback={<span className="tz-toast" role="status">{w("Opening…")}</span>}>
              <QuickActions close={() => showQuick(false)} />
            </Suspense>
          </ErrorBoundary>
        )}
        {notification}
      </div>
    </WorkspaceContext.Provider>
  );
}

function GuestPrompt({ guest, close, changed }: { guest: boolean; close: () => void; changed: () => void }) {
  const w = useWords();
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const title = w(guest ? "Leave guest view" : "Start guest view");
  return (
    <Sheet title={title} onClose={close}>
      <form
        className="tz-form"
        onSubmit={(e) => {
          e.preventDefault();
          setPending(true);
          void (async () => {
            try {
              const state = await jsonRequest<Access>("/access/guest", "POST", { guest: !guest, code });
              if (state.guest === guest) throw new Error(w("Try again"));
              changed();
            } catch (e) {
              setError(w(explainError(e).message));
              setPending(false);
            }
          })();
        }}
      >
        {!guest && (
          <p>{w("Guests can see Photos and albums only. Choose a code to get back in on all your devices.")}</p>
        )}
        <label>
          {w("6–12 digit code")}
          <input
            type="password"
            inputMode="numeric"
            autoComplete="off"
            required
            pattern="[0-9]{6,12}"
            value={code}
            onChange={(e) => setCode(e.target.value)}
          />
        </label>
        {error && <p role="alert">{error}</p>}
        <button className="solid" disabled={pending}>
          {title}
        </button>
      </form>
    </Sheet>
  );
}
