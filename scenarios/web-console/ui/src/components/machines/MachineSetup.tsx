import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Laptop, Monitor, Server } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { NumberField } from "@vrooli/react-component-library/NumberField/1";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { PasswordInput } from "@vrooli/react-component-library/PasswordInput/2";
import { RadioGroup } from "@vrooli/react-component-library/RadioGroup/1";
import {
  ConnectDecision,
  OnboardingState,
  type PreflightOnboardingResponse,
} from "@vrooli/proto-types/vrooli-bridge/v1/onboard/onboard_pb";

import { machineClient } from "../../api/machines";
import { strings } from "../../consts/strings";

type Props = { consoleUrl: string; onDone?: (nodeId: string, desktop: boolean) => void };
type Phase =
  | { step: "address"; error?: string }
  | { step: "checking" }
  | { step: "review"; target: PreflightOnboardingResponse }
  | { step: "starting" }
  | { step: "running"; id: string }
  | { step: "interrupted"; id: string }
  | { step: "finished"; success: boolean };

const copy = strings.machines;
const systems = [
  { id: "mac", label: "macOS", icon: Laptop },
  { id: "linux", label: "Linux", icon: Monitor },
  { id: "server", label: copy.serverTarget, icon: Server },
] as const;

export function MachineSetup({ consoleUrl, onDone }: Props) {
  const { t } = useTranslation();
  const [system, setSystem] = useState<string>("server");
  const [host, setHost] = useState("");
  const [user, setUser] = useState("");
  const [port, setPort] = useState(22);
  const [preset, setPreset] = useState("minimal");
  const [password, setPassword] = useState("");
  const [phase, setPhase] = useState<Phase>({ step: "address" });
  const [progress, setProgress] = useState(OnboardingState.PENDING);
  const checking = useRef<AbortController>();
  const finish = useRef(onDone);
  const desktop = system !== "server";
  const login = user.trim();
  const address = host.trim();
  const valid =
    address && login && (!desktop || login !== "root") && Number.isInteger(port) && port > 0 && port <= 65535;

  useEffect(() => {
    finish.current = onDone;
  }, [onDone]);
  useEffect(
    () => () => {
      checking.current?.abort();
    },
    [],
  );

  // Reading progress can be retried safely. Starting an installation cannot.
  useEffect(() => {
    if (phase.step !== "running") return;
    const abort = new AbortController();
    const { id } = phase;
    const check = async () => {
      try {
        while (!abort.signal.aborted) {
          const { op, timedOut } = await machineClient.waitOnboarding(
            { id, timeoutSeconds: 6n },
            { signal: abort.signal },
          );
          if (abort.signal.aborted) return;
          if (!op || op.id !== id) {
            setPhase({ step: "interrupted", id });
            return;
          }
          setProgress(op.state);
          switch (op.state) {
            case OnboardingState.PAIRED:
            case OnboardingState.SUCCEEDED:
              setPhase({ step: "finished", success: true });
              if (op.nodeId) finish.current?.(op.nodeId, desktop);
              return;
            case OnboardingState.FAILED:
            case OnboardingState.CANCELLED:
              setPhase({ step: "finished", success: false });
              return;
            default:
              if (!timedOut) {
                setPhase({ step: "interrupted", id });
                return;
              }
          }
        }
      } catch {
        if (!abort.signal.aborted) setPhase({ step: "interrupted", id });
      }
    };
    void check();
    return () => abort.abort();
  }, [desktop, phase]);

  const submit = async () => {
    if (phase.step === "interrupted") {
      setPhase({ ...phase, step: "running" });
      return;
    }
    if (phase.step === "address" && valid) {
      const controller = new AbortController();
      checking.current = controller;
      setPhase({ step: "checking" });
      try {
        const target = await machineClient.preflightOnboarding(
          { host: address, user: login, port },
          { signal: controller.signal },
        );
        if (controller.signal.aborted) return;
        if (
          !target.machineId ||
          !target.host ||
          !target.user ||
          !target.port ||
          (desktop && target.user === "root") ||
          ![
            ConnectDecision.FIRST_TOUCH,
            ConnectDecision.RECOVERY_REQUIRED,
            ConnectDecision.RECONNECT,
          ].includes(target.decision)
        ) {
          setPhase({ step: "address", error: t(copy.reviewIdentity) });
          return;
        }
        setPhase({ step: "review", target });
      } catch {
        if (!controller.signal.aborted) setPhase({ step: "address", error: t(copy.checkLogin) });
      }
      return;
    }
    if (phase.step !== "review") return;
    const { target } = phase;
    if (target.passwordRequired && !password) return;
    setPhase({ step: "starting" });
    setPassword("");
    try {
      const { opId } = await machineClient.startOnboarding({
        host: target.host,
        user: target.user,
        port: target.port,
        machineId: target.machineId,
        sshPassword: target.passwordRequired ? password : "",
        setupPreset: desktop ? "minimal" : preset,
        desktopCompanion: desktop,
        desktopLink: system === "mac",
      });
      setPhase(opId ? { step: "running", id: opId } : { step: "finished", success: false });
    } catch {
      setPhase({ step: "finished", success: false });
    }
  };

  const editing = phase.step === "address" || phase.step === "checking";
  const disabled =
    phase.step === "address"
      ? !valid
      : phase.step === "review"
        ? phase.target.passwordRequired && !password
        : phase.step !== "interrupted";
  const label = t(
    phase.step === "address"
      ? copy.checkTarget
      : phase.step === "review"
        ? copy.onboardStart
        : phase.step === "interrupted"
          ? copy.resumeSetup
          : copy.onboardStarting,
  );
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto grid w-full max-w-2xl gap-5 p-5">
          {editing && (
            <fieldset disabled={phase.step === "checking"} className="grid min-w-0 gap-4">
              <legend className="mb-3 text-sm leading-6 text-wc-text-muted">{t(copy.serverBody)}</legend>
              <div className="grid grid-cols-3 gap-2">
                {systems.map(({ id, label: name, icon: Icon }) => (
                  <button
                    key={id}
                    type="button"
                    aria-pressed={system === id}
                    onClick={() => {
                      setSystem(id);
                    }}
                    className="flex min-h-20 flex-col items-center justify-center gap-2 rounded-xl border border-wc-default p-2 text-sm font-semibold aria-pressed:border-wc-accent aria-pressed:bg-wc-accent/10"
                  >
                    <Icon size={23} aria-hidden />
                    {id === "server" ? t(copy.serverTarget) : name}
                  </button>
                ))}
              </div>
              <FormField
                label={t(copy.onboardAddress)}
                required
                control={
                  <Input
                    data-testid="machines-onboard-host"
                    value={host}
                    placeholder="office.local"
                    autoCapitalize="none"
                    spellCheck={false}
                    onChange={(e) => {
                      setHost(e.target.value);
                    }}
                  />
                }
              />
              <FormField
                label={t(copy.onboardLogin)}
                required
                control={
                  <Input
                    data-testid="machines-onboard-user"
                    value={user}
                    autoCapitalize="none"
                    spellCheck={false}
                    onChange={(e) => {
                      setUser(e.target.value);
                    }}
                  />
                }
              />
              {desktop && login === "root" && <p role="alert">{t(copy.desktopLogin)}</p>}
              <details>
                <summary className="cursor-pointer text-sm font-medium">{t(copy.setupOptions)}</summary>
                <div className="mt-3 grid gap-4">
                  <NumberField
                    label={t(copy.onboardPort)}
                    min={1}
                    max={65535}
                    value={port}
                    onChange={setPort}
                  />
                  {!desktop && (
                    <RadioGroup
                      variant="card"
                      label={t(copy.onboardPresetHeading)}
                      value={preset}
                      onValueChange={setPreset}
                      options={[
                        { value: "minimal", label: t(copy.justBridge) },
                        { value: "production", label: t(copy.production) },
                        { value: "development", label: t(copy.development) },
                      ]}
                    />
                  )}
                </div>
              </details>
              {phase.step === "address" && phase.error && <p role="alert">{phase.error}</p>}
            </fieldset>
          )}
          {phase.step === "review" && (
            <>
              <div className="rounded-xl border border-wc-default p-4">
                <p className="break-all font-semibold" dir="ltr">
                  {phase.target.user}@{phase.target.host}:{phase.target.port}
                </p>
                <p className="mt-2 text-sm">{t(desktop ? copy.reviewDesktop : copy.reviewServer)}</p>
                {system === "mac" && <p className="mt-2 text-sm">{t(copy.reviewMac)}</p>}
                {phase.target.decision === ConnectDecision.RECONNECT && (
                  <p className="mt-2 text-sm">{t(copy.reviewExisting)}</p>
                )}
                {phase.target.decision === ConnectDecision.RECOVERY_REQUIRED && (
                  <p role="alert">{t(copy.reviewRecovery)}</p>
                )}
              </div>
              {phase.target.passwordRequired && (
                <PasswordInput
                  testId="machines-onboard-password"
                  name="machines-onboard-password"
                  label={t(copy.onboardPassword)}
                  description={t(copy.onboardPasswordHint)}
                  autoComplete="current-password"
                  value={password}
                  onValueChange={setPassword}
                />
              )}
              <Button
                variant="secondary"
                onClick={() => {
                  setPassword("");
                  setPhase({ step: "address" });
                }}
              >
                {t(copy.editTarget)}
              </Button>
            </>
          )}
          {phase.step === "running" && (
            <p role="status" data-testid="machines-onboard-progress">
              {t(progress === OnboardingState.VERIFYING ? copy.verifyConnection : copy.onboardStarting)}
            </p>
          )}
          {phase.step === "interrupted" && <p role="alert">{t(copy.interruptedSetup)}</p>}
          {phase.step === "finished" && (
            <p role="status">{t(phase.success ? copy.setupConnected : copy.checkBeforeRetry)}</p>
          )}
          {consoleUrl ? (
            <a
              data-testid="machines-open-bridge"
              href={consoleUrl}
              target="_blank"
              rel="noreferrer"
              className="text-sm font-medium underline underline-offset-4"
            >
              {t(copy.serverOpenBridge)}
            </a>
          ) : (
            <details>
              <summary className="cursor-pointer text-sm">{t(copy.serverCommand)}</summary>
              <code data-testid="machines-server-command">vrooli-bridge pair issue</code>
            </details>
          )}
        </div>
      </div>
      {phase.step !== "finished" && (
        <footer className="shrink-0 border-t border-wc-default px-5 py-3">
          <div className="mx-auto grid w-full max-w-2xl gap-2">
            {editing && !valid && (
              <p role="status" className="text-xs text-wc-text-muted">
                {t(copy.onboardNeedsTarget)}
              </p>
            )}
            <OverlayActionBar
              label={label}
              maxVisible={1}
              actions={[
                {
                  id: "onboard-start",
                  label,
                  onSelect: () => {
                    void submit();
                  },
                  disabled,
                  primary: true,
                  testId: "machines-onboard-start",
                },
              ]}
            />
          </div>
        </footer>
      )}
    </div>
  );
}
