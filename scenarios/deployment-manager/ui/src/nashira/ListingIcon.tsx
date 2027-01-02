import type { ListingPreview } from "./ListingPreview";
import type { Draft, Artwork, EditListing } from "./listingTypes";
export function ListingIcon({
  draft: d,
  edit,
  display,
  artwork,
  checkingIcon,
  checkIcon,
}: {
  draft: Draft;
  edit: EditListing;
  display: ListingPreview;
  artwork: Artwork;
  checkingIcon: boolean;
  checkIcon: () => Promise<void>;
}) {
  const { words, icon, dark, light, accent } = display;
  return (
    <div className="two w lst">
      <div>
        {artwork.desktop === "invalid" && (
          <div className="icon-warning" role="alert">
            <b>The desktop icon won’t build</b>
            <p>
              Mac, Windows and Linux need a square PNG with a visible mark.
              Apply the desktop icon in Brand Manager, then check again.
            </p>
            <button
              className="b pri"
              disabled={checkingIcon}
              onClick={() => void checkIcon()}
            >
              Check again
            </button>
          </div>
        )}
        <div className="cuts">
          {Object.entries({
            r22: "App Store",
            r20: "Google Play",
            r50: "On an Android phone",
            r23: "Mac",
            r0: "Windows",
            r12: "Linux",
            tabi: "In a browser tab",
          }).map(([cut, label]) => (
            <figure key={cut}>
              <span className={"cut " + cut}>
                {["r23", "r0", "r12"].includes(cut) ? (
                  artwork.desktop === "invalid" ? (
                    <span
                      className="rejected-icon"
                      role="img"
                      aria-label={label + " icon rejected"}
                    />
                  ) : (
                    icon(76, artwork.desktop_icon)
                  )
                ) : (
                  icon(cut === "tabi" ? 20 : 76)
                )}
                {cut === "tabi" && <b>{d.name}</b>}
              </span>
              <figcaption>{label}</figcaption>
            </figure>
          ))}
        </div>
        <h2>The wide banner</h2>
        <div className="ban" style={{ background: dark, color: accent }}>
          {icon(64)}
          <b>{words.short || d.name}</b>
        </div>
        <p className="mut">Only Google asks for this one.</p>
      </div>
      <div>
        <h2>Colours</h2>
        <div className="sws">
          {[dark, light, accent].map((c) => (
            <span key={c}>
              <i style={{ background: c }} />
              <small>{c}</small>
            </span>
          ))}
        </div>
        <label className="field">
          <span>Brand Manager reference</span>
          <input
            value={d.brand}
            onChange={(e) => edit({ brand: e.target.value })}
          />
        </label>
        <p className="mut">
          {artwork.icon
            ? "Preview from the app’s web icon."
            : "No web icon found. Showing an initial."}{" "}
          {artwork.desktop === "dedicated"
            ? "Desktop previews use the separate desktop source. "
            : artwork.desktop === "web"
              ? "Desktop builds can use this web icon. "
              : ""}
          Installed icons still need a device check.
        </p>
      </div>
    </div>
  );
}
