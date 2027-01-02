import type { ReactNode } from "react";
import { useCallback, useEffect, useState, type FormEvent } from "react";
import { createPortal } from "react-dom";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Monitor, Puzzle, Bot, Printer } from "lucide-react";
import {
  deviceAction,
  deviceState,
  emergencyKey,
  saveEmergencyKey,
  getAccessSummary,
  exitEveryoneOut,
  listAgents,
  stopAgent,
  previewVaultImport,
  commitVaultImport,
  type AccessSummary,
  type SetupState,
  type LinkedDevice,
  type Agent,
  type DeviceKind,
} from "../../lib/passwordManagerApi";
import { useConfirmation } from "../asking/confirmationContext";
import "./devices.css";

const message = (e: unknown) =>
  e instanceof Error ? e.message : "Couldn’t finish. Try again.";
const labels: Record<DeviceKind, string> = {
  browser: "Browser",
  extension: "Extension",
  agent: "Agent",
};
const icon = { browser: Monitor, extension: Puzzle, agent: Bot };

function useDevices() {
  const [state, setState] = useState<SetupState>();
  const [error, setError] = useState("");
  const load = useCallback(
    () =>
      deviceState()
        .then(setState)
        .catch((e) => setError(message(e))),
    [],
  );
  useEffect(() => {
    void load();
  }, [load]);
  return { state, error, setError, load };
}

export function EmergencyControls() {
  const [counts, setCounts] = useState<AccessSummary>();
  const [notice, setNotice] = useState("");
  const [ask, setAsk] = useState(false);
  const [available, setAvailable] = useState(!!emergencyKey());
  useEffect(() => {
    let active = true;
    const load = async () => {
      if (!emergencyKey()) {
        setAvailable(false);
        return;
      }
      setAvailable(true);
      try {
        const now = await getAccessSummary();
        if (active) setCounts(now);
      } catch {
        if (active) setCounts(undefined);
      }
    };
    const refresh = () => {
      void load();
    };
    refresh();
    window.addEventListener("device-link", refresh);
    const timer = setInterval(refresh, 6000);
    return () => {
      active = false;
      clearInterval(timer);
      window.removeEventListener("device-link", refresh);
    };
  }, []);
  if (!available)
    return <p>Unlock once or join this browser to get emergency controls.</p>;
  async function stop() {
    try {
      await exitEveryoneOut();
      setAsk(false);
      setNotice("Everyone is out.");
      setCounts(await getAccessSummary());
    } catch {
      setNotice(
        "Couldn’t send everyone out. Check the connection and try again.",
      );
    }
  }
  return (
    <section className="device-tools" aria-label="Emergency controls">
      {counts ? (
        <p data-testid="locked-counts">
          {counts.pending_asks} waiting ·{" "}
          {counts.inside_agents ?? counts.open_sessions} inside
        </p>
      ) : (
        <p>Can’t reach your computer or this browser has been removed.</p>
      )}
      {ask ? (
        <>
          <p>Send everyone out? Running jobs may stop.</p>
          <div className="inline-actions">
            <Button className="button-danger" onClick={() => void stop()}>
              Everyone out
            </Button>
            <Button onClick={() => setAsk(false)}>Cancel</Button>
          </div>
        </>
      ) : (
        <Button
          className="button-danger"
          data-testid="locked-everyone-out"
          onClick={() => setAsk(true)}
        >
          Send everyone out
        </Button>
      )}
      {notice && <p role="status">{notice}</p>}
    </section>
  );
}

