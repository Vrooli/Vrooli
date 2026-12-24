import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { fetchRuntimeConfig } from "@vrooli/api-base";
import { Check, Copy, Link2Off, ShieldCheck } from "lucide-react";
import { useNavigate } from "react-router-dom";

import {
  bundledVersion,
  cancelStudioRequest,
  checkChromeRequest,
  detectBridge,
  isLocalOrigin,
  needsUpdate,
  sendChromeAgentTab,
  sendChromePairing,
} from "../../../extension-client/bridge";
import { ChromeArt } from "../../../extension-client/ChromeArt";
import { ChromeAgentTabs, ChromeChooser, ChromeInstall, ChromeShare, ChromeTimer } from "../../../extension-client/ChromeGuide";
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
  const [attempt, setAttempt] = useState<"preparing" | "agent-tabs" | number>();
  const [attemptKind, setAttemptKind] = useState<"existing" | "new">("existing");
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

  async function connect(kind: "existing" | "new" = "existing") {
    if (current.current) return;
    const controller = new AbortController();
    const { signal } = controller;
    current.current = controller;
    setAttemptKind(kind);
    setAttempt("preparing");
    setNotice(undefined);
    try {
      const grant = await inviteChrome(signal);
      let canCancel = false;
      const cancel = () => { if (canCancel) void cancelStudioRequest(grant.id); };
      signal.addEventListener("abort", cancel, { once: true });
      let until = kind === "new"
        ? await sendChromeAgentTab(grant.id, signal, grant)
        : await sendChromePairing(grant.id, signal, grant);
      if (kind === "new" && until === "agent-tabs") {
        canCancel = true;
        setAttempt("agent-tabs");
        while (current.current === controller && until === "agent-tabs") {
          const bridge = await detectBridge().catch(() => undefined);
          signal.throwIfAborted();
          if (bridge && bridge.agentTabsAllowed) until = await sendChromeAgentTab(grant.id, signal, grant);
          if (until === "agent-tabs" || !bridge || !bridge.agentTabsAllowed) {
            await new Promise((resolve) => window.setTimeout(resolve, 1250));
          }
        }
        if (current.current !== controller) return;
      }
      if (typeof until !== "number") {
        if (!signal.aborted) finish(until === "busy" ? "busy" : "failed");
        return;
      }
      canCancel = true;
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
    if (attemptKind === "new") {
      return (
        <div className="vc-guide">
          <ChromeArt scene="ready" />
          <div className="vc-heading">
            <span className="vc-share-status" role="status">{t(labels.openingControlled)}</span>
            <ChromeTimer until={attempt} label={t(labels.expires)} />
          </div>
          <p>{t(labels.newControlledHint)}</p>
          <button type="button" onClick={() => finish()}>
            {t(strings.common.cancel)}
          </button>
        </div>
      );
    }
    return (
      <div className="stack">
        <ChromeShare t={(key) => t(labels[key])} until={attempt} variant="existing" />
        <button type="button" onClick={() => finish()}>
          {t(strings.common.cancel)}
        </button>
      </div>
    );
  }
  if (attempt === "agent-tabs") {
    return (
      <ChromeChooser
        scene="agent-tabs"
        title={t(labels.available)}
        lead={t(labels.scope)}
        startLabel={t(labels.newControlled)}
        startHint={t(labels.newControlledHint)}
        existingLabel={t(labels.share)}
        existingHint={t(labels.shareHint)}
        disabled
        onStart={() => undefined}
        onExisting={() => undefined}
      >
        <ChromeAgentTabs
          title={t(labels.agentTabsTitle)}
          lead={t(labels.agentTabsLead)}
          steps={[t(labels.agentTabsStep1), t(labels.agentTabsStep2), t(labels.agentTabsStep3)]}
          privacy={t(labels.agentTabsPrivacy)}
          actions={<>
            <span className="vc-share-status" role="status">{t(labels.agentTabsChecking)}</span>
            <button type="button" onClick={() => finish()}>{t(strings.common.cancel)}</button>
          </>}
        />
      </ChromeChooser>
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
      storeUrl={connection.data.store_url}
      update={outdated}
      check={async () => {
        const result = (await version.refetch()).data;
        return Boolean(result && result.standalone && !needsUpdate(result.extensionVersion));
      }}
    />
  );
  if (!installed && !outdated) {
    if (!connection.data.folder && !connection.data.store_url && !("showDirectoryPicker" in window)) return <OtherComputer />;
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
    <ChromeChooser
      scene="ready"
      title={t(labels.available)}
      lead={t(labels.scope)}
      startLabel={t(attempt ? labels.preparing : labels.newControlled)}
      startHint={t(labels.newControlledHint)}
      existingLabel={t(attempt ? labels.preparing : labels.share)}
      existingHint={t(labels.shareHint)}
      disabled={Boolean(attempt)}
      onStart={() => void connect("new")}
      onExisting={() => void connect("existing")}
    >
      <p className="vc-note">
        <ShieldCheck size={17} aria-hidden />
        {t(labels.private)}
      </p>
      {notice && <p role="alert">{t(labels[notice])}</p>}
      <p className="vc-note">{t(labels.agentTabsHint)}</p>
      {outdated && (
        <details>
          <summary>{update}</summary>
          {install}
        </details>
      )}
    </ChromeChooser>
  );
}

export function StopChrome({ id, label }: { id: string; label?: string }) {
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
        {label ?? t(labels.stop)}
      </button>
      <Failure error={close.error} />
    </>
  );
}
