import { useEffect, useRef, useState, type FormEvent } from "react";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Button } from "./ui/button-adapter";
import { reviewVerificationHost, type CapacityResult } from "../lib/capacity";

function utc(timestamp: number) {
  return (
    new Date(timestamp).toISOString().slice(0, 19).replace("T", " ") + " UTC"
  );
}

// A snapshot can inform a deployment review. The signed deployment and the
// worker's own admission checks continue to own every effect.
export function VerificationHost() {
  const [id, setId] = useState("");
  const [result, setResult] = useState<CapacityResult>();
  const [busy, setBusy] = useState(false);
  const [age, setAge] = useState<"current" | "stale" | "closed">("current");
  const active = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => active.current?.abort(), []);
  useEffect(() => {
    if (!result?.cutoff || !result.reviewed) return;
    const closeAfter = Math.max(0, result.cutoff - Date.now());
    const refreshAfter = Math.max(0, result.reviewed + 60_000 - Date.now());
    const close = setTimeout(() => setAge("closed"), closeAfter);
    const refresh =
      closeAfter > refreshAfter
        ? setTimeout(() => setAge("stale"), refreshAfter)
        : undefined;
    return () => {
      clearTimeout(close);
      clearTimeout(refresh);
    };
  }, [result]);

  async function inspect(event: FormEvent) {
    event.preventDefault();
    if (active.current || !id.trim()) return;
    const request = new AbortController();
    active.current = request;
    setBusy(true);
    setResult(undefined);
    setAge("current");
    try {
      const current = await reviewVerificationHost(id.trim(), request.signal);
      if (!request.signal.aborted) setResult(current);
    } catch {
      if (!request.signal.aborted) {
        setResult({
          title: "Review unavailable",
          next: "Check the connection to Compute Manager and try again.",
        });
      }
    } finally {
      if (active.current === request) {
        active.current = undefined;
        setBusy(false);
      }
    }
  }

  const closed =
    age === "closed" ||
    (result?.cutoff !== undefined && result.cutoff <= Date.now());
  const stale = age === "stale";
  return (
    <section
      aria-labelledby="verification-host"
      className="border-y border-[color:var(--color-neutral-slate-700)] py-6"
    >
      <div className="grid gap-5 md:grid-cols-2 md:items-end">
        <div>
          <h2 id="verification-host" className="text-lg font-semibold">
            Website verification host
          </h2>
          <p className="mt-1 max-w-lg text-sm leading-6 text-[color:var(--color-neutral-slate-300)]">
            Check an existing rental’s lease, receipt and Bridge connection.
            This check cannot order a server or start a deployment.
          </p>
        </div>
        <form onSubmit={inspect} className="grid gap-2">
          <label htmlFor="rental-id" className="text-sm font-medium">
            Compute Manager instance ID
          </label>
          <div className="flex flex-wrap items-center gap-3">
            <Input
              id="rental-id"
              required
              autoComplete="off"
              spellCheck={false}
              maxLength={128}
              className="h-11 min-w-0 flex-1 basis-40 font-mono"
              value={id}
              onChange={(event) => {
                active.current?.abort();
                active.current = undefined;
                setId(event.target.value);
                setResult(undefined);
                setBusy(false);
                setAge("current");
              }}
            />
            <Button
              type="submit"
              variant="outline"
              disabled={!id.trim() || busy}
            >
              {busy ? "Checking…" : "Check host"}
            </Button>
          </div>
        </form>
      </div>
      <div role="status" aria-live="polite" aria-atomic="true">
        {result && (
          <div className="mt-5 grid gap-4 border-l-2 border-[color:var(--color-primary-blue-400)] pl-4 md:grid-cols-2">
            <div>
              <p className="font-semibold">
                {closed
                  ? "Admission closed"
                  : stale
                    ? "Refresh the host check"
                    : result.title}
              </p>
              <p className="mt-1 text-sm leading-6 text-[color:var(--color-neutral-slate-300)]">
                {closed
                  ? "Stop accepting checks and confirm cleanup in Compute Manager."
                  : stale
                    ? "The last review is a minute old. Recheck the rental and its current Bridge connection."
                    : result.next}
              </p>
            </div>
            {result.cutoff && result.end && (
              <dl className="grid content-start gap-2 text-sm">
                {(
                  [
                    ["Close admission", result.cutoff],
                    ["Lease ends", result.end],
                  ] as const
                ).map(([label, time]) => (
                  <div
                    key={label}
                    className="flex flex-wrap justify-between gap-x-2 gap-y-1"
                  >
                    <dt className="text-[color:var(--color-neutral-slate-300)]">
                      {label}
                    </dt>
                    <dd className="font-mono">
                      <time dateTime={new Date(time).toISOString()}>
                        {utc(time)}
                      </time>
                    </dd>
                  </div>
                ))}
              </dl>
            )}
          </div>
        )}
      </div>
    </section>
  );
}