export function PairDevice() {
  const [pair, setPair] = useState<{
    id: string;
    code: string;
    claim_token: string;
  }>();
  const [notice, setNotice] = useState("");
  const [recover, setRecover] = useState(false);
  async function start() {
    try {
      const result = await deviceAction("pair", { kind: "browser" });
      const { id, code, claim_token } = result;
      if (!id || !code || !claim_token) throw new Error("Couldn’t start. Try again.");
      setPair({ id, code, claim_token });
      setNotice("");
    } catch (e) {
      setNotice(message(e));
    }
  }
  async function check() {
    if (!pair) return;
    try {
      const result = await deviceAction(
        "pair/" + encodeURIComponent(pair.id) + "/claim",
        { claim_token: pair.claim_token },
      );
      if (!result.device_token) {
        setNotice(
          "Still waiting. Enter the number in Settings on the other screen.",
        );
        return;
      }
      saveEmergencyKey(result.device_token);
      setNotice("Joined. You can now see counts and send everyone out.");
      setPair(undefined);
    } catch {
      setPair(undefined);
      setNotice("That number has expired. Start again.");
    }
  }
  async function reset(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    const passphrase = String(data.get("new"));
    if (passphrase !== data.get("repeat")) {
      setNotice("Your passphrases don’t match.");
      return;
    }
    try {
      await deviceAction("recover", {
        code: String(data.get("printed")),
        passphrase,
      });
      saveEmergencyKey("");
      setRecover(false);
      setNotice("Your passphrase changed. Unlock and print a new code.");
    } catch {
      setNotice(
        "Couldn’t reset. Check the printed code and use 12 to 72 bytes for the passphrase.",
      );
    }
  }
  return (
    <section className="device-tools" aria-label="Join or recover">
      {pair ? (
        <>
          <p>
            On the other screen choose Settings, Devices, then Browser. Enter
            this number within five minutes.
          </p>
          <strong className="device-number">{pair.code}</strong>
          <div className="inline-actions">
            <Button onClick={() => void check()}>Check now</Button>
            <Button onClick={() => setPair(undefined)}>Cancel</Button>
          </div>
        </>
      ) : (
        !recover && (
          <Button onClick={() => void start()}>Join this browser</Button>
        )
      )}
      {!recover ? (
        <Button
          onClick={() => {
            setPair(undefined);
            setRecover(true);
            setNotice("");
          }}
        >
          Use my printed code
        </Button>
      ) : (
        <form onSubmit={reset}>
          <p>
            This removes every linked device and stops current access. Your
            logins stay here.
          </p>
          <label>
            Printed code
            <Input name="printed" required autoComplete="off" />
          </label>
          <label>
            New passphrase
            <Input
              name="new"
              type="password"
              autoComplete="new-password"
              minLength={12}
              required
            />
          </label>
          <label>
            Repeat passphrase
            <Input
              name="repeat"
              type="password"
              autoComplete="new-password"
              required
            />
          </label>
          <div className="inline-actions">
            <Button type="submit">Change passphrase</Button>
            <Button type="button" onClick={() => setRecover(false)}>
              Cancel
            </Button>
          </div>
        </form>
      )}
      {notice && <p role="status">{notice}</p>}
    </section>
  );
}

function PrintedCode({
  tested,
  onDone,
}: {
  tested: boolean;
  onDone: () => void;
}) {
  const confirm = useConfirmation();
  const [code, setCode] = useState("");
  const [test, setTest] = useState(false);
  const sheet = (
    <div className="way-back">
      <h3>The way back in</h3>
      <strong>{code}</strong>
      <p>
        On the locked screen choose “Use my printed code”. Keep this page
        somewhere safe.
      </p>
    </div>
  );
  const [notice, setNotice] = useState("");
  async function issue() {
    try {
      const passphrase = await confirm("Replace any earlier printed code");
      const result = await deviceAction("recovery", { passphrase });
      if (!result.code) throw new Error("Couldn’t create the code.");
      setCode(result.code);
      setTest(false);
      setNotice("");
    } catch (e) {
      setNotice(message(e));
    }
  }
  async function check(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    try {
      await deviceAction("test", { code: String(data.get("code")) });
      setTest(false);
      setNotice("Your printed code works.");
      onDone();
    } catch (e) {
      setNotice(message(e));
    }
  }
  return (
    <div className="device-tools">
      <p>
        This one-use code lets you change a forgotten passphrase on this
        installation. A separate backup is needed if the computer is lost.
      </p>
      {code ? (
        <>
          {sheet}
          {createPortal(
            <div className="way-back-print" aria-hidden="true">
              {sheet}
            </div>,
            document.body,
          )}
          <Button
            onClick={() => {
              window.print();
              setCode("");
              setTest(true);
            }}
          >
            <Printer size={16} /> Print and test it
          </Button>
        </>
      ) : test ? (
        <form onSubmit={check}>
          <label>
            Type the code from the paper
            <Input name="code" required autoComplete="off" />
          </label>
          <Button type="submit">Test the code</Button>
          <Button type="button" onClick={() => setTest(false)}>
            Cancel
          </Button>
        </form>
      ) : (
        <div className="inline-actions">
          <Button onClick={() => void issue()}>
            {tested ? "Replace printed code" : "Make a printed code"}
          </Button>
          <Button onClick={() => setTest(true)}>Test an existing code</Button>
        </div>
      )}
      {notice && <p role="status">{notice}</p>}
    </div>
  );
}

