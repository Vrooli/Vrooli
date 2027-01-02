import { useEffect, useState } from "react";
import { Copy } from "lucide-react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import type { TFunction } from "i18next";
import { useBridgeJoinCommandsQuery, useBridgeReadinessQuery } from "./queries";
import { FirewallAdmissionActions } from "./FirewallAdmissionActions";
import type { BridgeSetupProfile } from "../../api/readiness";

function profileLabel(name: string, t: TFunction): string {
  switch (name) {
    case "minimal":
      return t(strings.fleet.join.profileMinimal);
    case "production":
      return t(strings.fleet.join.profileProduction);
    case "development":
      return t(strings.fleet.join.profileDevelopment);
    default:
      return name;
  }
}


type JoinCommandContentProps = {
  endpoint?: string;
  installBase?: string;
  profiles: BridgeSetupProfile[];
};

function JoinCommandContent({ endpoint, installBase, profiles }: JoinCommandContentProps) {
  const { t } = useTranslation();
  const [target, setTarget] = useState<"unix" | "windows">("unix");
  const [controlPlaneUrl, setControlPlaneUrl] = useState(endpoint ?? "");
  const [urlTouched, setUrlTouched] = useState(false);
  const [nodeName, setNodeName] = useState("");
  const [profile, setProfile] = useState("production");
  const [copiedCommand, setCopiedCommand] = useState<string | null>(null);

  useEffect(() => {
    if (!urlTouched && endpoint) setControlPlaneUrl(endpoint);
  }, [urlTouched, endpoint]);

  const controlPlaneReady = controlPlaneUrl.trim().length > 0;
  const rendered = useBridgeJoinCommandsQuery({
    endpoint: controlPlaneUrl,
    name: nodeName,
    profile,
    installBase,
  });
  const command = rendered.data?.commands?.[target] ?? "";
  const copied = Boolean(command) && copiedCommand === command;

  useEffect(() => {
    setCopiedCommand(null);
  }, [command]);

  useEffect(() => {
    if (!copied) return;
    const timeout = window.setTimeout(() => setCopiedCommand(null), 1500);
    return () => window.clearTimeout(timeout);
  }, [copied]);

  const selectedProfile = profiles.find((candidate) => candidate.name === profile);
  const profileOptions = profiles.length > 0
    ? profiles.map((candidate) => ({ value: candidate.name, label: String(profileLabel(candidate.name, t)) }))
    : [{ value: profile, label: profile }];

  const copyCommand = () => {
    if (!controlPlaneReady || !command) return;
    const clipboard = navigator.clipboard as Clipboard | undefined;
    if (!clipboard) return;
    void clipboard.writeText(command).then(
      () => setCopiedCommand(command),
      () => setCopiedCommand(null),
    );
  };

  return (
    <>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
          <span className="font-medium text-app-foreground">{t(strings.fleet.join.osLabel)}</span>
          <RclSelect
            data-testid={selectors.fleet.join.os}
            className="h-9 rounded-control border border-app-border bg-app-background px-2 text-sm text-app-foreground"
            value={target}
            onValueChange={(value) => setTarget(value === "windows" ? "windows" : "unix")}
            options={[
              { value: "unix", label: String(t(strings.fleet.join.osUnix)) },
              { value: "windows", label: String(t(strings.fleet.join.osWindows)) },
            ]}
          />
        </label>
        <div className="flex min-w-0 flex-col gap-1">
          <label htmlFor="fleet-join-node-name" className="text-xs font-medium text-app-foreground">
            {t(strings.fleet.join.nodeNameLabel)}
          </label>
          <Input
            id="fleet-join-node-name"
            data-testid={selectors.fleet.join.nodeName}
            value={nodeName}
            onChange={(event) => setNodeName(event.target.value)}
            placeholder={t(strings.fleet.join.nodeNamePlaceholder)}
          />
        </div>
      </div>

      <div className="mt-3 flex min-w-0 flex-col gap-1">
        <label htmlFor="fleet-join-profile" className="text-xs font-medium text-app-foreground">
          {t(strings.fleet.join.profileLabel)}
        </label>
        <RclSelect
          id="fleet-join-profile"
          data-testid={selectors.fleet.join.profile}
          className="h-9 rounded-control border border-app-border bg-app-background px-2 text-sm text-app-foreground"
          value={profile}
          onValueChange={setProfile}
          options={profileOptions}
        />
        <p className="text-[0.65rem] text-app-muted-foreground">
          {selectedProfile?.description ?? t(strings.fleet.join.profileHelp)}
        </p>
      </div>

      <div className="mt-3 flex min-w-0 flex-col gap-1">
        <label htmlFor="fleet-join-control-plane-url" className="text-xs font-medium text-app-foreground">
          {t(strings.fleet.join.controlPlaneUrlLabel)}
        </label>
        <Input
          id="fleet-join-control-plane-url"
          data-testid={selectors.fleet.join.controlPlaneUrl}
          value={controlPlaneUrl}
          onChange={(event) => {
            setUrlTouched(true);
            setControlPlaneUrl(event.target.value);
          }}
          placeholder="http://swarminator:18767"
        />
        <p className="text-[0.65rem] text-app-muted-foreground">{t(strings.fleet.join.controlPlaneUrlHelp)}</p>
      </div>

      <div className="mt-3 flex flex-col gap-2 rounded-panel border border-app-border bg-app-surface p-3">
        <p className="text-xs font-medium text-app-foreground">{t(strings.fleet.join.commandLabel)}</p>
        <div className="flex flex-wrap items-start gap-2">
          {controlPlaneReady ? (
            <pre
              data-testid={selectors.fleet.join.command}
              className="min-w-0 flex-1 overflow-x-auto whitespace-pre-wrap break-words rounded-control bg-app-surface p-2 font-mono text-[0.7rem] text-app-foreground"
            >
              {command}
            </pre>
          ) : (
            <p
              data-testid={selectors.fleet.join.endpointRequired}
              role="status"
              className="min-w-0 flex-1 rounded-control border border-app-warning/40 bg-app-warning/10 p-2 text-xs text-app-foreground"
            >
              {t(strings.fleet.join.endpointRequired)}
            </p>
          )}
          <Button
            type="button"
            size="sm"
            variant="secondary"
            data-testid={selectors.fleet.join.copy}
            disabled={!controlPlaneReady || !command}
            onClick={copyCommand}
          >
            <Copy aria-hidden="true" className="mr-1 h-3.5 w-3.5" />
            {copied ? t(strings.fleet.join.copied) : t(strings.fleet.join.copy)}
          </Button>
        </div>
        <p className="text-[0.65rem] text-app-muted-foreground">{t(strings.fleet.join.commandHelp)}</p>
        <p className="text-[0.65rem] text-app-muted-foreground">{t(strings.fleet.join.requirementsNote)}</p>
      </div>
    </>
  );
}

