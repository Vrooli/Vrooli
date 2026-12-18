import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { fetchRuntimeConfig } from "@vrooli/api-base";
import { ArrowRight, Check, Copy, Link2Off, ShieldCheck } from "lucide-react";
import { useNavigate } from "react-router-dom";

import {
  bundledVersion,
  cancelStudioRequest,
  checkChromeRequest,
  detectBridge,
  isLocalOrigin,
  needsUpdate,
  sendChromePairing,
} from "../../../extension-client/bridge";
import { ChromeArt } from "../../../extension-client/ChromeArt";
import { ChromeInstall, ChromeShare } from "../../../extension-client/ChromeGuide";
import { chromeSetup, closeSurface, inviteChrome, listSurfaces, surfacesKey } from "../api/surfaces";
import { Failure, Loading } from "../components/Feedback";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";

const labels = strings.chrome;
type Problem = "busy" | "expired" | "failed" | "reset";

async function copyText(value: string) {
  await navigator.clipboard.writeText(value);
  return true;
}

function OtherComputer() {
  const { t } = useTranslation();
  const [copied, setCopied] = useState<boolean>();
  const address = useQuery({
    queryKey: ["chrome-local-address"],
    queryFn: async () => {
      const config = await fetchRuntimeConfig({ endpoint: "/config" });
      const port = config?.uiPort;
      if (config?.service !== "device-control" || !port || !/^[1-9]\d{0,4}$/.test(port) || Number(port) > 65535)
        return null;
      // Never copy a tunnel, account parameter or the address of an open tab.
      return `http://localhost:${port}/?connect=chrome`;
    },
    retry: false,
  });
  const url = address.data;
  return (
    <div className="vc-guide">
      <ChromeArt scene="desktop" />
      <h3>{t(labels.desktop)}</h3>
      <p>{t(url ? labels.linkHint : labels.local)}</p>
      {url && (
        <>
          <code dir="ltr">{url}</code>
          <button
            type="button"
            className="primary"
            onClick={() => void copyText(url).then(setCopied, () => setCopied(false))}
          >
            {copied ? <Check size={16} aria-hidden /> : <Copy size={16} aria-hidden />}
            {t(copied ? labels.copied : labels.copyLink)}
          </button>
          {copied === false && <p role="status">{t(labels.manual)}</p>}
          {window.top !== window && isLocalOrigin(location.origin) && (
            <a href={url} target="_blank" rel="noopener noreferrer">
              {t(labels.openLocal)}
            </a>
          )}
        </>
      )}
    </div>
  );
}