export function Devices() {
  const { state, error, setError, load } = useDevices();
  const confirm = useConfirmation();
  const [lost, setLost] = useState<LinkedDevice>();
  const [kind, setKind] = useState<DeviceKind>("browser");
  const [notice, setNotice] = useState("");
  async function approve(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = e.currentTarget;
    const data = new FormData(form);
    setError("");
    setNotice("");
    try {
      const passphrase = await confirm(
        "Let this " + labels[kind].toLowerCase() + " join",
      );
      await deviceAction("approve", {
        kind,
        label: String(data.get("label")),
        code: String(data.get("number")),
        passphrase,
      });
      form.reset();
      setNotice(
        "Approved. Finish joining on the other screen, then refresh this list.",
      );
    } catch (e) {
      setError(message(e));
    }
  }
  async function revoke(device: LinkedDevice) {
    try {
      const passphrase = await confirm("Shut out " + device.label);
      await deviceAction(encodeURIComponent(device.id) + "/revoke", {
        passphrase,
      });
      setLost(undefined);
      setNotice("Device shut out.");
      setError("");
      await load();
    } catch (e) {
      setError(message(e));
    }
  }
  return (
    <section className="device-tools panel-card" aria-label="Devices">
      <h2>Devices</h2>
      {state?.devices.map((device) => {
        const Icon = icon[device.kind];
        return (
          <div className="device-row" key={device.id}>
            <Icon size={20} />
            <span>
              {device.label}
              <small>{labels[device.kind]}</small>
            </span>
            {device.current ? (
              <strong>This one</strong>
            ) : (
              <Button onClick={() => setLost(device)}>Lost it</Button>
            )}
          </div>
        );
      })}
      {lost && (
        <div role="group" aria-label="Confirm removal">
          <p>
            Remove {lost.label}? Its current access ends. If someone knows your
            passphrase, change it too.
          </p>
          <div className="inline-actions">
            <Button className="button-danger" onClick={() => void revoke(lost)}>
              Shut it out
            </Button>
            <Button onClick={() => setLost(undefined)}>Cancel</Button>
          </div>
        </div>
      )}
      <Button onClick={() => void load()}>Refresh devices</Button>
      <h3>Add a device</h3>
      <p>
        Choose the kind and enter the number shown on the other screen. Only
        approve a request you started.
      </p>
      <form onSubmit={approve}>
        <div className="inline-actions">
          {(Object.keys(labels) as DeviceKind[]).map((k) => (
            <Button
              type="button"
              aria-pressed={kind === k}
              key={k}
              onClick={() => setKind(k)}
            >
              {labels[k]}
            </Button>
          ))}
        </div>
        <p>
          {kind === "browser"
            ? "A browser can see counts and send everyone out while locked."
            : kind === "agent"
              ? "It starts with nothing open."
              : "The extension also needs your passphrase to sign in."}
        </p>
        <label>
          Number on the other screen
          <Input
            name="number"
            required
            inputMode="numeric"
            pattern="[0-9]{6}"
            autoComplete="off"
          />
        </label>
        <label>
          Call it
          <Input name="label" required maxLength={80} autoComplete="off" />
        </label>
        <Button type="submit" className="button-primary">
          Let it join
        </Button>
      </form>
      {notice && <p role="status">{notice}</p>}
      {error && <p role="alert">{error}</p>}
      <h3>Getting back in</h3>
      <PrintedCode tested={!!state?.tested} onDone={() => void load()} />
    </section>
  );
}

