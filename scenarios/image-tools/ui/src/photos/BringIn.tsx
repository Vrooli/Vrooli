import { useGo } from "../app/navigation";
import { useEffect, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { QRCodeSVG } from "qrcode.react";
import {
  ArrowLeft,
  ChevronRight,
  Download,
  Folder,
  Link2,
  RotateCcw,
  Plus,
  QrCode,
  Smartphone,
  Sparkles,
} from "lucide-react";
import { photoLibraryClient as library } from "../api/photoLibrary";
import { Problem, Sheet } from "../app/controls";
import { explainError } from "../app/problems";
import { useWorkspace } from "../app/workspace";
import { brand, useWords } from "../app/words";
import { readLibrary } from "./data";
import type { useImports } from "./useImports";
import type { Entry } from "./imports";
import "./bring.css";
import "./onboarding.css";

const ways = [
  ["folder", Folder, "A folder on this computer", "The files stay where they are"],
  ["phone", Smartphone, "My phone", "Scan a code or choose photos here"],
  ["takeout", Download, "A Google Photos download", "Dates and albums come with it"],
  ["immich", Link2, "An Immich library", "Read in place, nothing changed"],
] as const;
type Importer = ReturnType<typeof useImports>;
type Source = { id: string; label: string };

function Picker({
  pick,
  disabled,
  folder = false,
  primary = false,
}: {
  pick: (files: File[]) => void;
  disabled: boolean;
  folder?: boolean;
  primary?: boolean;
}) {
  const w = useWords();
  return (
    <label className={"tz-picker" + (primary ? " solid" : "")} aria-disabled={disabled}>
      {folder ? <Folder size={19} /> : <Plus size={19} />}
      {w(folder ? "Choose a folder" : "Choose files")}
      <input
        type="file"
        multiple
        {...(folder ? { webkitdirectory: "" } : { accept: "image/*,video/*" })}
        disabled={disabled}
        onChange={(event) => {
          const files = Array.from(event.currentTarget.files || []);
          event.currentTarget.value = "";
          if (files.length) pick(files);
        }}
      />
    </label>
  );
}

function PairCode({ url, expires, finish }: { url: string; expires: number; finish: () => void }) {
  const w = useWords();
  const [expired, set] = useState(() => expires <= Date.now());
  useEffect(() => {
    const timer = window.setTimeout(() => set(true), Math.max(0, expires - Date.now()));
    return () => clearTimeout(timer);
  }, [expires]);
  return (
    <div className="tz-pair">
      {expired ? (
        <p role="status">{w("This code has expired. Go back to get a new code.")}</p>
      ) : (
        <>
          <QRCodeSVG
            value={url}
            size={208}
            marginSize={4}
            title={w("Scan on your phone within ten minutes. Only one upload is allowed.")}
          />
          <p>{w("Scan on your phone within ten minutes. Only one upload is allowed.")}</p>
        </>
      )}
      <button className="solid" onClick={finish}>
        {w("Open Photos")}
      </button>
    </div>
  );
}

function Sources({
  entry,
  locked,
  open,
  imports,
  prepare,
  close,
  pick,
  local,
}: {
  entry: Entry;
  locked: boolean;
  open: (task: () => Promise<void>) => void;
  imports: Importer;
  prepare: () => Promise<string>;
  close: () => void;
  pick: (files: File[]) => void;
  local: boolean;
}) {
  const w = useWords();
  const nav = useGo();
  const client = useQueryClient();
  const [keep, setKeep] = useState(entry !== "immich");
  const [pairing, pair] = useState<{ url: string; expires: number }>();
  const [source, setSource] = useState("");
  const { libraryId } = useWorkspace();
  const folders = useQuery({
    queryKey: ["library", libraryId, "sources"],
    retry: false,
    enabled: local && !!libraryId && entry !== "phone",
    queryFn: ({ signal }) => readLibrary<{ sources: Source[] }>(libraryId, "/sources", "GET", undefined, signal),
  });
  if (pairing)
    return (
      <PairCode
        {...pairing}
        finish={() => {
          void client.invalidateQueries({ queryKey: ["library", libraryId] });
          close();
          nav("/");
        }}
      />
    );
  const connected = entry !== "phone" && local;
  const canPair = local && !["localhost", "127.0.0.1", "[::1]"].includes(location.hostname);
  return (
    <div className="tz-form tz-source">
      {entry === "takeout" && <p>{w("Choose the unpacked Google Photos folder, including its JSON files.")}</p>}
      {entry !== "immich" && (
        <>
          <p className="soft">
            {w("Files you choose in this browser are copied to the library. Originals stay in place.")}
          </p>
          {entry !== "phone" && <Picker folder pick={pick} disabled={locked} primary />}
          {entry !== "takeout" && <Picker pick={pick} disabled={locked} primary={entry === "phone"} />}
        </>
      )}
      {entry === "phone" &&
        local &&
        (canPair ? (
          <button
            disabled={locked}
            className="plain"
            onClick={() =>
              open(async () => {
                const id = await prepare();
                const link = await readLibrary<{ token: string; expires_at: string }>(id, "/pair", "POST", {});
                const expires = Date.parse(link.expires_at);
                if (!link.token || !Number.isFinite(expires)) throw new Error(w("Couldn’t create a pairing code."));
                const address = new URL(location.href);
                address.search = "";
                address.hash = new URLSearchParams({ pair: id, token: link.token }).toString();
                pair({ url: address.href, expires });
              })
            }
          >
            <QrCode size={18} />
            {w("Show a pairing code")}
          </button>
        ) : (
          <p className="soft">{w("Open this page through your protected tunnel to pair a phone.")}</p>
        ))}
      {connected && !libraryId && (
        <button
          className="plain"
          disabled={locked}
          onClick={() =>
            open(async () => {
              await imports.ensure();
            })
          }
        >
          <Folder size={18} />
          {w("Check connected folders")}
        </button>
      )}
      {connected && folders.isFetching && <p role="status">{w("Checking connected folders…")}</p>}
      {connected && folders.error && <Problem error={folders.error} retry={() => void folders.refetch()} />}
      {connected && !!folders.data?.sources.length && (
        <>
          <label>
            {w("On this computer")}
            <select disabled={locked} value={source} onChange={(e) => setSource(e.target.value)}>
              <option value="">{w("Choose a folder")}</option>
              {folders.data.sources.map((s) => (
                <option value={s.id} key={s.id}>
                  {s.label}
                </option>
              ))}
            </select>
          </label>
          <label>
            <input disabled={locked} type="checkbox" checked={keep} onChange={(e) => setKeep(e.target.checked)} />
            {w("Keep a copy here")}
          </label>
          {!keep && (
            <p className="soft">
              {w("If these files move or change outside the library, their old versions may become unavailable.")}
            </p>
          )}
          <button
            className="solid"
            disabled={!source || locked}
            onClick={() =>
              open(async () => {
                await prepare();
                await imports.start(entry, source, keep);
                close();
              })
            }
          >
            {w("Bring photos in")}
          </button>
        </>
      )}
      {connected &&
        folders.data?.sources.length === 0 &&
        (entry === "immich" ? (
          <p>
            {w(
              "Add a read-only library folder to IMAGE_TOOLS_LIBRARY_SOURCES on this computer, then reopen this page.",
            )}
          </p>
        ) : (
          <p className="soft">{w("No connected folders.")}</p>
        ))}
    </div>
  );
}

export function BringIn({ imports, first, close }: { imports: Importer; first: boolean; close: () => void }) {
  const [entry, setEntry] = useState<Entry>();
  const [selection, select] = useState<File[]>();
  const [faces, look] = useState<boolean>();
  const [setup, setSetup] = useState<"unconfirmed" | "ready">();
  const peopleConfirmed = useRef(false);
  const [error, fail] = useState("");
  const [pending, setPending] = useState(false);
  const w = useWords();
  const nav = useGo();
  const client = useQueryClient();
  const mode = client.getQueryData<{ mode?: string }>(["access"])?.mode;
  const local = !mode || mode === "personal_local";
  const locked = pending || imports.busy;
  const needsPrompt = first && !setup && faces === undefined && (entry || selection);
  const uncertain = setup === "unconfirmed";
  const title = uncertain
    ? w("Review detection settings")
    : needsPrompt
      ? w("Look for people and pets?")
      : entry
        ? w(ways.find((row) => row[0] === entry)?.[2] || "Bring photos in")
        : w(first ? "Your photos, at home" : "Bring photos in");
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (first && (entry || selection)) heading.current?.focus();
  }, [entry, selection, first, faces, uncertain]);
  const open = async (task: () => Promise<void>) => {
    setPending(true);
    fail("");
    try {
      await task();
    } catch (e) {
      fail(w(explainError(e).message));
    } finally {
      setPending(false);
    }
  };
  const prepare = async (recognize = faces) => {
    const id = await imports.ensure();
    if (recognize === true && setup !== "ready") {
      // These are independent settings. A failure after the first write
      // cannot safely be undone by disabling detection and deleting matches.
      try {
        if (!peopleConfirmed.current) {
          const saved = await library.setFaceDetectionEnabled(id, true);
          if (!saved.face_detection_enabled) throw new Error(w("Could not change this setting."));
          peopleConfirmed.current = true;
        }
        const saved = await library.setPetDetectionEnabled(id, true);
        if (!saved.pet_detection_enabled) throw new Error(w("Could not change this setting."));
        setSetup("ready");
      } catch (error) {
        setSetup("unconfirmed");
        throw error;
      }
    }
    return id;
  };
  const startAt = (route: string) =>
    void open(async () => {
      await imports.ensure();
      close();
      nav(route);
    });
  const send = (files: File[], recognize = faces) =>
    void open(async () => {
      if (first) select(files);
      await prepare(recognize);
      close();
      void imports.submit(files, entry || "folder");
    });
  const body = (
    <>
      {uncertain ? (
        <>
          <p>
            {w("We could not confirm both settings. People or pet detection may be on. No photos have been sent.")}
          </p>
          <div className="chips tz-policy-choice">
            <button
              className="solid"
              disabled={locked}
              onClick={() =>
                selection
                  ? send(selection, true)
                  : void open(async () => {
                      await prepare(true);
                    })
              }
            >
              {w("Try again")}
            </button>
            <button className="line" disabled={locked} onClick={() => startAt("/settings#library")}>
              {w("Review detection settings")}
            </button>
            <button
              className="plain"
              disabled={locked}
              onClick={() => {
                setSetup("ready");
                look(false);
                fail("");
                if (selection) send(selection, false);
              }}
            >
              {w("Continue with current settings")}
            </button>
          </div>
        </>
      ) : needsPrompt ? (
        <>
          {selection && (
            <p>
              {selection.length} {w("chosen")}
            </p>
          )}
          <p>{w("Search by name. Face data stays on this computer. Turning this off deletes it.")}</p>
          <div className="chips">
            <button
              className="solid"
              disabled={locked}
              onClick={() => (selection ? send(selection, true) : look(true))}
            >
              {w("Yes")}
            </button>
            <button
              className="plain"
              disabled={locked}
              onClick={() => (selection ? send(selection, false) : look(false))}
            >
              {w("Not now")}
            </button>
          </div>
        </>
      ) : entry ? (
        <Sources
          entry={entry}
          pick={(files) => send(files)}
          locked={locked}
          open={(task) => void open(task)}
          local={local}
          imports={imports}
          close={close}
          prepare={prepare}
        />
      ) : (
        <div className="tz-entryways">
          <div className="tz-quick">
            <Picker primary disabled={locked} pick={(files) => (first && !setup ? select(files) : send(files))} />
            <small>{w("A copy goes into Photos. Your originals stay where they are.")}</small>
          </div>
          <div className="tz-ways">
            {ways
              .filter(([key]) => local || key !== "immich")
              .map(([key, Icon, name, hint]) => (
                <button
                  key={key}
                  disabled={locked}
                  onClick={() => {
                    fail("");
                    setEntry(key);
                  }}
                >
                  <Icon size={22} />
                  <b>{w(name)}</b>
                  <small>{w(!local && key === "phone" ? "Choose files" : hint)}</small>
                  <ChevronRight size={17} />
                </button>
              ))}
          </div>
          {first && (
            <div className="chips">
              <button disabled={pending} className="plain" onClick={() => startAt("/make")}>
                <Sparkles size={18} />
                {w("Just make a picture")}
              </button>
              <button disabled={pending} className="plain" onClick={() => startAt("/settings?restore=1")}>
                <RotateCcw size={18} />
                {w("Restore library")}
              </button>
            </div>
          )}
        </div>
      )}
      {pending && <p role="status">{w("Opening your library…")}</p>}
      {imports.busy && <p role="status">{w("An import is in progress.")}</p>}
      {error && <p role="alert">{error}</p>}
      {!uncertain && (entry || selection) && (
        <button
          className="line"
          disabled={pending}
          onClick={() => {
            setEntry(undefined);
            select(undefined);
            look(undefined);
            fail("");
          }}
        >
          <ArrowLeft size={18} />
          {w("Back")}
        </button>
      )}
    </>
  );
  return first ? (
    <main className="tz-first">
      <div>
        <b className="tz-brand">{brand}</b>
        <h1 ref={heading} tabIndex={-1}>
          {title}
        </h1>
        {body}
      </div>
    </main>
  ) : (
    <Sheet
      title={title}
      onClose={() => {
        if (!pending) close();
      }}
      wide={!entry}
    >
      {body}
    </Sheet>
  );
}

