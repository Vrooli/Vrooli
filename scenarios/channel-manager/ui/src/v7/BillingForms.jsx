import { useState } from "react";
import { ArrowUpRight, B, Field, LocalForm } from "./shared";
import { request } from "./request";

export function SignIn({ select }) {
  const [device, setDevice] = useState(null),
    [busy, setBusy] = useState(false),
    [message, show] = useState("");
  async function act(action) {
    setBusy(true);
    show("");
    try {
      const response = await request("/settings/signin", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ action, code: device?.code }),
      });
      if (response.linked) select("");
      else if (response.pending)
        show(
          "Waiting for approval. Check again after approving this computer.",
        );
      else setDevice(response.code ? response : null);
    } catch (err) {
      show(err.message);
      setDevice(null);
    } finally {
      setBusy(false);
    }
  }
  return (
    <section>
      <h2>Connect this computer</h2>
      <p>
        Vrooli will save your approved session in this computer’s credential
        store. Other Vrooli apps on this computer can also use it.
      </p>
      {device ? (
        <div className="fn-ticket">
          <small>Enter this code on Vrooli and approve Channel Manager.</small>
          <h3>{device.code}</h3>
          <a
            className="btn link"
            target="_blank"
            rel="noopener noreferrer"
            href={device.url}
          >
            Open Vrooli <ArrowUpRight />
          </a>
          <div>
            <B cls="primary" disabled={busy} onClick={() => act("check")}>
              Check approval
            </B>
            <B disabled={busy} onClick={() => act("cancel")}>
              Cancel
            </B>
          </div>
        </div>
      ) : (
        <B cls="primary" disabled={busy} onClick={() => act("begin")}>
          Get sign-in code
        </B>
      )}
      {message && <small role="status">{message}</small>}
    </section>
  );
}

export function Receipt({ data, account, format }) {
  const [id, setID] = useState(""),
    [receipt, setReceipt] = useState(null),
    [busy, setBusy] = useState(false),
    [error, fail] = useState("");
  async function find() {
    setBusy(true);
    fail("");
    setReceipt(null);
    try {
      const result = await request(
        "/settings/billing?account=" +
          encodeURIComponent(account.id) +
          "&receipt=" +
          encodeURIComponent(id.trim()),
      );
      if (
        result.receipt?.business_account_id !== account.id ||
        result.receipt.reservation_id !== id.trim()
      )
        throw Error("This receipt could not be verified.");
      setReceipt(result.receipt);
    } catch (err) {
      fail(err.message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <LocalForm onSubmit={find}>
        <Field
          label="Device Control reservation ID"
          required
          maxLength={128}
          value={id}
          disabled={busy}
          onChange={(e) => {
            setID(e.target.value);
            setReceipt(null);
            fail("");
          }}
        />
        <B cls="primary" disabled={busy || !id.trim()} type="submit">
          Find receipt
        </B>
      </LocalForm>
      {error && <small role="alert">{error}</small>}
      {receipt && (
        <div className="fn-ticket">
          <h3>{account.display_name}</h3>
          <small>
            {receipt.provider} · {receipt.model}
          </small>
          <div>
            Status<b>{receipt.status}</b>
          </div>
          <div>
            Actions<b>{receipt.browser_actions}</b>
          </div>
          <div>
            Final usage
            <b>
              {format(receipt.credits_charged)} {data.label}
            </b>
          </div>
        </div>
      )}
    </>
  );
}