export function FirstUse({ open, passkeys }: { open: (page: string) => void; passkeys?: ReactNode }) {
  const { state, error, setError, load } = useDevices();
  const [step, setStep] = useState(0);
  const [agents, setAgents] = useState<Agent[]>([]);
  const [bundle, setBundle] = useState("");
  const [preview, setPreview] = useState("");
  useEffect(() => {
    if (step === 2)
      void listAgents()
        .then((r) => setAgents(r.agents))
        .catch((e) => setError(message(e)));
  }, [step, setError]);
  if (!state || state.completed) return null;
  async function inspect(file?: File) {
    if (!file) return;
    setBundle("");
    setPreview("");
    try {
      const text = await file.text();
      const result = await previewVaultImport(text);
      setBundle(text);
      setPreview(
        result.item_count +
          " logins and notes · " +
          result.duplicate_candidates.length +
          " possible doubles. Nothing added yet.",
      );
    } catch (e) {
      setError(message(e));
    }
  }
  async function bring() {
    try {
      const result = await commitVaultImport(bundle, "skip");
      setPreview(result.created + " added · " + result.skipped + " skipped");
      setBundle("");
    } catch (e) {
      setError(message(e));
    }
  }
  async function stop(agent: Agent) {
    try {
      const changed = await stopAgent(agent.id);
      setAgents((list) => list.map((a) => (a.id === agent.id ? changed : a)));
    } catch (e) {
      setError(message(e));
    }
  }
  async function finish() {
    try {
      await deviceAction("finish");
      await load();
    } catch (e) {
      setError(message(e));
    }
  }
  return (
    <section
      className="device-tools first-use panel-card"
      aria-label="First steps"
    >
      <strong>Set up your vault · Step {step + 1} of 4</strong>
      <progress aria-label="Vault setup progress" max={4} value={step+1} />
      <small>Changes here apply to your vault.</small>
      <h2>
        {
          [
            "This is your front door.",
            "Bring your passwords.",
            "Who works for you?",
            "Could you get back in?",
          ][step]
        }
      </h2>
      {step === 0 && (
        <p>
          In Strict mode your passphrase opens this door. Use it again to
          approve an agent or see a password.
        </p>
      )}
      {step === 0 && passkeys}
      {step === 1 && (
        <>
          <label>
            Choose a backup from this app
            <Input
              type="file"
              accept=".json,application/json"
              onChange={(e) => void inspect(e.target.files?.[0])}
            />
          </label>
          {preview && <p role="status">{preview}</p>}
          {bundle && (
            <Button onClick={() => void bring()}>
              Bring them in · skip doubles
            </Button>
          )}
          <Button onClick={() => open("recovery")}>More ways to import</Button>
        </>
      )}
      {step === 2 && (
        <>
          {agents.length === 0 ? (
            <p>No one has asked yet. New agents appear here when they ask.</p>
          ) : (
            agents.map((agent) => (
              <div key={agent.id} className="device-row">
                <span>{agent.name}</span>
                {agent.status === "stopped" ? (
                  "Stopped"
                ) : (
                  <Button onClick={() => void stop(agent)}>Stop</Button>
                )}
              </div>
            ))
          )}
          <Button onClick={() => open("settings")}>Add a device</Button>
        </>
      )}
      {step === 3 && (
        <PrintedCode tested={state.tested} onDone={() => void load()} />
      )}
      {error && <p role="alert">{error}</p>}
      <div className="inline-actions">
        {step > 0 && <Button onClick={() => setStep(step - 1)}>Back</Button>}
        {step < 3 && (
          <Button
            className="button-primary"
            onClick={() => {
              setBundle("");
              setStep(step + 1);
            }}
          >
            Continue
          </Button>
        )}
        <Button onClick={() => void finish()}>Finish later in Settings</Button>
      </div>
    </section>
  );
}