export function ChromeSetup({ open }: { open: (id: string) => void }) {
  const { t } = useTranslation();
  const query = useQueryClient();
  const mobile =
    /Android|iPhone|iPad|iPod/.test(navigator.userAgent) ||
    (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);
  const desktop = !mobile && window.top === window && isLocalOrigin(location.origin);
  const connection = useQuery({
    queryKey: ["chrome-setup"],
    queryFn: ({ signal }) => chromeSetup(signal),
    enabled: desktop,
    retry: false,
  });
  const [attempt, setAttempt] = useState<"preparing" | number>();
  const [notice, setNotice] = useState<Problem>();
  const version = useQuery({
    queryKey: ["chrome-version"],
    queryFn: detectBridge,
    enabled: Boolean(desktop && connection.data?.available && !attempt),
    retry: false,
    refetchInterval: ({ state: { data } }) =>
      !data || !data.standalone || needsUpdate(data.extensionVersion) ? 3000 : false,
  });
  const current = useRef<AbortController>();
  useEffect(() => () => current.current?.abort(), []);
  const opener = useRef(open);
  opener.current = open;

  function finish(problem?: Problem) {
    current.current?.abort();
    current.current = undefined;
    setAttempt(undefined);
    setNotice(problem);
  }

  async function connect() {
    if (current.current) return;
    const controller = new AbortController();
    const { signal } = controller;
    current.current = controller;
    setAttempt("preparing");
    setNotice(undefined);
    try {
      const grant = await inviteChrome(signal);
      const until = await sendChromePairing(grant.id, signal, grant);
      if (typeof until !== "number") {
        if (!signal.aborted) finish(until === "busy" ? "busy" : "failed");
        return;
      }
      const cancel = () => void cancelStudioRequest(grant.id);
      if (signal.aborted) return cancel();
      signal.addEventListener("abort", cancel, { once: true });
      setAttempt(until);
      // Chrome can throttle this tab while the person is in the extension.
      // Check for an accepted share before declaring a late wake-up expired.
      while (current.current === controller) {
        const inventory = await listSurfaces(signal);
        signal.throwIfAborted();
        if (inventory.surfaces.some((s) => s.id === grant.id && s.availability === "ready")) {
          signal.removeEventListener("abort", cancel);
          current.current = undefined;
          query.setQueryData(surfacesKey, inventory);
          opener.current(grant.id);
          return;
        }
        if (Date.now() >= until) return finish("expired");
        const check = await checkChromeRequest(grant.id);
        signal.throwIfAborted();
        if (check?.failed || check?.reset) return finish(check.reset ? "reset" : "failed");
        await new Promise((resolve) => window.setTimeout(resolve, 1050));
      }
    } catch {
      if (!signal.aborted) finish("failed");
    }
  }

  if (!desktop) return <OtherComputer />;
  if (connection.isPending) return <Loading>{t(labels.checking)}</Loading>;
  if (connection.error) return <Failure error={connection.error} retry={() => void connection.refetch()} />;
  if (!connection.data.available)
    return (
      <div className="vc-guide">
        <ChromeArt scene="desktop" />
        <p>{t(labels.unavailable)}</p>
        <button type="button" disabled={connection.isFetching} onClick={() => void connection.refetch()}>
          {t(strings.common.retry)}
        </button>
      </div>
    );
  if (typeof attempt === "number") {
    return (
      <div className="stack">
        <ChromeShare t={(key) => t(labels[key])} until={attempt} />
        <button type="button" onClick={() => finish()}>
          {t(strings.common.cancel)}
        </button>
      </div>
    );
  }
  if (version.isPending) return <Loading>{t(labels.checking)}</Loading>;
  const active = version.data;
  const installed = active && active.standalone;
  const outdated = Boolean(active && (!active.standalone || needsUpdate(active.extensionVersion)));
  const install = (
    <ChromeInstall
      t={(key) => t(labels[key])}
      copy={copyText}
      folder={connection.data.folder}
      update={outdated}
      check={async () => {
        const result = (await version.refetch()).data;
        return Boolean(result && result.standalone && !needsUpdate(result.extensionVersion));
      }}
    />
  );
  if (!installed && !outdated) {
    if (!connection.data.folder && !("showDirectoryPicker" in window)) return <OtherComputer />;
    return install;
  }
  const update = t(labels.update, { version: bundledVersion });
  if (!installed)
    return (
      <div className="stack">
        <h3>{update}</h3>
        {install}
      </div>
    );
  return (
    <div className="vc-guide">
      <ChromeArt scene="ready" />
      <h3 role="status">{t(labels.available)}</h3>
      <p>{t(labels.scope)}</p>
      <p className="vc-note">
        <ShieldCheck size={17} aria-hidden />
        {t(labels.private)}
      </p>
      {notice && <p role="alert">{t(labels[notice])}</p>}
      <button type="button" className="primary" disabled={Boolean(attempt)} onClick={() => void connect()}>
        {t(attempt ? labels.preparing : labels.share)}
        <ArrowRight size={17} className="back-arrow" aria-hidden />
      </button>
      {outdated && (
        <details>
          <summary>{update}</summary>
          {install}
        </details>
      )}
    </div>
  );
}

export function StopChrome({ id }: { id: string }) {
  const { t } = useTranslation();
  const query = useQueryClient();
  const navigate = useNavigate();
  const close = useMutation({
    mutationFn: () => closeSurface(id),
    onSuccess: () => {
      void query.invalidateQueries({ queryKey: surfacesKey });
      navigate("/");
    },
  });
  return (
    <>
      <button disabled={close.isPending} onClick={() => close.mutate()}>
        <Link2Off size={16} />
        {t(labels.stop)}
      </button>
      <Failure error={close.error} />
    </>
  );
}
