import type { ReactNode } from "react";
import type { ListingPreview } from "./ListingPreview";
import type { Draft, Words, EditListing } from "./listingTypes";
export function ListingWords({
  draft: d,
  edit,
  display,
  lang,
  language,
  hasShops,
}: {
  draft: Draft;
  edit: EditListing;
  display: ListingPreview;
  lang: string;
  language: ReactNode;
  hasShops: boolean;
}) {
  const { words, shorter, length, preview } = display;
  function write(patch: Partial<Words>) {
    edit(
      lang === "en"
        ? patch
        : {
            translations: { ...d.translations, [lang]: { ...words, ...patch } },
          },
    );
  }

  function setLine(key: string, value?: string) {
    const { [key]: previous, ...overrides } = d.overrides ?? {};
    if (previous === value) return;
    if (value !== undefined) overrides[key] = value;
    edit({ overrides });
  }
  const bytes = 100 - new TextEncoder().encode(words.keywords).length;
  return (
    <div className="two w lst">
      <div>
        {language}
        <label className="field">
          <span>Name</span>
          <input
            data-in="name"
            maxLength={30}
            value={d.name}
            onChange={(e) => edit({ name: e.target.value })}
          />
        </label>
        <label className="field">
          <span>One line</span>
          <input
            data-in="line"
            value={words.short}
            onChange={(e) =>
              write({
                short: Array.from(e.target.value).slice(0, 80).join(""),
              })
            }
          />
        </label>
        {shorter.map(({ id, name, key, limit, suggestion, custom }) => (
          <div className="field sub" key={key}>
            <label>
              <span>
                {name} allows {limit} characters, so it gets
              </span>
              <input
                data-in="short"
                data-shop={id}
                value={custom ?? suggestion}
                onChange={(e) =>
                  setLine(
                    key,
                    Array.from(e.target.value).slice(0, limit).join(""),
                  )
                }
                onBlur={() => {
                  if (custom !== undefined && !custom.trim()) setLine(key);
                }}
              />
            </label>
            {custom !== undefined && (
              <button
                type="button"
                className="lnk"
                onClick={() => setLine(key)}
              >
                Use suggested line for {name}
              </button>
            )}
          </div>
        ))}
        {shorter.length === 0 && (
          <p className="mut lim">
            {length} {length === 1 ? "character" : "characters"}
            {length && hasShops ? ". Fits everywhere" : ""}
          </p>
        )}
        <label className="field">
          <span>The longer story</span>
          <textarea
            rows={7}
            maxLength={4000}
            value={words.description}
            onChange={(e) => write({ description: e.target.value })}
          />
        </label>
        <label className="field">
          <span>What people would search for</span>
          <input
            data-in="keys"
            value={words.keywords}
            onChange={(e) => write({ keywords: e.target.value })}
          />
        </label>
        <p className="mut lim">{bytes} bytes left for the App Store</p>
        <label className="field">
          <span>Which shelf</span>
          <select
            value={d.category}
            onChange={(e) => edit({ category: e.target.value })}
          >
            <option value="">Choose a shelf</option>
            {[
              "Food and drink",
              "Health and fitness",
              "Productivity",
              "Photo and video",
              "Tools",
              "Music",
            ].map((c) => (
              <option key={c}>{c}</option>
            ))}
          </select>
        </label>
      </div>
      {preview}
    </div>
  );
}