interface PhoneResult {
  imported: number;
  skipped?: number;
  failed?: number;
  missed?: string[];
}

// The fragment stays out of proxy logs. The upload page never requests the
// library or mounts the owner's shell, even when the phone is also the owner.
export function PairUpload({ hash }: { hash: string }) {
  const w = useWords();
  const [done, set] = useState<PhoneResult>();
  const [busy, wait] = useState(false);
  const [err, fail] = useState<unknown>();
  const fields = new URLSearchParams(hash.slice(1));
  const id = fields.get("pair");
  const token = fields.get("token");
  const problem = explainError(err);
  const expired = !id || !token || ["missing", "refused"].includes(problem.kind);
  useEffect(() => {
    history.replaceState(history.state, "", location.pathname);
  }, []);
  async function upload(files: File[]) {
    if (!id || !token || busy || expired) return;
    if (files.some((f) => f.size > 64 * 1024 ** 2) || files.reduce((n, f) => n + f.size, 0) >= 512 * 1024 ** 2) {
      fail(new Error(w("Choose files up to 64 MiB each and under 512 MiB in total.")));
      return;
    }
    const form = new FormData();
    for (const file of files) form.append("file", file);
    form.set("token", token);
    wait(true);
    fail(undefined);
    try {
      const result = await readLibrary<PhoneResult | null>(id, "/pair/import", "POST", form);
      if (
        !result ||
        (result.missed !== undefined &&
          (!Array.isArray(result.missed) ||
            result.missed.length !== (result.failed ?? 0) ||
            !result.missed.every((file) => typeof file === "string")))
      )
        throw new Error(w("The library could not confirm the import status."));
      const counts = [result.imported, result.skipped ?? 0, result.failed ?? 0];
      if (
        !counts.every((n) => Number.isSafeInteger(n) && n >= 0) ||
        counts.reduce((sum, n) => sum + n, 0) !== files.length
      )
        throw new Error(w("The library could not confirm the import status."));
      set(result);
    } catch (e) {
      fail(e);
    } finally {
      wait(false);
    }
  }
  return (
    <div className="app">
      <main className="tz-first">
        <div>
          <b className="tz-brand">{brand}</b>
          {done ? (
            <>
              <h1 aria-live="polite">
                {done.imported} {w("added")}
              </h1>
              {!!done.skipped && (
                <p>
                  {done.skipped} {w("already here")}
                </p>
              )}
              {!!done.failed && (
                <>
                  <p>
                    {done.failed} {w("missed")}
                  </p>
                  {done.missed?.map((file, i) => (
                    <p key={i}>
                      <bdi>{file}</bdi>
                    </p>
                  ))}
                  <p>{w("Check these files and scan a new code to try again.")}</p>
                </>
              )}
              <p>{w("You can close this tab.")}</p>
            </>
          ) : (
            <>
              <h1>{w("Bring photos in")}</h1>
              {expired ? (
                <p role="alert">{w("Scan a new pairing code on your computer.")}</p>
              ) : (
                <>
                  <p>{w("Choose files up to 64 MiB each and under 512 MiB in total.")}</p>
                  <Picker primary disabled={busy} pick={(files) => void upload(files)} />
                  {busy && <p role="status">{w("Sending photos… Keep this tab open.")}</p>}
                  {!!err && <p role="alert">{w(problem.message)}</p>}
                </>
              )}
            </>
          )}
        </div>
      </main>
    </div>
  );
}
