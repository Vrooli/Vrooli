import { useQueryClient } from "@tanstack/react-query";
import { ArrowUpRight, CircleAlert, FileUp, Undo2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { ApiError } from "../api/client";
import { licenseKey, readLicense, readOffer, useLicense, type DesktopLicense, type HouseholdOffer } from "../api/license";
import { explainError } from "../app/problems";
import { useWords } from "../app/words";
import { getCurrentLocale } from "../i18n";
import { HouseholdPrints } from "./HouseholdPrints";
import "./household.css";

const label = {
  free: "One photo at a time",
  active: "Active on this computer",
  newer_release: "This release came out after your year of updates.",
  refunded: "This purchase was refunded.",
  unavailable: "Choose your license file again to restore access.",
  not_included: "This license does not include batch editing.",
};

type Options = { context?: "studio" | "paused"; onActivated?: () => void };

export function LicenseSettings() {
  const w = useWords();
  const license = useLicense();
  const section = useRef<HTMLElement>(null);
  const requested = window.location.hash === "#household";
  const enabled = license.data?.enabled;
  useEffect(() => {
    if (enabled && requested) section.current?.scrollIntoView({ block: "center" });
  }, [enabled, requested]);
  if (!enabled && (!requested || license.data)) return null;
  return <section ref={section} id="household">
    <h2>{w("Household license")}</h2>
    <LicenseOptions license={license} />
  </section>;
}

export function LicenseOptions({ license, ...options }: Options & { license: ReturnType<typeof useLicense> }) {
  const w = useWords();
  const { data, error, isFetching, refetch } = license;
  const forbidden = error instanceof ApiError && error.status === 403;
  if (error || !data?.enabled) return <div className="hh-wait">
    {isFetching ? <p role="status">{w("Checking…")}</p> : <>
      <p role="alert">{w(forbidden ? "Only the desktop owner can manage this license." : "Could not check this computer’s license.")}</p>
      {!forbidden && <button className="line" onClick={() => void refetch()}>{w("Check again")}</button>}
    </>}
  </div>;
  return <Household data={data} {...options} />;
}

function Household({ data, context, onActivated }: Options & { data: DesktopLicense }) {
  const w = useWords();
  const client = useQueryClient();
  const picker = useRef<HTMLInputElement>(null);
  const review = useRef<HTMLAnchorElement>(null);
  const chooseFile = useRef<HTMLButtonElement>(null);
  const request = useRef<AbortController | undefined>(undefined);
  const [pending, setPending] = useState<"price" | "file">();
  const [error, setError] = useState("");
  const [offer, setOffer] = useState<HouseholdOffer>();
  const [returning, setReturning] = useState(false);
  const origin = data.shop_origin;
  const canBuy = !!origin && !data.batch && data.status !== "unavailable" && data.status !== "not_included";
  const showPrice = canBuy && !returning;
  const active = data.batch;
  const description = context === "paused" ? "Choose a license for this version to resume. Completed photos won’t be edited twice."
    : context === "studio" ? "Try these steps on three photos, then decide whether to edit the rest. You can undo them together."
    : "Editing one photo at a time is free. A household license lets you apply the same steps to more photos.";
  const locale = getCurrentLocale();
  const price = offer && new Intl.NumberFormat(locale, { style: "currency", currency: offer.currency, currencyDisplay: "code" }).format(offer.amount_cents / 100);
  useEffect(() => () => request.current?.abort(), []);
  // The previous price button or link disappears at each handoff. Leave
  // keyboard users at the next step unless they have moved elsewhere.
  useEffect(() => {
    if (offer && document.activeElement === document.body) {
      (returning ? chooseFile : review).current?.focus();
    }
  }, [offer, returning]);

  async function checkPrice() {
    if (pending) return;
    const controller = new AbortController();
    request.current = controller;
    setPending("price");
    setError("");
    try {
      setOffer(await readOffer(controller.signal));
    } catch (cause) {
      const missing = cause instanceof ApiError && cause.status === 404;
      setError(missing ? "The shop has no matching household offer right now." : "Could not confirm the price. Try again later.");
    } finally {
      setPending(undefined);
    }
  }

  async function choose(file?: File) {
    if (!file || pending) return;
    setPending("file");
    setError("");
    try {
      const current = await readLicense(file);
      await client.cancelQueries({ queryKey: licenseKey });
      client.setQueryData(licenseKey, current);
      setReturning(false);
      setOffer(undefined);
      if (current.batch) onActivated?.();
    } catch (cause) {
      const info = explainError(cause);
      if (info.kind === "connection" || info.kind === "timeout" || info.kind === "response") {
        setError("Could not check this computer’s license.");
        void client.invalidateQueries({ queryKey: licenseKey });
      } else {
        setError(cause instanceof ApiError ? info.message : "Could not open that file.");
      }
    } finally {
      setPending(undefined);
    }
  }

  return <div className="hh-panel">
    <HouseholdPrints file={returning} />
    <div className="hh-summary">
      <div className="hh-about" role="status">
        <div className="hh-name">
          <h3>{w(returning ? "Bring your license back here" : context && data.status === "free" ? "Household license" : label[data.status])}</h3>
          {showPrice && offer && <span className="hh-price"><bdi>{price}</bdi> <small>{w("once")}</small></span>}
        </div>
        {showPrice && offer?.test && <p className="hh-test">{w("Test checkout only")}</p>}
        {!returning && data.updates_through && data.status !== "refunded" && <p className="soft">
          {w("Updates included through")} <time dateTime={data.updates_through}>{new Date(data.updates_through).toLocaleDateString(locale, { timeZone: "UTC", dateStyle: "long" })}</time>
        </p>}
      </div>
      {returning ? <>
        <p>{w("Finish in your browser. Sign in with your checkout email and choose Save license in your account.")}</p>
        <p className="soft">{w("Choose the downloaded .vrooli-license file below. If you already paid, check your account before paying again.")}</p>
      </> : active ? <>
        <p>{w("Use Do this to more on a group of photos. This version keeps working after your year of updates.")}</p>
        <p className="soft">{w("Open the same file on another computer at home. For a refund, use your shop account and import the refund record here.")}</p>
      </> : <>
        <p>{w(description)}</p>
        <p className="soft">{w(canBuy ? "Pay once for your household. Get a year of updates and keep using those versions offline." :
          "Choose the file from your purchase. You can use the same file on another computer at home, even offline.")}</p>
      </>}
    </div>
    {error && <p role="alert"><CircleAlert size={18} aria-hidden="true"/>{w(error)}</p>}
    <div className="hh-actions">
      {showPrice && (offer ?
        <a ref={review} className="solid" href={origin + "/checkout?price_id=" + offer.price_id + "&household_app=image-tools&feature=batch"}
          target="_blank" rel="noopener noreferrer" onClick={() => { setError(""); setReturning(true); }}>
          {w("Review purchase")} <ArrowUpRight size={18} aria-hidden="true"/>
        </a> :
        <button type="button" className="solid" disabled={!!pending} onClick={() => void checkPrice()}>
          {w(pending === "price" ? "Checking the shop…" : "Check price online")}
        </button>)}
      <input type="file" hidden ref={picker} accept=".vrooli-license" onChange={event => {
        void choose(event.currentTarget.files?.[0]);
        event.currentTarget.value = "";
      }} />
      <button ref={chooseFile} type="button" className={showPrice || active ? "line" : "solid"} disabled={!!pending} onClick={() => picker.current?.click()}>
        <FileUp size={17} aria-hidden="true"/>{w(pending === "file" ? "Checking…" : "Choose license file")}
      </button>
      {origin && <a className="line" href={origin + "/account?household=image-tools"} target="_blank" rel="noopener noreferrer">
        {w(active ? "Manage purchase" : "Find my license")} <ArrowUpRight size={16} aria-hidden="true"/>
      </a>}
      {returning && <button type="button" className="line" onClick={() => { setReturning(false); setError(""); }}>
        <Undo2 size={16} aria-hidden="true"/>{w("Back to options")}
      </button>}
    </div>
  </div>;
}
