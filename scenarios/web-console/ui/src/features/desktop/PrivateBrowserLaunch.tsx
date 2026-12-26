import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@vrooli/react-component-library/Button/2";
import { API_BASE_WITH_SUFFIX } from "../../api/client";
import { strings } from "../../consts/strings";
import { errorReference, logActionFailure, requireSuccessfulResponse, type ErrorInfo } from "../../lib/errors";

const targets = {
  "device-control": "Device Control",
  "source-ledger": "Source Ledger",
  "vrooli-memory": "Vrooli Memory",
} as const;

type Target = keyof typeof targets;

function privateLaunchURL(value: unknown): URL {
  if (typeof value !== "string") throw new Error("Private link unavailable.");
  const url = new URL(value);
  if (url.protocol !== "http:" || !/^[a-z2-7]+\.localhost$/.test(url.hostname) || !url.port ||
    url.username || url.password || url.pathname !== "/_vrooli/open" || url.search || !/^#[A-Z2-7]+$/.test(url.hash)) {
    throw new Error("Private link unavailable.");
  }
  return url;
}

export async function requestPrivateBrowserLink(target: Target, signal?: AbortSignal): Promise<string> {
  const endpoint = new URL(`${API_BASE_WITH_SUFFIX}/private-browser/${target}`, window.location.href);
  if (endpoint.origin !== window.location.origin) throw new Error("Same-origin desktop endpoint required.");
  const token = await window.desktop?.auth?.getLocalSessionToken?.();
  if (!token) throw new Error("Local desktop session unavailable.");
  const response = await fetch(endpoint.href, {
    method: "POST", headers: { "X-Vrooli-Local-Session": token }, credentials: "omit", cache: "no-store", redirect: "error", ...(signal && { signal }),
  });
  const result = await (await requireSuccessfulResponse(response, "Private browser link request failed")).json() as { url?: unknown };
  return privateLaunchURL(result.url).href;
}

export function PrivateBrowserLaunch({ open }: { open: boolean }) {
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string, options?: Record<string, unknown>) => string;
  const [available, setAvailable] = useState(false);
  const [pending, setPending] = useState<Target>();
  const [link, setLink] = useState<{ url: string; target: Target }>();
  const [error, setError] = useState<ErrorInfo>();

  useEffect(() => {
    let active = true;
    setLink(undefined);
    setError(undefined);
    const auth = window.desktop?.auth;
    if (open && auth?.getLocalSessionToken) {
      void auth.getLocalSessionToken().then((token) => {
        if (active) setAvailable(Boolean(token));
      }, () => { if (active) setAvailable(false); });
    } else {
      setAvailable(false);
    }
    return () => { active = false; };
  }, [open]);

  useEffect(() => {
    if (!link) return;
    const expiry = window.setTimeout(() => setLink(undefined), 120_000);
    return () => window.clearTimeout(expiry);
  }, [link]);

  if (!open || !available) return null;

  async function launch(target: Target) {
    setPending(target);
    setLink(undefined);
    setError(undefined);
    try {
      setLink({ url: await requestPrivateBrowserLink(target), target });
    } catch (failure) {
      setError(logActionFailure("browser.private_launch.create", failure));
    } finally {
      setPending(undefined);
    }
  }

  return <section aria-label={t(strings.privateBrowserLaunch.title)} className="mt-4 rounded-xl border border-wc-border p-4">
    <h3 className="m-0 text-base font-semibold">{t(strings.privateBrowserLaunch.title)}</h3>
    <div className="mt-2 flex flex-wrap gap-2">
      {(Object.keys(targets) as Target[]).map((target) => <Button key={target} type="button" size="sm" disabled={Boolean(pending)} onClick={() => { void launch(target); }}>
        {pending === target ? t(strings.privateBrowserLaunch.creatingLink) : targets[target]}
      </Button>)}
    </div>
    {link && <p role="status" className="mb-0 text-sm">
      <a href={link.url} target="_blank" rel="noopener noreferrer" className="text-wc-accent underline underline-offset-4">
        {t(strings.privateBrowserLaunch.openInBrowser, { target: targets[link.target] })}
      </a>
      {` · ${t(strings.privateBrowserLaunch.linkExpiry)}`}
    </p>}
    {error && <p role="alert" className="mb-0 text-sm">{t(strings.privateBrowserLaunch.createFailed)}{errorReference(error) ? ` (${errorReference(error)})` : ""}</p>}
  </section>;
}