function JoinCommandSection(props: JoinCommandContentProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const contentId = "fleet-join-command-disclosure";

  return (
    <section className="mt-3 rounded-panel border border-app-border bg-app-background p-3">
      <Button
        type="button"
        size="sm"
        variant="secondary"
        aria-expanded={open}
        aria-controls={contentId}
        onClick={() => setOpen((value) => !value)}
      >
        {t(strings.fleet.join.commandHeading)}
      </Button>
      <div id={contentId} hidden={!open} className="mt-3">
        {open ? <JoinCommandContent {...props} /> : null}
      </div>
    </section>
  );
}

/**
 * Both entry points start on the joining machine. Keep network review
 * independent of the optional command and subsequent owner approval.
 */
export function JoinFromMachinePanel({ embedded = false }: { embedded?: boolean } = {}) {
  const { t } = useTranslation();
  const readiness = useBridgeReadinessQuery({ refetchInterval: 5_000, refetchOnMount: "always" });
  const [candidateIP, setCandidateIP] = useState("");
  const [candidateTouched, setCandidateTouched] = useState(false);
  const [connectionHelpOpen, setConnectionHelpOpen] = useState(false);

  const pendingJoin = readiness.data?.pending_join;
  const blockedCandidate = readiness.data?.status === "candidate_blocked" ? readiness.data.last_candidate : undefined;
  const candidateEvidence = pendingJoin ?? blockedCandidate;
  const suggestedCandidate = ((pendingJoin ? pendingJoin.source_ip : blockedCandidate?.source_ip) ?? "").trim();
  const evidenceKey = pendingJoin
    ? `pending|${pendingJoin.host}|${pendingJoin.endpoint}|${pendingJoin.state}|${suggestedCandidate}`
    : blockedCandidate
      ? `blocked|${blockedCandidate.host}|${blockedCandidate.endpoint}|${blockedCandidate.state}|${suggestedCandidate}`
      : "none";
  const firewall = readiness.data?.firewall;
  const reachabilityMode = readiness.data?.reachability_mode || candidateEvidence?.mode || "lan";
  const isLanPath = reachabilityMode === "lan";
  const firewallOutcomeWithoutCandidate = Boolean(
    firewall && (
      (firewall.available && firewall.inspectable && !firewall.active)
      || firewall.broker_status === "unavailable"
      || !firewall.broker_available
    ),
  );
  const showAdmissionDetails = isLanPath && Boolean(candidateEvidence || connectionHelpOpen);
  const showAddressInput = showAdmissionDetails && Boolean(firewall) && !firewallOutcomeWithoutCandidate;
  const profiles = readiness.data?.profiles ?? [];

  useEffect(() => {
    setCandidateTouched(false);
    setCandidateIP(suggestedCandidate);
    setConnectionHelpOpen(false);
  }, [evidenceKey, suggestedCandidate]);

  const content = (
    <>
      {!embedded && (
        <>
          <h3 id="fleet-join-heading" className="text-sm font-semibold text-app-foreground">
            {t(strings.fleet.join.heading)}
          </h3>
          <p className="mt-1 text-xs text-app-muted-foreground">{t(strings.fleet.join.description)}</p>
        </>
      )}

      <section
        aria-labelledby="fleet-join-cepheus-heading"
        className="mt-3 flex flex-col gap-2 rounded-panel border border-app-border bg-app-background p-3"
      >
        <h4 id="fleet-join-cepheus-heading" className="text-sm font-semibold text-app-foreground">
          {t(strings.fleet.join.cepheusHeading)}
        </h4>
        <ol className="list-decimal space-y-1 pl-4 text-xs leading-relaxed text-app-muted-foreground">
          <li>{t(strings.fleet.join.cepheusStepController)}</li>
          <li>{t(strings.fleet.join.cepheusStepJoiner)}</li>
          <li>{t(strings.fleet.join.cepheusStepApprove)}</li>
        </ol>
        <p className="text-xs leading-relaxed text-app-muted-foreground">{t(strings.fleet.join.cepheusRequirements)}</p>
      </section>

      {readiness.data ? (
        <div
          data-testid={selectors.fleet.join.review}
          className="mt-3 flex flex-col gap-2 rounded-panel border border-app-border bg-app-background p-3"
        >
          <p className="text-xs font-semibold text-app-foreground">{t(strings.fleet.join.connectionReviewHeading)}</p>
          {pendingJoin ? (
            <>
              <p data-testid={selectors.fleet.join.reviewTitle} className="text-xs font-medium text-app-foreground">
                {t(strings.fleet.join.pendingJoinTitle, {
                  name: pendingJoin.host || t(strings.fleet.join.pendingJoinUnnamed),
                })}
              </p>
              <p className="text-[0.65rem] text-app-muted-foreground">{t(strings.fleet.join.pendingJoinBody)}</p>
            </>
          ) : blockedCandidate ? (
            <>
              <p data-testid={selectors.fleet.join.reviewTitle} className="text-xs font-medium text-app-foreground">
                {t(strings.fleet.join.blockedTitle, {
                  name: blockedCandidate.host || t(strings.fleet.join.pendingJoinUnnamed),
                })}
              </p>
              <p className="text-[0.65rem] text-app-muted-foreground">
                {suggestedCandidate
                  ? t(strings.fleet.join.blockedBody, {
                      name: blockedCandidate.host || t(strings.fleet.join.pendingJoinUnnamed),
                      source: suggestedCandidate,
                    })
                  : t(strings.fleet.join.blockedNoSourceBody, {
                      name: blockedCandidate.host || t(strings.fleet.join.pendingJoinUnnamed),
                    })}
              </p>
            </>
          ) : (
            <>
              <p data-testid={selectors.fleet.join.reviewTitle} className="text-xs font-medium text-app-foreground">
                {t(strings.fleet.join.firstConnectionTitle)}
              </p>
              <p className="text-[0.65rem] text-app-muted-foreground">{t(strings.fleet.join.firstConnectionBody)}</p>
              <div>
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  data-testid={selectors.fleet.join.connectionHelpToggle}
                  aria-expanded={connectionHelpOpen}
                  onClick={() => setConnectionHelpOpen((open) => !open)}
                >
                  {t(connectionHelpOpen ? strings.fleet.join.firstConnectionHelpOpen : strings.fleet.join.firstConnectionHelpToggle)}
                </Button>
              </div>
              {connectionHelpOpen ? (
                <p className="text-[0.65rem] text-app-muted-foreground">{t(strings.fleet.join.firstConnectionHelp)}</p>
              ) : null}
            </>
          )}

          {!isLanPath && (candidateEvidence || connectionHelpOpen) ? (
            <p className="text-[0.65rem] text-app-muted-foreground">
              {t(reachabilityMode === "tunnel" ? strings.fleet.join.tunnelPathNote : strings.fleet.join.manualPathNote)}
            </p>
          ) : null}

          {showAdmissionDetails ? (
            <div className="mt-1 flex flex-col gap-2 rounded-control border border-app-border bg-app-surface p-3">
              <p className="text-xs font-medium text-app-foreground">{t(strings.fleet.join.admissionHeading)}</p>
              <p className="text-[0.65rem] text-app-muted-foreground">{t(strings.fleet.join.connectionReviewDescription)}</p>
              {!firewall ? (
                <p className="text-[0.65rem] text-app-muted-foreground">
                  {t(strings.fleet.join.admissionNotAvailable)}
                </p>
              ) : (
                <>
                  {showAddressInput ? (
                    <>
                      <label htmlFor="fleet-firewall-ip-input" className="text-xs font-medium text-app-foreground">
                        {t(strings.fleet.join.addressLabel)}
                      </label>
                      <Input
                        id="fleet-firewall-ip-input"
                        data-testid={selectors.fleet.firewall.ipInput}
                        value={candidateIP}
                        onChange={(event) => {
                          setCandidateTouched(true);
                          setCandidateIP(event.target.value);
                        }}
                        placeholder={t(strings.fleet.firewall.ipPlaceholder)}
                      />
                      <p className="text-[0.65rem] text-app-muted-foreground">{t(strings.fleet.join.addressHelp)}</p>
                      {suggestedCandidate && !candidateTouched ? (
                        <p data-testid={selectors.fleet.join.suggestedAddress} className="text-[0.65rem] text-app-muted-foreground">
                          {t(strings.fleet.join.recommendedAddressNote, {
                            name: candidateEvidence?.host || t(strings.fleet.join.pendingJoinUnnamed),
                          })}
                        </p>
                      ) : null}
                      {candidateTouched && suggestedCandidate && candidateIP.trim() !== suggestedCandidate ? (
                        <div>
                          <Button
                            type="button"
                            size="sm"
                            variant="secondary"
                            data-testid={selectors.fleet.join.useSuggestedAddress}
                            onClick={() => {
                              setCandidateTouched(false);
                              setCandidateIP(suggestedCandidate);
                            }}
                          >
                            {t(strings.fleet.join.useSuggestedAddress, { source: suggestedCandidate })}
                          </Button>
                        </div>
                      ) : null}
                    </>
                  ) : null}
                  <FirewallAdmissionActions
                    candidateIP={showAddressInput ? candidateIP : ""}
                    firewall={firewall}
                    resetKey={evidenceKey}
                    candidateOrigin="machine"
                  />
                  {blockedCandidate && !pendingJoin ? (
                    <p className="text-[0.65rem] text-app-muted-foreground">{t(strings.fleet.join.retryJoinNote)}</p>
                  ) : null}
                </>
              )}
            </div>
          ) : null}
        </div>
      ) : null}

      <JoinCommandSection
        endpoint={readiness.data?.endpoint}
        installBase={readiness.data?.install_base_url}
        profiles={profiles}
      />
    </>
  );

  if (embedded) {
    return (
      <div data-testid={selectors.fleet.join.panel} className="flex flex-col">
        {content}
      </div>
    );
  }
  return (
    <section
      data-testid={selectors.fleet.join.panel}
      aria-labelledby="fleet-join-heading"
      className="rounded-panel border border-app-border bg-app-surface p-4"
    >
      {content}
    </section>
  );
}
