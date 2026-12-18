import { useEffect, useState } from "react";
import { Copy } from "lucide-react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useBridgeReadinessQuery } from "./queries";
import { FirewallAdmissionActions } from "./FirewallAdmissionActions";
import { buildJoinCommand, DEFAULT_INSTALL_BASE } from "./commands";

export { buildJoinCommand, DEFAULT_INSTALL_BASE };

/**
 * Machine-initiated join surface. Unlike the SSH onboarding wizard, this asks
 * the operator to run one command on the new machine and approve the resulting
 * request in PendingPairingPanel once the three confirmation words match.
 */
export function JoinFromMachinePanel({ embedded = false }: { embedded?: boolean } = {}) {
  const { t } = useTranslation();
  const readiness = useBridgeReadinessQuery();
  const [target, setTarget] = useState<"unix" | "windows">("unix");
  const [controlPlaneUrl, setControlPlaneUrl] = useState("");
  const [urlTouched, setUrlTouched] = useState(false);
  const [nodeName, setNodeName] = useState("");
  const [profile, setProfile] = useState<"minimal" | "production" | "development">("minimal");
  const [copied, setCopied] = useState(false);
  const [firewallIP, setFirewallIP] = useState("");
  const [firewallTouched, setFirewallTouched] = useState(false);

  const pendingJoin = readiness.data?.pending_join;
  const firewall = readiness.data?.firewall;

  useEffect(() => {
    if (!urlTouched && readiness.data?.endpoint) setControlPlaneUrl(readiness.data.endpoint);
  }, [urlTouched, readiness.data?.endpoint]);

  useEffect(() => {
    if (!firewallTouched) setFirewallIP(pendingJoin?.source_ip ?? "");
  }, [firewallTouched, pendingJoin?.source_ip]);

  const command = buildJoinCommand(
    target,
    controlPlaneUrl,
    nodeName,
    readiness.data?.install_base_url ?? DEFAULT_INSTALL_BASE,
    profile,
  );
  const copyCommand = () => {
    const clipboard = navigator.clipboard as Clipboard | undefined;
    if (!clipboard) return;
    void clipboard.writeText(command).then(() => {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    });
  };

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

      <div className="mt-3 grid gap-3 sm:grid-cols-2">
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
          onValueChange={(value) => setProfile(value === "production" ? "production" : value === "development" ? "development" : "minimal")}
          options={[
            { value: "minimal", label: String(t(strings.fleet.join.profileMinimal)) },
            { value: "production", label: String(t(strings.fleet.join.profileProduction)) },
            { value: "development", label: String(t(strings.fleet.join.profileDevelopment)) },
          ]}
        />
        <p className="text-[0.65rem] text-app-muted-foreground">{t(strings.fleet.join.profileHelp)}</p>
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

      <div className="mt-3 flex flex-col gap-2 rounded-panel border border-app-border bg-app-background p-3">
        <p className="text-xs font-medium text-app-foreground">{t(strings.fleet.join.commandLabel)}</p>
        <div className="flex flex-wrap items-start gap-2">
          <pre
            data-testid={selectors.fleet.join.command}
            className="min-w-0 flex-1 overflow-x-auto whitespace-pre-wrap break-words rounded-control bg-app-surface p-2 font-mono text-[0.7rem] text-app-foreground"
          >
            {command}
          </pre>
          <Button
            type="button"
            size="sm"
            variant="secondary"
            data-testid={selectors.fleet.join.copy}
            onClick={copyCommand}
          >
            <Copy aria-hidden="true" className="mr-1 h-3.5 w-3.5" />
            {copied ? t(strings.fleet.join.copied) : t(strings.fleet.join.copy)}
          </Button>
        </div>
        <p className="text-[0.65rem] text-app-muted-foreground">{t(strings.fleet.join.commandHelp)}</p>
        <p className="text-[0.65rem] text-app-muted-foreground">{t(strings.fleet.join.requirementsNote)}</p>
      </div>

      {firewall ? (
        <div className="mt-3 flex flex-col gap-2 rounded-panel border border-app-border bg-app-background p-3">
          <p className="text-xs font-medium text-app-foreground">{t(strings.fleet.firewall.heading)}</p>
          <p className="text-[0.65rem] text-app-muted-foreground">{t(strings.fleet.firewall.description)}</p>
          {pendingJoin ? (
            <p className="text-[0.65rem] text-app-muted-foreground">
              {t(strings.fleet.firewall.pendingJoin, {
                name: pendingJoin.host || "—",
                endpoint: pendingJoin.endpoint || pendingJoin.source_ip || "—",
              })}
            </p>
          ) : null}
          <label htmlFor="fleet-firewall-ip-input" className="text-xs font-medium text-app-foreground">
            {t(strings.fleet.firewall.ipLabel)}
          </label>
          <Input
            id="fleet-firewall-ip-input"
            data-testid={selectors.fleet.firewall.ipInput}
            value={firewallIP}
            onChange={(event) => {
              setFirewallTouched(true);
              setFirewallIP(event.target.value);
            }}
            placeholder={t(strings.fleet.firewall.ipPlaceholder)}
          />
          <p className="text-[0.65rem] text-app-muted-foreground">{t(strings.fleet.firewall.ipHelp)}</p>
          <FirewallAdmissionActions candidateIP={firewallIP} firewall={firewall} />
        </div>
      ) : null}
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
