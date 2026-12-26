import { useGo } from "../app/navigation";
import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { QRCodeSVG } from "qrcode.react";
import { ArrowLeft, Download, Folder, Image as ImageIcon, Link2, Plus, Sparkles } from "lucide-react";
import { photoLibraryClient as library } from "../api/photoLibrary";
import { Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { brand, useWords } from "../app/words";
import { readLibrary } from "./data";
import type { useImports } from "./useImports";
import type { Entry } from "./imports";
import "./bring.css";

const ways = [
  ["folder", Folder, "A folder on this computer", "The files stay where they are"],
  ["phone", ImageIcon, "My phone", "Scan a code or choose photos here"],
  ["takeout", Download, "A Google Photos download", "Dates and albums come with it"],
  ["immich", Link2, "An Immich library", "Read in place, nothing changed"],
] as const;
type Importer = ReturnType<typeof useImports>;
type Source = { id: string; label: string };
function Sources({
  entry,
  imports,
  close,
  prepare,
}: {
  entry: Entry;
  imports: Importer;
  close: () => void;
  prepare: () => Promise<string>;
}) {
  const w = useWords();
  const [keep, setKeep] = useState(entry !== "immich");
  const [error, fail] = useState("");
  const [pending, setPending] = useState(false);
  const [pairing, pair] = useState("");
  const [source, setSource] = useState("");
  const { libraryId } = useWorkspace();
  const folders = useQuery({
    queryKey: ["library", libraryId, "sources"],
    retry: false,
    enabled: !!libraryId && entry !== "phone",
    queryFn: () => readLibrary<{ sources: Source[] }>(libraryId, "/sources"),
  });
  const { ensure } = imports;
  useEffect(() => {
    if (entry !== "phone" && !libraryId) void ensure().catch((e: unknown) => fail(String(e)));
  }, [entry, libraryId, ensure]);
  const open = async (action: () => Promise<void>) => {
    setPending(true);
    fail("");
    try {
      await action();
    } catch (e) {
      fail(String(e));
    } finally {
      setPending(false);
    }
  };
  const pick = (files: FileList | null) => {
    if (!files?.length) return;
    const selection = Array.from(files);
    void open(async () => {
      await prepare();
      close();
      void imports.submit(selection, entry);
    });
  };
  const locked = pending || imports.busy;
  return (
    <div className="tz-form">
      {entry === "phone" && (
        <>
          {pairing ? (
            <div className="tz-pair">
              <QRCodeSVG value={pairing} size={208} marginSize={4} />
              <p>{w("Scan on your phone within ten minutes. Only one upload is allowed.")}</p>
            </div>
          ) : (
            <button
              disabled={locked}
              className="plain"
              onClick={() =>
                void open(async () => {
                  if (["localhost", "127.0.0.1", "[::1]"].includes(location.hostname))
                    throw new Error(w("Open this page through your protected tunnel to pair a phone."));
                  const id = await prepare();
                  const link = await readLibrary<{ token: string }>(id, "/pair", "POST", {});
                  const address = new URL(location.href);
                  address.search = "";
                  address.hash = "pair=" + encodeURIComponent(id) + "&token=" + encodeURIComponent(link.token);
                  pair(address.href);
                })
              }
            >
              {w("Show a pairing code")}
            </button>
          )}
        </>
      )}
      {entry === "takeout" && <p>{w("Choose the unpacked Google Photos folder, including its JSON files.")}</p>}
      {entry !== "phone" &&
        (folders.data?.sources.length ? (
          <>
            <label>
              {w("On this computer")}
              <select value={source} onChange={(e) => setSource(e.target.value)}>
                <option value="">{w("Choose a folder")}</option>
                {folders.data.sources.map((s) => (
                  <option value={s.id} key={s.id}>
                    {s.label}
                  </option>
                ))}
              </select>
            </label>
            <label>
              <input type="checkbox" checked={keep} onChange={(e) => setKeep(e.target.checked)} />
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
                void open(async () => {
                  await prepare();
                  await imports.start(entry, source, keep);
                  close();
                })
              }
            >
              {w("Bring photos in")}
            </button>
          </>
        ) : (
          entry === "immich" && (
            <p>
              {w(
                "Add a read-only library folder to IMAGE_TOOLS_LIBRARY_SOURCES on this computer, then reopen this page.",
              )}
            </p>
          )
        ))}
      {entry !== "immich" && (
        <>
          <p className="soft">
            {w("Files you choose in this browser are copied to the library. Originals stay in place.")}
          </p>
          {entry !== "phone" && (
            <label className="tz-picker">
              <Folder size={19} />
              {w("Choose a folder")}
              <input
                type="file"
                multiple
                {...{ webkitdirectory: "" }}
                disabled={locked}
                onChange={(e) => pick(e.target.files)}
              />
            </label>
          )}
          <label className="tz-picker">
            <Plus size={19} />
            {w("Choose files")}
            <input
              type="file"
              multiple
              accept="image/*,video/*"
              disabled={locked}
              onChange={(e) => pick(e.target.files)}
            />
          </label>
        </>
      )}
      {imports.busy && <p>{w("An import is in progress.")}</p>}
      {error && <p role="alert">{error}</p>}
    </div>
  );
}

