import { useState, useRef, useEffect } from "react";
import { B, Camera, Check, ChevronRight, Clock3, Field, LocalForm, Net, PenLine, Sheet, sky } from "./shared";
import { Building2 } from "lucide-react";
import { SRow } from "./settingsControls";

const photoKey = "channel-manager.avatar";
function readPhoto() {
  try {
    return localStorage.getItem(photoKey) || "";
  } catch {
    return "";
  }
}
export const initials = (n) =>
  n
    .trim()
    .split(/\s+/)
    .slice(0, 2)
    .map((p) => Array.from(p)[0])
    .join("")
    .toUpperCase();
const tones = ["#2455e7", "#147568", "#9b413a", "#6042af", "#244361"];
export function Monogram({ prefs, large = false }) {
  const photo = prefs.photo ?? readPhoto();
  if (photo)
    return (
      <img
        className={"sf-monogram" + (large ? " sf-big" : "")}
        src={photo}
        alt=""
      />
    );
  return (
    <span
      className={"sf-monogram" + (large ? " sf-big" : "")}
      style={{ "--tone": tones[prefs.colour] }}
      aria-hidden
    >
      {initials(prefs.name) || "·"}
    </span>
  );
}
const zones = [
  "America/New_York",
  "America/Chicago",
  "America/Denver",
  "America/Los_Angeles",
  "Europe/London",
  "Europe/Berlin",
  "Asia/Dubai",
  "Asia/Kolkata",
  "Asia/Tokyo",
  "Australia/Sydney",
  "UTC",
];
function clockAt(z) {
  return new Intl.DateTimeFormat("en-US", {
    timeZone: z,
    hour: "numeric",
    minute: "2-digit",
    timeZoneName: "short",
  }).format(new Date());
}
export function PrivateProfile({
  prefs: workspace,
  save,
  s,
  flash,
  showProfile,
  jump,
  editing: auto,
  resetEdit,
  billing,
}) {
  const prefs = { ...workspace, photo: readPhoto() };
  useEffect(() => {
    resetEdit();
  }, []);
  const [editing, E] = useState(auto),
    [d, S] = useState(prefs);
  const photoRevision = useRef(0),
    picker = useRef(null),
    [err, error] = useState("");
  function start() {
    photoRevision.current++;
    S(prefs);
    error("");
    E(true);
  }
  function photo(file) {
    if (!file) return;
    const revision = ++photoRevision.current;
    if (
      !["image/png", "image/jpeg", "image/webp"].includes(file.type) ||
      file.size > 3 * 1024 * 1024
    ) {
      error("Choose a JPG, PNG or WebP under 3 MB.");
      return;
    }
    let reader = new FileReader();
    reader.onload = async () => {
      const img = new window.Image();
      img.src = reader.result;
      try {
        await img.decode();
        if (revision !== photoRevision.current) return;
        const canvas = document.createElement("canvas");
        canvas.width = canvas.height = 256;
        const side = Math.min(img.width, img.height);
        canvas
          .getContext("2d")
          .drawImage(
            img,
            (img.width - side) / 2,
            (img.height - side) / 2,
            side,
            side,
            0,
            0,
            256,
            256,
          );
        S((prev) => ({ ...prev, photo: canvas.toDataURL("image/webp", 0.9) }));
        error("");
      } catch {
        if (revision === photoRevision.current)
          error("Could not read this image. Try a different photo.");
      }
    };
    reader.onerror = () =>
      revision === photoRevision.current && error("Could not read this file.");
    reader.readAsDataURL(file);
  }
  const social = s.accounts.find((a) => a.p === "Instagram") || s.accounts[0];
  function commit() {
    if (!d.name.trim()) return;
    if (prefs.photo !== d.photo) {
      try {
        if (d.photo) localStorage.setItem(photoKey, d.photo);
        else localStorage.removeItem(photoKey);
      } catch {
        error("Enable local storage to change your photo.");
        return;
      }
    }
    save(
      { name: d.name.trim(), colour: d.colour, zone: d.zone },
      "Updated local profile",
    );
    E(false);
    flash("Profile updated");
  }
  return (
    <div className="sf-stack sf-in">
      <div className="sf-hero">
        <div className="sf-cover" style={{ "--art": "url(" + sky + ")" }}>
          <Monogram prefs={prefs} large />
          <div>
            <div className="cap">Private workspace</div>
            <h2>{prefs.name}</h2>
            <B cls="link" onClick={start}>
              Edit profile <PenLine />
            </B>
          </div>
        </div>
      </div>
      <div className="sf-lines">
        <SRow
          icon={Clock3}
          label={clockAt(prefs.zone)}
          detail={
            prefs.zone.replaceAll("_", " ") + " · Planner uses this time zone."
          }
          next={start}
        />
        <SRow
          icon={Building2}
          label="Business account"
          detail={billing.info.who + " · Controls plan access and credits"}
          next={() => jump("billing")}
        />
      </div>
      <section>
        <h2>What your audience sees</h2>
        <div className="sf-lines">
          {social ? (
            <button
              className="sf-row"
              onClick={() => showProfile(s.accounts.indexOf(social))}
            >
              <Net p={social.p} />
              <span className="grow">
                <b>{social.h}</b>
                <small>
                  Your {social.p} name stays the same when you edit this
                  profile.
                </small>
              </span>
              <ChevronRight />
            </button>
          ) : (
            <SRow
              label="Add a channel"
              detail="Public posts use the channel’s identity."
              next={() => jump("publishing")}
            />
          )}
        </div>
      </section>
      {editing && (
        <Sheet title="Edit profile" close={() => E(false)}>
          <div className="body">
            <div className="sf-preview">
              <Monogram prefs={d} large />
              <strong>{d.name.trim() || "Your name"}</strong>
            </div>
            <LocalForm
              data-unsaved={
                d.photo !== prefs.photo ||
                d.name !== prefs.name ||
                d.colour !== prefs.colour ||
                d.zone !== prefs.zone
                  ? ""
                  : undefined
              }
              onSubmit={commit}
            >
              <Field
                label="Display name"
                name="name"
                value={d.name}
                onChange={(e) => S({ ...d, name: e.target.value })}
                autoComplete="off"
                required
                maxLength={42}
              />
              {!d.name.trim() && (
                <small role="alert">Enter a name to save this profile.</small>
              )}
              <div>
                <input
                  hidden
                  type="file"
                  aria-label="Choose profile photo"
                  ref={picker}
                  accept="image/png,image/jpeg,image/webp"
                  onChange={(e) => {
                    photo(e.target.files[0]);
                    e.target.value = "";
                  }}
                />
                <B cls="line" onClick={() => picker.current.click()}>
                  <Camera />
                  {d.photo ? "Change photo" : "Add photo"}
                </B>
                {d.photo && (
                  <B
                    onClick={() => {
                      photoRevision.current++;
                      S({ ...d, photo: "" });
                      error("");
                    }}
                  >
                    Use initials
                  </B>
                )}
                <small>Local only · JPG, PNG or WebP up to 3 MB</small>
                {err && <small role="alert">{err}</small>}
              </div>
              {!d.photo && (
                <div>
                  <b>Avatar color</b>
                  <div className="sf-colors">
                    {tones.map((c, i) => (
                      <B
                        key={c}
                        aria-label={
                          ["Blue", "Green", "Terracotta", "Violet", "Navy"][i]
                        }
                        aria-pressed={d.colour === i}
                        onClick={() => S({ ...d, colour: i })}
                      >
                        <i style={{ background: c }}>
                          {d.colour === i && <Check />}
                        </i>
                      </B>
                    ))}
                  </div>
                </div>
              )}
              <Field label="Local time zone">
                <select
                  aria-label="Local time zone"
                  value={d.zone}
                  onChange={(e) => S({ ...d, zone: e.target.value })}
                >
                  {[
                    ...new Set([
                      ...zones,
                      ...(Intl.supportedValuesOf?.("timeZone") || []),
                    ]),
                  ].map((z) => (
                    <option key={z} value={z}>
                      {z.replaceAll("_", " ")}
                    </option>
                  ))}
                </select>
              </Field>
              <small>{clockAt(d.zone)} · Current time</small>
              <B type="submit" cls="primary" disabled={!d.name.trim()}>
                Save profile
              </B>
            </LocalForm>
          </div>
        </Sheet>
      )}
    </div>
  );
}
