import { useEffect, useRef, useState } from "react";
import { useLocation } from "react-router-dom";
import { Usage } from "./Usage";
import "./usage.css";
import { ApiError } from "../api/client";
import { Sheet } from "../app/controls";
import { useWords } from "../app/words";
import { Choice, InlineError } from "./fields";
import type { usePolicy } from "./data";

export function Spending({ data, update, error, refetch }: ReturnType<typeof usePolicy>) {
  const w = useWords();
  const [draft, setDraft] = useState<string>();
  const original = useRef<number>();
  const section = useRef<HTMLElement>(null);
  const { hash } = useLocation();
  const ready = Boolean(data);
  useEffect(() => {
    if (ready && hash === "#spending") section.current?.scrollIntoView({ block: "start" });
  }, [ready, hash]);
  const open = (amount: number) => {
    original.current = data?.monthly_usd;
    update.reset();
    setDraft(String(amount));
  };
  const close = () => { if (!update.isPending) setDraft(undefined); };
  if (!data) return null;
  const changed = original.current !== data.monthly_usd ||
    (update.error instanceof ApiError && update.error.status === 412);
  const caps = [5, 10, 25, 0];
  if (!caps.includes(data.monthly_usd)) caps.unshift(data.monthly_usd);
  return (
    <>
      <section ref={section} id="spending">
        <h2>{w("Spending")}</h2>
        <Usage limit={data.monthly_usd} />
        <Choice
          name="Never spend more than"
          note={w("In a month. Lower service limits still apply.")}
          value={data.monthly_usd}
          options={caps.map((n) => [n, n ? `$${n}` : "Nothing"])}
          disabled={update.isPending}
          change={open}
        />
        <button className="line" type="button" disabled={update.isPending} onClick={() => open(data.monthly_usd)}>
          {w("Set another limit")}
        </button>
      </section>
      {draft !== undefined && (
        <Sheet title={w("Monthly spending limit")} onClose={close}>
          <form
            className="tz-form"
            onSubmit={(event) => {
              event.preventDefault();
              const amount = Number(draft);
              if (draft && Number.isFinite(amount) && amount >= 0 && !update.isPending) {
                update.mutate({ monthly_usd: amount }, { onSuccess: () => setDraft(undefined) });
              }
            }}
          >
            <label>
              {w("USD")}
              <input
                type="number"
                min={0}
                step={0.01}
                required
                inputMode="decimal"
                disabled={update.isPending}
                value={draft}
                onChange={(e) => setDraft(e.currentTarget.value)}
              />
            </label>
            <p className="soft">{w("Use zero to prevent paid work. This change does not buy anything.")}</p>
            {changed ? (
              <div className="tz-limit-changed" role="alert">
                <p>{w("Settings changed on another device.")}</p>
                {error ? <InlineError error={error} retry={() => void refetch()} /> : (
                  <strong>{w("Current limit")} <bdi>{w("USD")} {data.monthly_usd}</bdi></strong>
                )}
                <button className="line" type="button" onClick={close} disabled={update.isPending}>
                  {w("Keep current limit")}
                </button>
              </div>
            ) : <InlineError error={update.error} />}
            <button className="solid" disabled={update.isPending || draft === "" || (changed && !!error)}>
              {w(update.isPending ? "Saving…" : changed ? "Use my limit" : "Apply")}
            </button>
          </form>
        </Sheet>
      )}
    </>
  );
}
