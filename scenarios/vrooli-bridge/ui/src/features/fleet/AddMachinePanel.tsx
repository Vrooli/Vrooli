import { useEffect, useState } from "react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import type { OnboardingOp } from "../../api/onboard";
import { JoinFromMachinePanel } from "./JoinFromMachinePanel";
import { OnboardNodeForm } from "./OnboardNodeForm";
import { PendingPairingPanel } from "./PendingPairingPanel";

/**
 * Single add-machine entry point. Machine-side join is the default because it
 * needs no SSH and works on native Windows/Linux/macOS; SSH onboarding remains
 * one tab away for servers the operator can reach remotely. Retry of a saved
 * onboarding failure switches straight to the SSH tab.
 */
export function AddMachinePanel({ retryTarget, host = "" }: { retryTarget?: OnboardingOp | null; host?: string } = {}) {
  const { t } = useTranslation();
  const [mode, setMode] = useState<"join" | "ssh">(host ? "ssh" : "join");

  useEffect(() => {
    if (retryTarget) setMode("ssh");
  }, [retryTarget]);

  return (
    <section
      id="add-node"
      data-testid={selectors.fleet.addMachine.panel}
      aria-labelledby="fleet-onboard-heading"
      className="rounded-panel border border-app-border bg-app-surface p-4"
    >
      <h3
        id="fleet-onboard-heading"
        tabIndex={-1}
        className="text-sm font-semibold text-app-foreground outline-none"
      >
        {t(strings.fleet.addMachine.heading)}
      </h3>
      <p className="mt-1 text-xs text-app-muted-foreground">{t(strings.fleet.addMachine.description)}</p>

      <div role="tablist" aria-label={String(t(strings.fleet.addMachine.heading))} className="mt-3 flex flex-wrap gap-2">
        <Button
          type="button"
          size="sm"
          role="tab"
          aria-selected={mode === "join"}
          variant={mode === "join" ? undefined : "secondary"}
          data-testid={selectors.fleet.addMachine.joinTab}
          onClick={() => setMode("join")}
        >
          {t(strings.fleet.addMachine.joinTab)}
        </Button>
        <Button
          type="button"
          size="sm"
          role="tab"
          aria-selected={mode === "ssh"}
          variant={mode === "ssh" ? undefined : "secondary"}
          data-testid={selectors.fleet.addMachine.sshTab}
          onClick={() => setMode("ssh")}
        >
          {t(strings.fleet.addMachine.sshTab)}
        </Button>
      </div>

      <div role="tabpanel" className="mt-3">
        {mode === "join" ? <JoinFromMachinePanel embedded /> : <OnboardNodeForm retryTarget={retryTarget} initialHost={host} embedded />}
      </div>

      <PendingPairingPanel />
    </section>
  );
}
