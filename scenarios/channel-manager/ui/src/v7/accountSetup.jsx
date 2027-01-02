import { useState } from "react";
import { ArrowLeft, ArrowRight, Check } from "lucide-react";
import { B, Field, Hint, LocalForm, Net } from "./shared";
import { cleanDestination, profileLink } from "./links";

export const welcomeSocial = [
  "Instagram",
  "LinkedIn",
  "X",
  "YouTube",
  "Website",
];

export function Platforms({ net, setNet }) {
  return (
    <div className="networkPicks" role="group" aria-label="Choose a channel">
      {welcomeSocial.map((n) => (
        <button
          key={n}
          aria-pressed={n === net}
          onClick={() => setNet(n)}
          type="button"
        >
          <Net p={n} />
          {n}
          {n === net && <Check />}
        </button>
      ))}
    </div>
  );
}

function validHandle(platform, raw) {
  if (!/[\p{L}\p{N}_]/u.test(raw)) return false;
  switch (platform) {
    case "X":
      return /^\w+$/.test(raw);
    case "Instagram":
      return (
        /^[\w.]+$/.test(raw) &&
        !raw.startsWith(".") &&
        !raw.endsWith(".") &&
        !raw.includes("..")
      );
    case "LinkedIn":
      return /^[\p{L}\p{M}\p{N} _.,&'’-]+$/u.test(raw);
    default:
      return /^[\p{L}\p{M}\p{N}_.-]+$/u.test(raw);
  }
}
export function Connect({ s, finish, baseAccount }) {
  let [net, setNet] = useState(baseAccount?.p || "Instagram"),
    [step, setStep] = useState(baseAccount ? 1 : 0),
    [handle, setHandle] = useState(""),
    [err, setError] = useState(""),
    [attest, setAttested] = useState(false),
    [region, setRegion] = useState(""),
    [proof, setProof] = useState(""),
    [profile, setProfile] = useState("");
  let site = net === "Website",
    raw = handle.trim().replace(/^@/, ""),
    h = site
      ? cleanDestination(raw)
          .replace(/^https:\/\//, "")
          .replace(/\/$/, "")
      : (net === "LinkedIn" ? "" : "@") + raw;
  function next() {
    setError("");
    if (step === 1) {
      if (site ? !h : !validHandle(net, raw))
        return setError(
          site
            ? "Use a site address like vrooli.com."
            : "Enter just the account name, without a link or spaces.",
        );
      if (
        s.accounts.some(
          (a) =>
            a.mode !== "Setup" &&
            a.p === net &&
            a.h.toLowerCase() === h.toLowerCase(),
        )
      )
        return setError(
          "This account is already in Accounts. Use its existing profile.",
        );
    }
    if (step < 2) {
      setStep(step + 1);
      return;
    }
    if (!profile.trim() || !region.trim() || !proof.trim() || !attest)
      return setError(
        "Check the profile, region and ownership before finishing.",
      );
    finish({
      p: net,
      h,
      mode: "Ready",
      profile: profile.trim(),
      region: region.trim(),
      proof: proof.trim(),
      url: site ? cleanDestination(raw) : profileLink(net, h),
    });
  }
  return (
    <LocalForm
      className="connect"
      onSubmit={(e) => {
        e.preventDefault();
        next();
      }}
      data-unsaved={handle || profile || proof ? "" : undefined}
    >
      <div className="stepLine">
        <span>Manual setup · {step + 1} of 3</span>
      </div>
      {step === 0 ? (
        <>
          <h2>Which channel?</h2>
          <Platforms
            net={net}
            setNet={(next) => {
              if (next !== net) {
                setNet(next);
                setHandle("");
                setProfile("");
                setRegion("");
                setProof("");
                setAttested(false);
              }
            }}
          />
          <Hint>
            Only use an account you manage. You’ll stay in control of
            publishing.
          </Hint>
        </>
      ) : (
        <>
          <div className="origin">
            <Net p={net} />
            <div>
              <strong>{net}</strong>
              <small>{step === 2 ? h : "Manual publishing"}</small>
            </div>
          </div>
          {step === 1 ? (
            <>
              <h2>{site ? "Which site do you manage?" : "Who will post?"}</h2>
              <Field
                label={site ? "Site address" : "Public account name"}
                value={handle}
                maxLength={128}
                placeholder={site ? "vrooli.com" : "@yourname"}
                onChange={(e) => {
                  setHandle(e.target.value);
                  setAttested(false);
                  setError("");
                }}
              />
              <small>
                Leave passwords and verification codes in the sign-in app.
              </small>
            </>
          ) : (
            <>
              <h2>Check the account</h2>
              <small>
                Keep a reference to the dedicated browser profile you checked.
                Nothing here signs you in.
              </small>

              <Field
                label="Dedicated browser profile"
                value={profile}
                maxLength={100}
                onChange={(e) => {
                  setProfile(e.target.value);
                  setAttested(false);
                }}
              />
              <Field
                label="Region"
                value={region}
                maxLength={80}
                onChange={(e) => {
                  setRegion(e.target.value);
                  setAttested(false);
                }}
              />
              <Field
                label="Ownership check reference"
                value={proof}
                maxLength={240}
                onChange={(e) => {
                  setProof(e.target.value);
                  setAttested(false);
                }}
                placeholder="Checklist or note ID"
              />
              <label className="row">
                <input
                  type="checkbox"
                  checked={attest}
                  onChange={(e) => {
                    setAttested(e.target.checked);
                    setError("");
                  }}
                />
                I checked the profile, region and ownership.
              </label>
            </>
          )}
        </>
      )}
      {err && <span role="alert">{err}</span>}
      <div className="nextLine">
        {step > (baseAccount ? 1 : 0) && (
          <B
            cls="link"
            onClick={() => {
              setStep(step - 1);
              setError("");
            }}
          >
            <ArrowLeft />
            Back
          </B>
        )}
        <B type="submit" cls="primary">
          {step === 2 ? "Finish manual setup" : "Continue"}
          <ArrowRight />
        </B>
      </div>
    </LocalForm>
  );
}
