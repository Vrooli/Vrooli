import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { useState, type ReactNode } from "react";
import { description } from "./accessActions";
import { Dialog } from "./parts";
import type { FlowProps } from "./types";

export function line(label: string, value: ReactNode) {
  return (
    <div className="row spread line">
      <span>{label}</span>
      <b style={{ textAlign: "right", overflowWrap: "anywhere" }}>{value}</b>
    </div>
  );
}

export function useFlowDialog<S extends string>(
  initial: S,
  { go, refresh, close }: Pick<FlowProps, "go" | "refresh" | "close">,
) {
  const { t } = useTranslation();
  const [step, setStep] = useState<S | "failure">(initial);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  function show(next: S) {
    setError("");
    setStep(next);
  }
  function run(message: string, task: () => Promise<void>) {
    void perform(message, task);
  }
  async function perform(message: string, task: () => Promise<void>) {
    setBusy(message);
    setError("");
    try {
      await task();
    } catch (err) {
      setError(description(err));
      if (step !== "policy" && step !== "local") setStep("failure");
      if (step !== "local") await refresh().catch(() => {});
    } finally {
      setBusy("");
    }
  }
  const diagnostics = (
    <button onClick={() => go("Diagnostics")}>
      {t(strings.remote.diagnostics)}
    </button>
  );
  function dialog(
    title: string,
    detail: ReactNode,
    children: ReactNode,
    back?: () => void,
  ) {
    return (
      <Dialog title={title} detail={detail} close={close} back={back}>
        {children}
      </Dialog>
    );
  }

  function feedback() {
    if (busy)
      return dialog(
        busy,
        t(strings.remote.youCanCloseThisWindowCheck),
        <progress style={{ width: "100%" }} />,
      );
    if (step === "failure")
      return dialog(
        t(strings.remote.checkRemoteAccess),
        <span role="alert">{error}</span>,
        <>
          {diagnostics}
          <button onClick={() => go("Your apps")}>
            {t(strings.remote.yourApps)}
          </button>
        </>,
      );
    return null;
  }
  return {
    step,
    show,
    run,
    error,
    setError,
    diagnostics,
    dialog,
    feedback: feedback(),
  };
}
