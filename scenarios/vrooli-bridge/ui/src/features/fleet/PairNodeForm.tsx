import { useEffect, useState } from "react";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { KeyRound } from "lucide-react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { formatDate } from "../../i18n/format";
import { useTranslation } from "../../i18n";
import { errorMessage } from "../../lib/errorMessage";
import { fetchBridgeJoinCommands } from "../../api/readiness";
import { useBridgeReadinessQuery, useIssuePairingCodeMutation } from "./queries";

/**
 * Exact node-side commands for a newly issued one-time code. This component is
 * mounted only after a code exists so the readiness query stays off the
 * dashboard's initial render path.
 */
function PairingNodeCommands({
  code,
  nodeName,
  profile,
}: {
  code: string;
  nodeName: string;
  profile: string;
}) {
  const { t } = useTranslation();
  const readiness = useBridgeReadinessQuery();
  const [copiedCommand, setCopiedCommand] = useState<"unix" | "windows" | null>(null);
  const [commands, setCommands] = useState<{ unix: string; windows: string } | null>(null);
  const controlPlaneUrl = (readiness.data?.endpoint ?? "").trim();
  const controlPlaneReady = controlPlaneUrl.length > 0;
  const installBase = readiness.data?.install_base_url;
  useEffect(() => {
    if (!controlPlaneReady) {
      setCommands(null);
      return;
    }
    let cancelled = false;
    setCommands(null);
    void fetchBridgeJoinCommands({
      name: nodeName,
      profile,
      endpoint: controlPlaneUrl,
      installBase,
      pairingCode: code,
    })
      .then((resolved) => {
        if (!cancelled) setCommands(resolved.commands);
      })
      .catch(() => {
        if (!cancelled) setCommands(null);
      });
    return () => {
      cancelled = true;
    };
  }, [code, controlPlaneReady, controlPlaneUrl, installBase, nodeName, profile]);
  const copyCommand = (target: "unix" | "windows", value: string) => {
    if (!controlPlaneReady || !value) return;
    const clipboard = navigator.clipboard as Clipboard | undefined;
    if (!clipboard) return;
    void clipboard.writeText(value).then(() => {
      setCopiedCommand(target);
      window.setTimeout(() => setCopiedCommand(null), 1500);
    });
  };
  return (
    <div className="mt-1 flex flex-col gap-2 border-t border-app-border pt-2">
      <div>
        <p className="text-xs font-semibold text-app-foreground">
          {t(strings.fleet.pairing.nodeCommandHeading)}
        </p>
        <p className="text-xs text-app-muted-foreground">
          {t(strings.fleet.pairing.nodeCommandHelp)}
        </p>
      </div>
      {!controlPlaneReady ? (
        <p
          data-testid={selectors.fleet.pairing.nodeCommandEndpointRequired}
          role="status"
          className="rounded-control border border-app-warning/40 bg-app-warning/10 p-2 text-xs text-app-foreground"
        >
          {t(strings.fleet.pairing.nodeCommandEndpointRequired)}
        </p>
      ) : (
        (["unix", "windows"] as const).map((target) => {
          const label =
            target === "unix"
              ? t(strings.fleet.pairing.linuxMacLabel)
              : t(strings.fleet.pairing.windowsLabel);
          const value = commands?.[target] ?? "";
          return (
            <div key={target} className="flex flex-col gap-1">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="text-xs font-medium text-app-foreground">{label}</p>
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  data-testid={
                    target === "unix"
                      ? selectors.fleet.pairing.copyUnixCommand
                      : selectors.fleet.pairing.copyWindowsCommand
                  }
                  disabled={!controlPlaneReady || !value}
                  onClick={() => copyCommand(target, value)}
                >
                  {copiedCommand === target
                    ? t(strings.fleet.pairing.copiedNodeCommand)
                    : t(strings.fleet.pairing.copyNodeCommand)}
                </Button>
              </div>
              <pre
                data-testid={
                  target === "unix"
                    ? selectors.fleet.pairing.unixCommand
                    : selectors.fleet.pairing.windowsCommand
                }
                className="min-w-0 overflow-x-auto whitespace-pre-wrap break-words rounded-control bg-app-surface p-2 font-mono text-[0.7rem] text-app-foreground"
              >
                {value}
              </pre>
            </div>
          );
        })
      )}
    </div>
  );
}

/**
 * One-touch pairing surface (OT-P0-002): the owner types a node label and mints
 * a single-use code. The plaintext code + control-plane public key are shown
 * ONCE (the server only stores the hash) for out-of-band delivery to the node's
 * bootstrap installer. Handles loading (submitting) / error / result states.
 */
