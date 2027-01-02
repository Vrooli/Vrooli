import type { ProbeResponse, ProxyHintsResponse } from "../../lib/api";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Checkbox } from "@vrooli/react-component-library/Checkbox/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Label } from "../ui/label";

interface ConnectionTester {
  isPending: boolean;
  mutate: () => void;
}

interface ExternalServerSectionProps {
  proxyUrl: string;
  onProxyUrlChange: (value: string) => void;
  scenarioName: string;
  proxyHints?: ProxyHintsResponse | null;
  connectionTester: ConnectionTester;
  connectionResult: ProbeResponse | null;
  connectionError: string | null;
  autoManageTier1: boolean;
  onAutoManageTier1Change: (value: boolean) => void;
  vrooliBinaryPath: string;
  onVrooliBinaryPathChange: (value: string) => void;
}

export function ExternalServerSection({
  proxyUrl,
  onProxyUrlChange,
  scenarioName,
  proxyHints,
  connectionTester,
  connectionResult,
  connectionError,
  autoManageTier1,
  onAutoManageTier1Change,
  vrooliBinaryPath,
  onVrooliBinaryPathChange,
}: ExternalServerSectionProps) {
  const serverResult = connectionResult?.server;
  const apiResult = connectionResult?.api;

  return (
    <div className="rounded-lg border border-app-border bg-app-surface/40 p-4 space-y-3">
      <div>
        <Label htmlFor="proxyUrl">Proxy URL</Label>
        <p className="text-xs text-app-muted-foreground mb-2">
          Paste the exact URL you open in your browser (for example{" "}
          <code>
            https://app-monitor.yourdomain.com/apps/{scenarioName || "scenario"}
            /proxy/
          </code>
          ). This keeps all traffic inside the secure tunnel.
        </p>
      </div>
      <Input
        id="proxyUrl"
        value={proxyUrl}
        onChange={(e) => {
          onProxyUrlChange(e.target.value);
        }}
        placeholder="https://app-monitor.example.dev/apps/picker-wheel/proxy/"
      />
      <p className="text-xs text-app-muted-foreground space-x-1">
        <span>
          Desktop apps simply load this URL. Use the Cloudflare/app-monitor
          address if you want remote access.
        </span>
      </p>

      {proxyHints?.hints && proxyHints.hints.length > 0 && (
        <div className="rounded border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-contrast-dark)]/20 p-3 space-y-2">
          <p className="text-xs uppercase tracking-wide text-app-muted-foreground">
            Detected URLs
          </p>
          <div className="space-y-2">
            {proxyHints.hints.map((hint) => (
              <button
                key={hint.url}
                type="button"
                onClick={() => {
                  onProxyUrlChange(hint.url);
                }}
                className="w-full rounded border border-app-border bg-[color:var(--color-neutral-slate-950)]/30 px-3 py-2 text-left text-sm hover:border-[color:var(--color-primary-blue-500)]"
              >
                <div className="font-medium text-[color:var(--color-neutral-slate-200)]">{hint.url}</div>
                <div className="text-xs text-app-muted-foreground">
                  {hint.message} · Source: {hint.source}
                </div>
              </button>
            ))}
          </div>
        </div>
      )}

      <div className="flex items-center gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            connectionTester.mutate();
          }}
          disabled={connectionTester.isPending || !proxyUrl}
         shape="square">
          {connectionTester.isPending ? "Testing..." : "Test connection"}
        </Button>
        {serverResult?.status === "ok" && apiResult?.status === "ok" && (
          <span className="text-xs text-[color:var(--color-success-green-300)]">Both URLs responded ✔</span>
        )}
        {connectionError && (
          <span className="text-xs text-[color:var(--color-danger-red-300)]">{connectionError}</span>
        )}
      </div>
      {(serverResult || apiResult) && (
        <div className="rounded border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-contrast-dark)]/20 p-3 text-xs text-[color:var(--color-neutral-slate-300)] space-y-1">
          <p className="font-semibold text-[color:var(--color-neutral-slate-200)]">Connectivity snapshot</p>
          <p>
            UI URL:{" "}
            {serverResult?.status === "ok"
              ? "reachable"
              : serverResult?.message || "no response"}
          </p>
          <p>
            API URL:{" "}
            {apiResult?.status === "ok"
              ? "reachable"
              : apiResult?.message || "no response"}
          </p>
        </div>
      )}

      <Checkbox
        checked={autoManageTier1}
        onChange={(e) => {
          onAutoManageTier1Change(e.target.checked);
        }}
        label="Automatically run the scenario locally with the vrooli CLI (advanced)"
      />
      <p className="text-xs text-app-muted-foreground">
        If enabled, the desktop app will look for the `vrooli` binary, run
        `vrooli setup`, and start/stop the scenario on the user's machine.
        Enable only when the end user expects to host the full stack locally.
      </p>

      <Label
        htmlFor="vrooliBinary"
        className={autoManageTier1 ? undefined : "text-[color:var(--color-neutral-slate-500)]"}
      >
        vrooli CLI path
      </Label>
      <Input
        id="vrooliBinary"
        value={vrooliBinaryPath}
        onChange={(e) => {
          onVrooliBinaryPathChange(e.target.value);
        }}
        disabled={!autoManageTier1}
        placeholder="vrooli"
      />
    </div>
  );
}
