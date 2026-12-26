import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { ApiError } from "../api/client";
import { licenseKey, readLicense, useLicense } from "../api/license";
import { useWords } from "../app/words";

export function LicenseSettings() {
  const w = useWords();
  const { data } = useLicense();
  const client = useQueryClient();
  const picker = useRef<HTMLInputElement>(null);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const section = useRef<HTMLElement>(null);
  useEffect(() => {
    if (data?.enabled && window.location.hash === "#household") {
      section.current?.scrollIntoView({ block: "center" });
    }
  }, [data?.enabled]);
  if (!data?.enabled) return null;

  async function choose(file?: File) {
    if (!file) return;
    setPending(true);
    setError("");
    try {
      const current = await readLicense(file);
      await client.cancelQueries({ queryKey: licenseKey });
      client.setQueryData(licenseKey, current);
    } catch (e) {
      setError(e instanceof ApiError ? e.message.replace(/^[a-z_]+: /, "") : "Could not open that file.");
    } finally {
      setPending(false);
    }
  }

  const label = {
    free: "One photo at a time",
    active: "Household license on this computer",
    newer_release: "This release came out after your year of updates.",
    refunded: "This purchase was refunded.",
    unavailable: "Choose your license file again to restore access.",
  }[data.status];

  return (
    <section ref={section} id="household">
      <h2>{w("Household license")}</h2>
      <div className="ht-row">
        <span role="status">
          {w(label)}
          {data.updates_through && data.status !== "refunded" && (
            <small>{w("Updates included through")} {new Date(data.updates_through).toLocaleDateString(undefined, { timeZone: "UTC", dateStyle: "long" })}</small>
          )}
        </span>
      </div>
      <p className="soft">
        {w(data.batch
          ? "Use Do this to more on a group of photos. This version keeps working after your year of updates."
          : "Editing one photo at a time is free. A household license lets you apply the same steps to more photos.")}
      </p>
      <p className="soft">{w("Choose the file from your purchase. You can use the same file on another computer at home, even offline.")}</p>
      <input type="file" hidden ref={picker} accept=".vrooli-license" onChange={event => {
        void choose(event.currentTarget.files?.[0]);
        event.currentTarget.value = "";
      }} />
      <button type="button" className="line" disabled={pending} onClick={() => picker.current?.click()}>
        {w(pending ? "Checking…" : "Choose license file")}
      </button>
      {error && <p role="alert">{w(error)}</p>}
    </section>
  );
}
