import type { Shop } from "./shops";
import { choices } from "./ListingChoices";
import { Search } from "lucide-react";
import { Frame } from "./ListingFrame";
import type { Draft, Artwork, Shape, Picture } from "./listingTypes";
const previews = import.meta.glob<string>("./listing-assets/*.webp", {
  eager: true,
  query: "?url",
  import: "default",
});
function shortLine(line: string, max: number) {
  const chars = Array.from(line);
  if (chars.length <= max) return line;
  for (let i = max; i > 0; i--) {
    if (/\p{White_Space}/u.test(chars[i] ?? "")) {
      return chars.slice(0, i).join("").trim();
    }
  }
  return chars.slice(0, max).join("");
}

export function listingPreview(
  d: Draft,
  artwork: Artwork,
  shops: Shop[],
  lang: string,
  view: string,
  setView: (id: string) => void,
  mode: string,
  setMode: (mode: string) => void,
) {
  const shop = shops.find((s) => s.id === view) ?? shops[0];
  const tall = shop?.accepts.some((a) => a === "android" || a === "ios");
  const shape: Shape = tall ? "tall" : "wide";
  const pics = d.pictures ?? [],
    visible = pics.filter((p) => p.shape === shape && !p.hidden),
    hidden = pics.filter((p) => p.shape === shape && p.hidden);
  const words =
    lang === "en"
      ? d
      : (d.translations?.[lang] ?? {
          short: "",
          keywords: "",
          description: "",
        });
  const [dark, light, accent] = artwork.colors ?? [
    "#17215A",
    "#EEEFFF",
    "#FFD458",
  ];
  const icon = (size: number, src = artwork.icon) =>
    src ? (
      <img
        className="aic"
        width={size}
        height={size}
        style={{ width: size, height: size }}
        src={src}
        alt={d.name}
      />
    ) : (
      <span
        className="aic"
        style={{
          width: size,
          height: size,
          background: light,
          color: dark,
          display: "grid",
          placeItems: "center",
        }}
      >
        {d.name.slice(0, 1)}
      </span>
    );
  const look = shop?.reviewer === "Microsoft" ? "plain" : d.look || "bold";
  function poster(
    p: Picture | undefined,
    i: number,
    style = look,
    k: Shape = shape,
  ) {
    const image = p?.image.startsWith("preview:")
      ? previews["./listing-assets/" + p.image.slice(8)]
      : p?.image;
    const colors =
      style === "calm"
        ? { background: "#F7F3EA", color: dark }
        : style === "night"
          ? { background: "#0B0C12", color: accent }
          : style === "plain"
            ? { background: "#fff" }
            : {
                background: i % 2 ? light : dark,
                color: i % 2 ? dark : "#fff",
              };
    return (
      <span
        className={"in poster " + k + " " + style}
        aria-hidden="true"
        style={colors}
      >
        {style !== "plain" && <b>{p?.captions?.[lang] ?? (p ? "" : d.name)}</b>}
        {image && (
          <span className="dev">
            <img src={image} alt="" style={{ objectPosition: "50% 0" }} />
          </span>
        )}
      </span>
    );
  }
  const length = Array.from(words.short).length;
  const shorter = shops.flatMap(({ id, name, limits }) => {
    const limit = limits?.short;
    if (!limit || limit < 1 || length <= limit) return [];
    const key = id + ".short" + (lang === "en" ? "" : "." + lang);
    const suggestion = shortLine(words.short, limit);
    return [{ id, name, key, limit, suggestion, custom: d.overrides?.[key] }];
  });
  const selectedLine = shorter.find((s) => s.id === shop?.id);
  const summary = selectedLine
    ? selectedLine.custom?.trim() || selectedLine.suggestion
    : words.short;
  const search = mode === "In a search";
  const ghost = (
    <div className="gh">
      <i />
      <div>
        <u />
        <u />
      </div>
      <s />
    </div>
  );
  const preview = (
    <div className="pv">
      <h2>In the shop</h2>
      <div className="chips" role="group" aria-label="Shop to look at">
        {shops.map((s) => (
          <button
            key={s.id}
            aria-pressed={shop?.id === s.id}
            onClick={() => setView(s.id)}
          >
            {s.name}
          </button>
        ))}
      </div>
      {tall &&
        choices("Where", ["Its page", "In a search"], mode, setMode, "seg sm")}
      <div className={"pvf " + shape}>
        <Frame shape={shape}>
          <span className="in" aria-hidden="true">
            {tall ? (
              <div className={"ph1 " + (view === "play" ? "android" : "ios")}>
                <div className="sb">
                  <b>9:14</b>
                  <i />
                </div>
                <small className="srch">
                  <Search
                    size={13}
                    style={{ display: "inline", marginRight: 5 }}
                  />
                  {d.category}
                </small>
                {search && ghost}
                <div className={search ? "gh us" : "sth"}>
                  {icon(search ? 52 : 74)}
                  <div>
                    <b>{d.name}</b>
                    <small>{summary}</small>
                    {!search && <span className="get">Get</span>}
                  </div>
                  {search && <span className="get">Get</span>}
                </div>
                <div className={search ? "shelfp" : "shots"}>
                  {visible.slice(0, search ? 3 : 2).map((p, i) => (
                    <span className={search ? "mini" : "mini two2"} key={p.id}>
                      {poster(p, i)}
                    </span>
                  ))}
                </div>
                {search && (
                  <>
                    {ghost}
                    {ghost}
                  </>
                )}
              </div>
            ) : (
              <div
                style={{
                  background: light,
                  color: dark,
                  padding: 24,
                  height: "100%",
                }}
              >
                <div className="sth">
                  {icon(54)}
                  <div>
                    <b>{d.name}</b>
                    <small>{summary}</small>
                  </div>
                </div>
                <div style={{ width: 435, margin: "auto" }}>
                  <Frame shape="wide" poster>
                    {poster(visible[0], 0)}
                  </Frame>
                </div>
              </div>
            )}
          </span>
        </Frame>
      </div>
    </div>
  );

  return {
    shop,
    shape,
    pics,
    visible,
    hidden,
    words,
    icon,
    look,
    poster,
    dark,
    light,
    accent,
    length,
    shorter,
    preview,
  };
}
export type ListingPreview = ReturnType<typeof listingPreview>;
