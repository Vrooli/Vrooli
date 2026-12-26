import type { ReactNode } from "react";
import type { ListingPreview } from "./ListingPreview";
import { ArrowLeft, ArrowRight, X, Plus, Upload } from "lucide-react";
import { Frame } from "./ListingFrame";
import type {
  Draft,
  Picture,
  EditListing,
  CaptureSummary,
} from "./listingTypes";
const looks = ["Bold", "Calm", "Night", "Plain"];

export function Pictures({
  draft: d,
  edit,
  display,
  lang,
  language,
  capture,
  upload,
}: {
  draft: Draft;
  edit: EditListing;
  display: ListingPreview;
  lang: string;
  language: ReactNode;
  capture: CaptureSummary | null;
  upload: (file: File) => void;
}) {
  const { shop, shape, pics, visible, hidden, poster, look, preview } = display;
  function move(p: Picture, index: number) {
    const to = visible[index];
    if (to)
      edit({
        pictures: pics.map((item) =>
          item === p ? to : item === to ? p : item,
        ),
      });
  }
  function patchPic(p: Picture, patch: Partial<Picture>) {
    edit({
      pictures: pics.map((item) => (item === p ? { ...item, ...patch } : item)),
    });
  }
  return (
    <div className="two w lst">
      <div>
        <div className="looks" role="group" aria-label="Look">
          {looks.map((l) => (
            <button
              key={l}
              aria-pressed={(d.look || "bold") === l.toLowerCase()}
              onClick={() => edit({ look: l.toLowerCase() })}
            >
              <Frame shape="tall" poster>
                {poster(
                  pics.find((p) => p.shape === "tall" && !p.hidden) ??
                    visible[0],
                  0,
                  l.toLowerCase(),
                  "tall",
                )}
              </Frame>
              <span>{l}</span>
            </button>
          ))}
        </div>
        {language}
        {capture && (
          <p className="mut" title={capture.digest}>
            {capture.changed === 1
              ? "1 picture"
              : `${capture.changed} pictures`}{" "}
            changed in {capture.version}. Your edits are kept.
          </p>
        )}
        <div className={"posters " + shape}>
          {visible.map((p, i) => (
            <figure key={p.id}>
              <Frame shape={shape} poster>
                {poster(p, i)}
              </Frame>
              <div className="pm">
                <button
                  aria-label={"Move picture " + String(i + 1) + " earlier"}
                  disabled={!i}
                  onClick={() => move(p, i - 1)}
                >
                  <ArrowLeft size={18} />
                </button>
                <button
                  aria-label={"Leave picture " + String(i + 1) + " out"}
                  onClick={() => patchPic(p, { hidden: true })}
                >
                  <X size={18} />
                </button>
                <button
                  aria-label={"Move picture " + String(i + 1) + " later"}
                  disabled={i === visible.length - 1}
                  onClick={() => move(p, i + 1)}
                >
                  <ArrowRight size={18} />
                </button>
              </div>
              {look !== "plain" && (
                <textarea
                  aria-label={"Words on picture " + String(i + 1)}
                  rows={2}
                  maxLength={44}
                  value={p.captions?.[lang] ?? ""}
                  onChange={(e) =>
                    patchPic(p, {
                      captions: { ...p.captions, [lang]: e.target.value },
                    })
                  }
                />
              )}
              {!p.image.startsWith("preview:") && (
                <label className="field">
                  <span>Version</span>
                  <input
                    value={p.version}
                    onChange={(e) => patchPic(p, { version: e.target.value })}
                  />
                </label>
              )}
            </figure>
          ))}
          {hidden.length > 0 && (
            <button
              className="addp"
              onClick={() =>
                edit({
                  pictures: pics.map((p) =>
                    hidden.includes(p) ? { ...p, hidden: false } : p,
                  ),
                })
              }
            >
              <Plus size={22} />
              <span>{hidden.length} left out</span>
            </button>
          )}
        </div>
        {visible.some((p) => p.image.startsWith("preview:")) && (
          <p className="mut">
            Preview artwork. Add captures from the release before submission.
          </p>
        )}
        {shop?.reviewer === "Microsoft" && (
          <p className="mut">Microsoft gets the screens alone.</p>
        )}
        <label className="b">
          <Upload size={18} />
          Use my own
          <input
            type="file"
            className="sr"
            accept="image/png,image/jpeg"
            onChange={(e) => {
              const file = e.target.files?.[0];
              if (file) upload(file);
              e.target.value = "";
            }}
          />
        </label>
      </div>
      {preview}
    </div>
  );
}