export function BringIn({ imports, first, close }: { imports: Importer; first: boolean; close: () => void }) {
  const [entry, setEntry] = useState<Entry>();
  const [faces, look] = useState<boolean>();
  const [setup, setSetup] = useState(false);
  const [error, fail] = useState("");
  const w = useWords();
  const nav = useGo();
  const needsPrompt = first && faces === undefined;
  const title = !entry
    ? w(first ? "Your photos, at home" : "Bring photos in")
    : needsPrompt
      ? w("Look for people and pets?")
      : w(ways.find((row) => row[0] === entry)?.[2] || "Bring photos in");
  const prepare = async () => {
    const id = await imports.ensure();
    if (faces === true && !setup) {
      await library.setFaceDetectionEnabled(id, true);
      await library.setPetDetectionEnabled(id, true);
      setSetup(true);
    }
    return id;
  };
  const body = entry ? (
    <>
      {needsPrompt ? (
        <>
          <p>{w("Search by name. Face data stays on this computer. Turning this off deletes it.")}</p>
          <div className="chips">
            <button className="solid" onClick={() => look(true)}>
              {w("Yes")}
            </button>
            <button className="plain" onClick={() => look(false)}>
              {w("Not now")}
            </button>
          </div>
        </>
      ) : (
        <Sources entry={entry} imports={imports} close={close} prepare={prepare} />
      )}
      <button
        className="line"
        onClick={() => {
          setEntry(undefined);
          look(undefined);
        }}
      >
        <ArrowLeft size={18} />
        {w("Back")}
      </button>
    </>
  ) : (
    <>
      <div className="tz-ways">
        {ways.map(([key, Icon, name, hint]) => (
          <button key={key} onClick={() => setEntry(key)}>
            <Icon size={24} />
            <b>{w(name)}</b>
            <small>{w(hint)}</small>
          </button>
        ))}
      </div>
      {first && (
        <button
          className="plain"
          onClick={() =>
            void (async () => {
              try {
                await imports.ensure();
                close();
                nav("/make");
              } catch (e) {
                fail(String(e));
              }
            })()
          }
        >
          <Sparkles size={18} />
          {w("Just make a picture")}
        </button>
      )}
      {error && <p role="alert">{error}</p>}
    </>
  );
  return first ? (
    <main className="tz-first">
      <div>
        <b className="tz-brand">{brand}</b>
        <h1>{title}</h1>
        {body}
      </div>
    </main>
  ) : (
    <Sheet title={title} onClose={close} wide={!entry}>
      {body}
    </Sheet>
  );
}

// The fragment stays out of proxy logs. The upload page never requests the
// library or mounts the owner's shell, even when the phone is also the owner.
export function PairUpload({ hash }: { hash: string }) {
  const w = useWords();
  const [done, set] = useState<number>();
  const [busy, wait] = useState(false);
  const [err, fail] = useState("");
  const fields = new URLSearchParams(hash.slice(1));
  useEffect(() => {
    history.replaceState(history.state, "", location.pathname);
  }, []);
  async function upload(files: FileList | null) {
    if (!files?.length) return;
    const form = new FormData();
    for (const file of files) form.append("file", file);
    form.set("token", fields.get("token") || "");
    wait(true);
    fail("");
    try {
      const result = await readLibrary<{ imported: number }>(
        fields.get("pair") || "",
        "/pair/import",
        "POST",
        form,
      );
      set(result.imported);
    } catch (e) {
      fail(String(e));
    } finally {
      wait(false);
    }
  }
  return (
    <div className="app">
      <main className="tz-first">
        <div>
          <b className="tz-brand">{brand}</b>
          {done !== undefined ? (
            <h1>
              {done} {w("added")}
            </h1>
          ) : (
            <>
              <h1>{w("Bring photos in")}</h1>
              <label className="tz-picker">
                {w("Choose files")}
                <input
                  type="file"
                  accept="image/*,video/*"
                  multiple
                  disabled={busy}
                  onChange={(e) => void upload(e.target.files)}
                />
              </label>
              {err && <p role="alert">{err}</p>}
            </>
          )}
        </div>
      </main>
    </div>
  );
}