export function PairNodeForm() {
  const { t } = useTranslation();
  const issue = useIssuePairingCodeMutation();
  const [name, setName] = useState("");
  const [profile, setProfile] = useState("production");

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = name.trim();
    if (!trimmed) return;
    issue.mutate(trimmed);
  };

  const result = issue.data;

  const handleCopy = () => {
    // `navigator.clipboard` is typed as always-present but is undefined in some
    // runtimes (insecure contexts, jsdom); read it through an optional access.
    const clipboard = navigator.clipboard as Clipboard | undefined;
    if (result?.code && clipboard) {
      void clipboard.writeText(result.code);
    }
  };


  return (
    <section
      aria-labelledby="fleet-pairing-heading"
      className="rounded-panel border border-app-border bg-app-surface p-4"
    >
      <h3 id="fleet-pairing-heading" className="text-sm font-semibold text-app-foreground">
        {t(strings.fleet.pairing.heading)}
      </h3>
      <p className="mt-1 text-xs text-app-muted-foreground">{t(strings.fleet.pairing.description)}</p>

      <form
        data-testid={selectors.fleet.pairing.form}
        onSubmit={handleSubmit}
        className="mt-3 flex flex-wrap items-end gap-2"
      >
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <label htmlFor="fleet-pairing-name-input" className="text-xs text-app-muted-foreground">
            {t(strings.fleet.pairing.nameLabel)}
          </label>
          <Input
            id="fleet-pairing-name-input"
            data-testid={selectors.fleet.pairing.nameInput}
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder={t(strings.fleet.pairing.namePlaceholder)}
            disabled={issue.isPending}
          />
        </div>
        <div className="flex w-40 flex-col gap-1">
          <label htmlFor="fleet-pairing-profile" className="text-xs text-app-muted-foreground">
            {t(strings.fleet.join.profileLabel)}
          </label>
          <RclSelect
            id="fleet-pairing-profile"
            data-testid={selectors.fleet.pairing.profile}
            className="h-9 rounded-control border border-app-border bg-app-surface px-2 text-sm text-app-foreground"
            value={profile}
            onValueChange={setProfile}
            options={[
              { value: "minimal", label: String(t(strings.fleet.join.profileMinimal)) },
              { value: "production", label: String(t(strings.fleet.join.profileProduction)) },
              { value: "development", label: String(t(strings.fleet.join.profileDevelopment)) },
            ]}
          />
        </div>
        <Button
          type="submit"
          size="sm"
          data-testid={selectors.fleet.pairing.submit}
          disabled={issue.isPending || name.trim().length === 0}
        >
          <KeyRound aria-hidden="true" className="mr-2 h-4 w-4" />
          {issue.isPending ? t(strings.fleet.pairing.submitting) : t(strings.fleet.pairing.submit)}
        </Button>
      </form>

      {issue.error && (
        <p
          data-testid={selectors.fleet.pairing.error}
          role="alert"
          className="mt-3 text-sm text-app-danger"
        >
          {errorMessage(issue.error, t)}
        </p>
      )}

      {result && (
        <div
          data-testid={selectors.fleet.pairing.result}
          className="mt-3 flex flex-col gap-2 rounded-panel border border-app-border bg-app-background p-3"
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0">
              <p className="text-xs font-semibold text-app-foreground">
                {t(strings.fleet.pairing.codeHeading)}
              </p>
              <code
                data-testid={selectors.fleet.pairing.code}
                className="block break-all font-mono text-sm text-app-foreground"
              >
                {result.code}
              </code>
            </div>
            <Button
              type="button"
              size="sm"
              variant="secondary"
              data-testid={selectors.fleet.pairing.copy}
              onClick={handleCopy}
            >
              {t(strings.fleet.pairing.copy)}
            </Button>
          </div>
          <p className="text-xs text-app-muted-foreground">{t(strings.fleet.pairing.codeHelp)}</p>
          <p className="break-all text-xs text-app-muted-foreground">
            {t(strings.fleet.pairing.publicKeyLabel)}: <code className="font-mono">{result.controlPlanePublicKey}</code>
          </p>
          {result.expiresAt && (
            <p className="text-xs text-app-muted-foreground">
              {t(strings.fleet.pairing.expiresLabel)}:{" "}
              {formatDate(timestampDate(result.expiresAt), { dateStyle: "short", timeStyle: "short" })}
            </p>
          )}
          <PairingNodeCommands code={result.code} nodeName={name.trim()} profile={profile} />
        </div>
      )}
    </section>
  );
}
