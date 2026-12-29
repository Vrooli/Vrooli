import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Cloud } from "lucide-react";
import { OwnerLink } from "./CloudOwner";
import { discoverOwner } from "./ownerDiscovery";
import { cloudFrameOrigin, websiteWizardPath } from "./websiteWizardOrigin";

const stages = {
  manifest: "Server and domain",
  secrets: "Credentials",
  build: "Site bundle",
  preflight: "Server checks",
  deploy: "Deployment review",
};

export function WebsiteWizard({
  host,
  environment,
  close,
}: {
  host: string;
  environment: string;
  close: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const frame = useRef<HTMLIFrameElement>(null);
  const [stage, setStage] = useState("");
  const [slow, setSlow] = useState(false);
  const path = websiteWizardPath(host, environment);
  const query = useQuery({
    queryKey: ["owner-url", "scenario-to-cloud"],
    queryFn: () => discoverOwner("scenario-to-cloud"),
    select: (value) => cloudFrameOrigin(value, new URL(window.location.href)),
    retry: false,
    staleTime: 60000,
    refetchOnWindowFocus: false,
  });
  const origin = query.data;
  useEffect(() => {
    if (!dialog.current?.open) dialog.current?.showModal();
  }, []);
  useEffect(() => {
    if (!origin) return;
    const timeout = window.setTimeout(() => setSlow(true), 12000);
    function progress(event: MessageEvent) {
      if (
        event.origin !== origin ||
        !frame.current ||
        event.source !== frame.current.contentWindow
      )
        return;
      const update: unknown = event.data;
      if (
        !update ||
        typeof update !== "object" ||
        !("type" in update) ||
        update.type !== "website-setup-step" ||
        !("step" in update)
      )
        return;
      const label = Object.entries(stages).find(
        ([id]) => id === update.step,
      )?.[1];
      if (label) {
        window.clearTimeout(timeout);
        setSlow(false);
        setStage(label);
      }
    }
    window.addEventListener("message", progress);
    return () => {
      window.clearTimeout(timeout);
      window.removeEventListener("message", progress);
    };
  }, [origin]);
  return (
    <dialog
      ref={dialog}
      className="website-wizard"
      aria-labelledby="cloud-setup-title"
      onClose={close}
    >
      <header>
        <Cloud size={24} aria-hidden />
        <div>
          <strong id="cloud-setup-title">{host}</strong>
          <small role="status">
            Scenario to Cloud · {stage || environment}
          </small>
        </div>
        <OwnerLink
          owner="scenario-to-cloud"
          path={path}
          label="Open separately"
        />
        <button className="b pri" onClick={() => dialog.current?.close()}>
          Close and refresh
        </button>
      </header>
      {query.isPending && <p role="status">Connecting to Scenario to Cloud…</p>}
      {(query.error || slow) && (
        <p role="alert">
          Couldn’t confirm the cloud window. Open separately to check access and
          continue.
        </p>
      )}
      {origin && (
        <iframe
          title={"Cloud setup for " + host}
          ref={frame}
          sandbox="allow-scripts allow-forms allow-same-origin"
          referrerPolicy="origin"
          src={origin + "/website-setup" + path.slice(1)}
        />
      )}
    </dialog>
  );
}
