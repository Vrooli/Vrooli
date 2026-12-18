import { StrictMode, Suspense, startTransition, useState, type Dispatch, type SetStateAction } from "react";
import { act, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";

import { ChatAccountProvider, useChatAccess } from "./ChatAccount";

type Account = { id: string; realm: string; token: string; expires: number };
type ViewState = { account: Account; suspend: boolean };

const firstAccount: Account = { id: "operator-a", realm: "local", token: "token-a", expires: 10 };
const nextAccount: Account = { id: "operator-b", realm: "local", token: "token-b", expires: 20 };
const neverResolves = new Promise<void>(() => {});
const observedSignals: AbortSignal[] = [];

function AccessProbe({ suspend }: { suspend: boolean }) {
  const access = useChatAccess();
  if (access) observedSignals.push(access.signal);
  // eslint-disable-next-line @typescript-eslint/only-throw-error -- Suspense requires throwing the pending thenable.
  if (suspend) throw neverResolves;
  return <output data-testid="actor">{access?.actor ?? "missing"}</output>;
}

describe("ChatAccountProvider", () => {
  beforeEach(() => { observedSignals.length = 0; });

  it("keeps the current conversation request alive when an account transition suspends", () => {
    let updateView: Dispatch<SetStateAction<ViewState>> | undefined;
    function Harness() {
      const [view, setView] = useState<ViewState>({ account: firstAccount, suspend: false });
      updateView = setView;
      return (
        <Suspense fallback={<output>Loading account</output>}>
          <ChatAccountProvider account={view.account}>
            <AccessProbe suspend={view.suspend} />
          </ChatAccountProvider>
        </Suspense>
      );
    }

    render(<Harness />);
    const priorSignal = observedSignals[0];
    expect(priorSignal).toBeDefined();

    act(() => {
      startTransition(() => updateView?.({ account: nextAccount, suspend: true }));
    });

    expect(screen.getByTestId("actor")).toHaveTextContent(JSON.stringify(["local", "operator-a"]));
    expect(priorSignal!.aborted).toBe(false);
  });

  it("aborts the previous request only after the new account commits", async () => {
    const view = render(<ChatAccountProvider account={firstAccount}><AccessProbe suspend={false} /></ChatAccountProvider>);
    const priorSignal = observedSignals[0];
    expect(priorSignal).toBeDefined();

    view.rerender(<ChatAccountProvider account={nextAccount}><AccessProbe suspend={false} /></ChatAccountProvider>);

    const nextSignal = observedSignals.at(-1);
    await waitFor(() => expect(priorSignal!.aborted).toBe(true));
    expect(nextSignal).not.toBe(priorSignal);
    expect(screen.getByTestId("actor")).toHaveTextContent(JSON.stringify(["local", "operator-b"]));
  });

  it("keeps the committed account signal usable after StrictMode replays effects", () => {
    render(<StrictMode><ChatAccountProvider account={firstAccount}><AccessProbe suspend={false} /><div data-testid="active-widget">Notes</div><textarea aria-label="conversation draft" defaultValue="keep this unsent draft" /></ChatAccountProvider></StrictMode>);

    expect(observedSignals.length).toBeGreaterThan(0);
    expect(observedSignals.at(-1)?.aborted).toBe(false);
    expect(screen.getByTestId("active-widget")).toHaveTextContent("Notes");
    expect(screen.getByRole("textbox", { name: "conversation draft" })).toHaveValue("keep this unsent draft");
  });
});
