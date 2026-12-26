import { useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { keyLimit, type KeyLimit } from "./lib/passwordManagerApi";

function micros(value: string) {
  if (!/^\d+(?:\.\d{1,6})?$/.test(value)) return NaN;
  const [whole, fraction = ""] = value.split(".");
  const amount = Number(whole) * 1_000_000 + Number(fraction.padEnd(6, "0"));
  return amount <= 1_000_000_000_000 ? amount : NaN;
}

function dollars(amount: number) {
  return (amount / 1_000_000).toLocaleString("en-US", {
    style: "currency",
    currency: "USD",
    maximumFractionDigits: 6,
  });
}

export function KeyLimitForm({ itemId }: { itemId: string }) {
  return <Budget key={itemId} id={itemId} />;
}

function Budget({ id }: { id: string }) {
  const [data, setData] = useState<KeyLimit>();
  const [cost, setCost] = useState("");
  const [limit, setLimit] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function load(change?: Pick<KeyLimit, "limit_micros" | "cost_micros">) {
    setError("");
    setBusy(true);
    try {
      const next = await keyLimit(id, change);
      setData(next);
      setCost(String(next.cost_micros / 1_000_000));
      setLimit(String(next.limit_micros / 1_000_000));
    } catch {
      setError("Couldn’t check the limit. Try again.");
    } finally {
      setBusy(false);
    }
  }

  function save() {
    const cost_micros = micros(cost);
    const limit_micros = micros(limit);
    if (!Number.isFinite(limit_micros) || !(cost_micros > 0)) {
      setError(
        "Enter a daily amount of zero or more and a positive request cost. Use up to six decimal places.",
      );
      return;
    }
    void load({ limit_micros, cost_micros });
  }

  return (
    <section aria-label="Daily key limit">
      {!data ? (
        <Button type="button" disabled={busy} onClick={() => void load()}>
          Daily key limit
        </Button>
      ) : (
        <>
          <h3>Daily key limit</h3>
          <p role="status">
            {data.cost_micros
              ? `${dollars(data.reserved_micros)} reserved of ${dollars(data.limit_micros)} today`
              : "No daily limit"}
          </p>
          <p>
            Each request through this app reserves the maximum cost you enter,
            even if it times out. The limit resets at midnight UTC. Calls
            outside this app and higher prices at the provider can still cost
            more.
          </p>
          <label>
            Maximum per request ($)
            <Input
              inputMode="decimal"
              value={cost}
              onChange={(e) => setCost(e.target.value)}
            />
          </label>
          <label>
            Per day ($)
            <Input
              inputMode="decimal"
              value={limit}
              onChange={(e) => setLimit(e.target.value)}
            />
          </label>
          <Button type="button" disabled={busy} onClick={save}>
            Save limit
          </Button>
          {data.cost_micros > 0 && (
            <Button
              type="button"
              disabled={busy}
              onClick={() => void load({ limit_micros: 0, cost_micros: 0 })}
            >
              Remove limit
            </Button>
          )}
        </>
      )}
      {error && <p role="alert">{error}</p>}
    </section>
  );
}
