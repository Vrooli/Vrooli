import { choices } from "./ListingChoices";
import { useState, useEffect } from "react";
import { ArrowLeft } from "lucide-react";
import { Answers } from "./ListingAnswers";
import { Pricing } from "./ListingPricing";
import { Pictures } from "./ListingPictures";
import { ListingWords } from "./ListingWords";
import { ListingIcon } from "./ListingIcon";
import { listingPreview } from "./ListingPreview";
import type {
  Draft,
  Artwork,
  ContactReview,
  CaptureSummary,
} from "./listingTypes";
export type { Draft } from "./listingTypes";
import { appIcon } from "./icons";
import { useQueryClient } from "@tanstack/react-query";
import { request, readShops, type Shop } from "./shops";
const languages = { en: "English", es: "Español", de: "Deutsch" };
const sections = ["Pictures", "Icon", "Words", "Price", "Answers"];
interface Props {
  part?: string;
  app: string;
  onBack: () => void;
  apps?: { app: string; name: string }[];
  choose?: (app: string) => void;
}
export function Listing(props: Props) {
  return <Editor key={props.app} {...props} />;
}

function Editor({ app, onBack, apps, choose, part }: Props) {
  const client = useQueryClient();
  const [draft, setDraft] = useState<Draft>(),
    [shops, setShops] = useState<Shop[]>([]),
    [review, setReview] = useState<ContactReview>({}),
    [artwork, setArtwork] = useState<Artwork>({}),
    [capture, setCapture] = useState<CaptureSummary | null>(null),
    [error, setError] = useState(""),
    [saving, setSaving] = useState(false),
    [saved, setSaved] = useState<Draft>(),
    [sec, select] = useState(
      () =>
        sections.find((section) => section.toLowerCase() === part) ??
        "Pictures",
    ),
    [view, setView] = useState("ios"),
    [lang, setLang] = useState("en"),
    [mode, setMode] = useState("Its page"),
    [notice, setNotice] = useState("");
  const [checkingIcon, setCheckingIcon] = useState(false);
  async function checkIcon() {
    setCheckingIcon(true);
    try {
      const data = await request<{ artwork: Artwork }>(
        "shops/listing?" +
          new URLSearchParams({ app, view: "editor" }).toString(),
      );
      setArtwork(data.artwork);
      setNotice(
        data.artwork.desktop === "invalid"
          ? "Desktop icon still rejected"
          : data.artwork.desktop
            ? "Desktop source checked"
            : "No desktop source verified",
      );
    } catch {
      setNotice("Couldn’t check the icon. Try again.");
    } finally {
      setCheckingIcon(false);
    }
  }
  useEffect(() => {
    if (!app) return;
    let active = true;
    Promise.all([
      request<
        ContactReview & {
          listing: Draft;
          artwork: Artwork;
          capture?: CaptureSummary;
        }
      >(
        "shops/listing?" +
          new URLSearchParams({ app, view: "editor" }).toString(),
      ),
      client.fetchQuery({
        queryKey: ["shops", ""],
        queryFn: () => readShops(""),
        staleTime: 15000,
      }),
    ])
      .then(([data, catalog]) => {
        if (!active) return;
        setReview({
          contacts: data.contacts,
          contacts_error: data.contacts_error,
        });
        setArtwork(data.artwork);
        setCapture(data.capture ?? null);
        const local = client.getQueryData<Draft>(["unsaved-listing", app]);
        setDraft(local ?? data.listing);
        if (local)
          setNotice(
            local.revision === data.listing.revision
              ? "Unsaved changes"
              : "This listing changed elsewhere. Save a copy of your edits before reloading.",
          );
        setSaved(data.listing);
        setShops(catalog.shops);
      })
      .catch((e: unknown) => {
        if (active)
          setError(
            e instanceof Error ? e.message : "Could not load the listing.",
          );
      });
    return () => {
      active = false;
    };
  }, [app, client]);
  useEffect(() => {
    if (!draft || draft === saved) {
      return;
    }
    // Keep private answers in memory across navigation, outside browser storage.
    client.setQueryData(["unsaved-listing", app], draft);
    function warn(e: BeforeUnloadEvent) {
      e.preventDefault();
    }
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [app, draft, saved, client]);
  const back = (
    <button className="back" onClick={onBack}>
      <ArrowLeft size={18} />
      {app || "Street"}
    </button>
  );
  if (!draft || !saved)
    return (
      <div className="pg">
        {back}
        <h1>What people see</h1>
        <p role="status">
          {error ||
            (!app ? "Choose an app on the street." : "Reading the listing…")}
        </p>
      </div>
    );
  const d = draft,
    dirty = d !== saved;
  function edit(patch: Partial<Draft>) {
    const next = { ...d, ...patch };
    const reverted = Object.entries(next).every(
      ([key, value]) => value === saved?.[key as keyof Draft],
    );
    if (reverted) client.removeQueries({ queryKey: ["unsaved-listing", app] });
    setDraft(reverted ? saved : next);
    setNotice("");
    setError("");
  }
  async function save() {
    setSaving(true);
    setError("");
    try {
      const result = await request<Draft>("shops/listing", d, "PUT");
      client.removeQueries({ queryKey: ["unsaved-listing", app] });
      setSaved(result);
      void client.invalidateQueries({ queryKey: ["shops", app] });
      void client.invalidateQueries({ queryKey: ["office-parts", app] });
      setDraft((current) =>
        current === d
          ? result
          : current && { ...current, revision: result.revision },
      );
      setNotice("Draft saved");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the listing.");
    } finally {
      setSaving(false);
    }
  }

  const display = listingPreview(
    d,
    artwork,
    shops,
    lang,
    view,
    setView,
    mode,
    setMode,
  );
  const { shape } = display;
  const language = (
    <div className="chips" role="group" aria-label="Language">
      {Object.entries(languages).map(([key, label]) => (
        <button
          key={key}
          aria-pressed={lang === key}
          onClick={() => setLang(key)}
        >
          {label}
        </button>
      ))}
    </div>
  );
  function upload(file: File) {
    if (
      file.size > 8 * 1024 * 1024 ||
      !["image/png", "image/jpeg"].includes(file.type)
    ) {
      setError("Choose a PNG or JPEG under 8 MiB.");
      return;
    }
    const reader = new FileReader();
    reader.onerror = () => setError("Could not read that picture.");
    reader.onload = () => {
      const image = reader.result;
      if (typeof image !== "string") return;
      if (new Blob([JSON.stringify(d), image]).size > 12 * 1024 * 1024 - 2048) {
        setError(
          "The combined pictures would put this draft over 12 MiB. Choose a smaller file.",
        );
        return;
      }
      setDraft(
        (old) =>
          old && {
            ...old,
            pictures: [
              ...(old.pictures ?? []),
              {
                image,
                id: crypto.randomUUID(),
                version: "",
                shape,
                hidden: false,
                captions: {},
              },
            ],
          },
      );
    };
    reader.readAsDataURL(file);
  }
  return (
    <div className="pg">
      {choose && apps?.length ? (
        <div className="chips" role="group" aria-label="Apps">
          {apps.map((item) => (
            <button
              key={item.app}
              aria-pressed={item.app === app}
              onClick={() => choose(item.app)}
            >
              <img
                src={appIcon(item.app)}
                width={24}
                height={24}
                alt=""
                className="aic"
                onError={(e) => {
                  e.currentTarget.hidden = true;
                }}
              />
              {item.name}
            </button>
          ))}
        </div>
      ) : (
        back
      )}
      <div className="ph0">
        <div>
          <h1>What people see</h1>
        </div>
      </div>
      {choices("Part of the listing", sections, sec, select, "seg wide4 w5")}

      {sec === "Pictures" && (
        <Pictures
          draft={d}
          edit={edit}
          display={display}
          lang={lang}
          language={language}
          capture={capture}
          upload={upload}
        />
      )}
      {sec === "Words" && (
        <ListingWords
          draft={d}
          edit={edit}
          display={display}
          lang={lang}
          language={language}
          hasShops={shops.length > 0}
        />
      )}
      {sec === "Icon" && (
        <ListingIcon
          draft={d}
          edit={edit}
          display={display}
          artwork={artwork}
          checkingIcon={checkingIcon}
          checkIcon={checkIcon}
        />
      )}
      {sec === "Price" && (
        <Pricing
          value={d.price}
          original={saved.price}
          edit={(price) => {
            const original = saved.price;
            const unchanged =
              price.monthly_cents === original.monthly_cents &&
              price.trial_days === original.trial_days &&
              price.tax === original.tax;
            edit({
              price: unchanged
                ? original
                : {
                    ...price,
                    audience:
                      price.monthly_cents === original.monthly_cents
                        ? original.audience
                        : price.audience || "new",
                  },
            });
          }}
          shops={shops}
        />
      )}
      {sec === "Answers" && (
        <Answers
          saved={saved}
          review={review}
          draft={d}
          edit={edit}
          notify={setNotice}
          shops={shops}
        />
      )}
      {(dirty || error || notice) && (
        <div
          style={{
            position: "sticky",
            bottom: 0,
            padding: "8px 0",
            borderTop: "1px solid var(--line)",
            background: "var(--bg)",
            zIndex: 2,
          }}
        >
          {error && <p role="alert">{error}</p>}
          {dirty && (
            <div className="row" style={{ justifyContent: "end" }}>
              <button className="b pri" disabled={saving} onClick={save}>
                {saving ? "Saving…" : "Save draft"}
              </button>
              <button
                className="b txt"
                disabled={saving}
                onClick={() => {
                  client.removeQueries({ queryKey: ["unsaved-listing", app] });
                  setDraft(saved);
                  setNotice("");
                  setError("");
                }}
              >
                Discard edits
              </button>
            </div>
          )}
          {notice && <p role="status">{notice}</p>}
        </div>
      )}
    </div>
  );
}
