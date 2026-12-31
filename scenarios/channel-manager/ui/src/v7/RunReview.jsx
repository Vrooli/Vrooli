import { useState, useRef } from "react";
import { Field, B, LocalForm, Check, Hint } from "./shared";
import { SRow } from "./settingsControls";
import { request } from "./request";

const issues = [
  "unknown",
  "navigation",
  "missing_element",
  "hidden",
  "disabled",
  "obstructed",
  "ambiguous",
  "expectation",
  "wait",
  "timeout",
  "unavailable",
];
const options = [
  ["Scripted", "Inspect the existing run in Device Control"],
  ["Local AI", "Ask a model on this computer"],
  ["Vrooli credits", "Review a single paid diagnosis"],
];

function analyze(input) {
  return request("/settings/analysis", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    signal: AbortSignal.timeout(48000),
    body: JSON.stringify(input),
  });
}
const usd = (n) =>
  (n / 1000000).toLocaleString("en-US", {
    style: "currency",
    currency: "USD",
    maximumFractionDigits: 6,
  });

// Keep only the lookup parameters. The Device Control ledger owns the result.
// A refresh after dispatch must offer a receipt lookup, never another run.
function prior(key) {
  try {
    return JSON.parse(sessionStorage.getItem(key));
  } catch {
    return null;
  }
}
export function RunReview({ enabled, billing, close, manage, format }) {
  const { account, data, usage } = billing;
  const key = "channel-manager.review." + account?.id;
  const [record, setRecord] = useState(() => account && prior(key));
  const [choice, choose] = useState(record ? "Vrooli credits" : "Scripted");
  const [execution, setExecution] = useState(""),
    [issue, setIssue] = useState("unknown");
  const [quote, setQuote] = useState(null),
    [result, setResult] = useState(null),
    [error, fail] = useState("");
  const [busy, wait] = useState(false),
    running = useRef(false);
  const paid = choice === "Vrooli credits";
  const source = paid ? "vrooli-credits" : "local";
  const query = { execution_id: execution.trim(), issue, locale: "en" };
  const route = quote?.sources.find((item) => item.source === source);
  const restriction = !enabled
    ? "Enable Device Control to review a failed run."
    : !paid
      ? ""
      : !account
        ? "Choose a verified business account first."
        : !data.default_payer || account.role !== "owner"
          ? "Device Control can only charge the linked owner’s default business account."
          : !(usage.wallet?.available > 0) || usage.remaining?.ai_credits === 0
            ? "Check the available balance and monthly limit first."
            : "";
  async function submit(action) {
    if (running.current) return;
    running.current = true;
    wait(true);
    fail("");
    try {
      if (action === "preview") {
        setQuote(await analyze({ ...query, action }));
        return;
      }
      let operation = record?.operation;
      if (action === "run") {
        operation = {
          ...query,
          source,
          operation_id: crypto.randomUUID(),
          fingerprint: quote.fingerprint,
          max_cost_micros: route.max_cost_micros,
        };
        if (paid) {
          operation.expected_payer = account.id;
          const next = { operation, pending: true };
          sessionStorage.setItem(key, JSON.stringify(next));
          setRecord(next);
        }
      }
      const reply = await analyze({
        ...operation,
        action,
        approved: action === "run",
      });
      setResult(reply);
      if (paid) {
        const next = { operation, pending: false };
        sessionStorage.setItem(key, JSON.stringify(next));
        setRecord(next);
      }
    } catch (err) {
      if (paid && action === "run" && [400, 403, 409].includes(err.status)) {
        setRecord(null);
        sessionStorage.removeItem(key);
        setQuote(null);
      }
      fail(err.message);
    } finally {
      running.current = false;
      wait(false);
    }
  }
  if (result)
    return (
      <>
        <div className="fn-ticket">
          <span className="cap">Device Control · {result.source}</span>
          <h3>{result.model}</h3>
          {paid && (
            <>
              <div>
                Provider cost
                <b>
                  {result.cost_micros == null
                    ? "Unreported"
                    : usd(result.cost_micros)}
                </b>
              </div>
              <div>
                Usage
                <b>
                  {format(result.credits_charged)} {data.label}
                </b>
              </div>
            </>
          )}
        </div>
        <small style={{ overflowWrap: "anywhere" }}>
          Operation {result.operation_id}
        </small>
        {result.consent_warning && (
          <Hint warn>
            Check permissions in Device Control. Consent withdrawal could not be
            confirmed.
          </Hint>
        )}
        <p>{result.hypothesis}</p>
        <ol>
          {result.checks.map((check, i) => (
            <li key={i}>{check}</li>
          ))}
        </ol>
        <B cls="primary" onClick={close}>
          Done
        </B>
      </>
    );
  return (
    <>
      <h3>Review a failed browser run</h3>
      <div className="sf-lines">
        {options.map(([name, detail]) => (
          <SRow
            key={name}
            label={name}
            detail={detail}
            aria-pressed={choice === name}
            disabled={busy}
            next={() => {
              choose(name);
              fail("");
              setQuote(null);
            }}
          >
            {choice === name && <Check />}
          </SRow>
        ))}
      </div>
      {choice === "Scripted" ? (
        <>
          <Hint>
            0 Vrooli credits. Inspect the failed step yourself. No AI request.
          </Hint>
          <B cls="primary" onClick={close}>
            Done
          </B>
        </>
      ) : (
        <>
          {paid && record && (
            <div className="fn-ticket">
              <b>
                {record.pending ? "Awaiting confirmation" : "Last operation"}
              </b>
              <small style={{ overflowWrap: "anywhere" }}>
                {record.operation.operation_id}
              </small>
              <B cls="link" disabled={busy} onClick={() => submit("receipt")}>
                Check receipt
              </B>
              <small>Checking does not start another request.</small>
            </div>
          )}
          {paid && record?.pending ? null : restriction ? (
            <>
              <Hint warn>{restriction}</Hint>
              {!enabled && (
                <B cls="line" onClick={manage}>
                  Manage integrations
                </B>
              )}
            </>
          ) : !quote ? (
            <LocalForm onSubmit={() => submit("preview")}>
              <Field
                label="Failed execution ID"
                value={execution}
                required
                maxLength={36}
                disabled={busy}
                onChange={(e) => setExecution(e.target.value)}
              />
              <Field label="Issue">
                <select
                  value={issue}
                  disabled={busy}
                  onChange={(e) => setIssue(e.target.value)}
                >
                  {issues.map((item) => (
                    <option key={item} value={item}>
                      {item.replaceAll("_", " ")}
                    </option>
                  ))}
                </select>
              </Field>
              <B
                cls="primary"
                disabled={busy || !execution.trim()}
                type="submit"
              >
                Preview facts and cost
              </B>
            </LocalForm>
          ) : (
            <>
              <div className="fn-ticket">
                <b>{paid ? account.display_name : "Local model"}</b>
                <div>
                  Action<b>{quote.facts.action}</b>
                </div>
                <div>
                  Issue<b>{quote.facts.issue.replaceAll("_", " ")}</b>
                </div>
                <div>
                  Step
                  <b>
                    {quote.facts.step || "Unknown"} / {quote.facts.steps}
                  </b>
                </div>
                <div>
                  Elapsed<b>{quote.facts.elapsed_ms} ms</b>
                </div>
                <div>
                  Language<b>{quote.facts.locale}</b>
                </div>
                <div>
                  Maximum output<b>{quote.output_tokens} tokens</b>
                </div>
                {route && (
                  <div>
                    Maximum provider cost<b>{usd(route.max_cost_micros)}</b>
                  </div>
                )}
              </div>
              {!route ? (
                <Hint warn>
                  This source is unavailable. Choose another option.
                </Hint>
              ) : (
                <>
                  <small>
                    {paid
                      ? "Send only the displayed facts to a remote model. Device Control requests a one-day privacy grant and attempts to revoke it immediately after this request. Check permissions there if interrupted. Vrooli settles usage in credits."
                      : "0 Vrooli credits. This request stays local."}{" "}
                    Screenshots, URLs and captions are excluded.
                  </small>
                  <B
                    cls="primary"
                    disabled={busy}
                    onClick={() => submit("run")}
                  >
                    {paid
                      ? "Approve one request up to " +
                        usd(route.max_cost_micros)
                      : "Run local review"}
                  </B>
                </>
              )}
              <B
                cls="line"
                disabled={busy}
                onClick={() => {
                  fail("");
                  setQuote(null);
                }}
              >
                Change execution
              </B>
            </>
          )}
          {busy && <small role="status">Checking with Device Control…</small>}
          {error && <small role="alert">{error}</small>}
        </>
      )}
    </>
  );
}
