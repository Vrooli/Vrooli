import { useEffect, useState } from "react";
import type { useDeployment } from "../../hooks/useDeployment";
import { checkReachability } from "../../lib/api";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Button } from "../ui/button-adapter";
import { ManifestValidationStatus } from "./ManifestValidationStatus";
import { StepManifest } from "./StepManifest";

type Props = { deployment: ReturnType<typeof useDeployment> };

export function WebsiteManifest({ deployment }: Props) {
  const [advanced, setAdvanced] = useState(false);
  return (
    <>
      {advanced || !deployment.parsedManifest.ok ? (
        <StepManifest deployment={deployment} />
      ) : (
        <WebsiteServer deployment={deployment} />
      )}
      <Button variant="ghost" onClick={() => setAdvanced(!advanced)}>
        {advanced ? "Back to server settings" : "Advanced settings"}
      </Button>
    </>
  );
}

function WebsiteServer({ deployment }: Props) {
  const {
    setup,
    parsedManifest,
    setManifestJson,
    validate,
    validationError,
    validationIssues,
    isValidating,
  } = deployment;
  const [checking, setChecking] = useState(false);
  const [results, setResults] = useState<string[]>([]);
  const manifest = parsedManifest.ok ? parsedManifest.value : undefined;
  const assigned = manifest?.target?.vps?.host || "";
  const host = assigned === "203.0.113.10" ? "" : assigned;
  useEffect(() => {
    if (!host) return;
    const timer = window.setTimeout(() => void validate(), 500);
    return () => window.clearTimeout(timer);
  }, [host, validate]);
  if (!setup || !manifest?.target?.vps || !manifest.edge?.caddy)
    return (
      <p role="alert">
        This draft needs advanced settings. Check the server and HTTPS
        configuration.
      </p>
    );
  async function check() {
    if (!setup) return;
    setChecking(true);
    try {
      const response = await checkReachability(host, setup.domain);
      setResults(
        response.results.length
          ? response.results.map(
              (r) =>
                r.message ||
                r.hint ||
                r.target +
                  (r.reachable ? " is reachable." : " could not be reached."),
            )
          : ["No server or DNS evidence returned."],
      );
    } catch {
      setResults([
        "Couldn’t check the connection. Confirm server access and try again.",
      ]);
    } finally {
      setChecking(false);
    }
  }
  return (
    <div className="space-y-4">
      <label className="grid gap-1 text-sm">
        Website address
        <Input value={setup.domain} readOnly />
      </label>
      <label className="grid gap-1 text-sm">
        Server address
        <Input
          required
          placeholder="Server IP or hostname"
          disabled={checking}
          value={host}
          aria-describedby="server-access-hint"
          onChange={(e) => {
            setResults([]);
            const target = {
              ...manifest.target,
              vps: { ...manifest.target.vps, host: e.target.value.trim() },
            };
            setManifestJson(JSON.stringify({ ...manifest, target }, null, 2));
          }}
        />
        <small id="server-access-hint">
          Use an enrolled server or your existing SSH access.
        </small>
      </label>
      {manifest.edge.caddy.enabled && (
        <label className="grid gap-1 text-sm">
          HTTPS certificate email
          <Input
            type="email"
            value={manifest.edge.caddy.email || ""}
            placeholder="admin@example.com"
            onChange={(e) => {
              const edge = {
                ...manifest.edge,
                caddy: { ...manifest.edge.caddy, email: e.target.value },
              };
              setManifestJson(JSON.stringify({ ...manifest, edge }, null, 2));
            }}
          />
        </label>
      )}
      <Button
        variant="outline"
        disabled={checking || !host}
        onClick={() => void check()}
      >
        {checking ? "Checking…" : "Check server and DNS"}
      </Button>
      <div role="status">
        {results.map((result, i) => (
          <p key={i}>{result}</p>
        ))}
      </div>
      {host && (
        <ManifestValidationStatus
          issues={validationIssues}
          error={validationError}
          isValidating={isValidating}
        />
      )}
    </div>
  );
}
