import {
  choices,
  usd,
  type SetupReceipt,
  type useSetupRequest,
} from "./useSetupRequest";
export function SetupOptions({
  setup,
  busy,
  edit,
}: {
  setup: ReturnType<typeof useSetupRequest>;
  busy: boolean;
  edit: () => void;
}) {
  return (
    <fieldset className="wh-setup" disabled={busy}>
      <legend>Ask the operator</legend>
      <p className="wh-note">
        Selected steps go to the operator’s inbox. The agent gets no account
        access or spending authority.
      </p>
      {choices.map(([key, label]) => (
        <label className="wh-flex" key={key}>
          <input
            type="checkbox"
            checked={setup.steps.includes(key)}
            onChange={(e) => {
              edit();
              setup.setSteps(
                e.target.checked
                  ? [...setup.steps, key]
                  : setup.steps.filter((k) => k !== key),
              );
              if (key === "fee" && !e.target.checked) {
                setup.setFee("");
                setup.setCeiling("0.00");
              }
            }}
          />
          <span>{label}</span>
        </label>
      ))}
      {setup.paid && (
        <div className="wh-cap">
          <label>
            <b>Reviewed fee (USD)</b>
            <input
              inputMode="decimal"
              maxLength={18}
              placeholder="0.00"
              value={setup.fee}
              onChange={(e) => {
                edit();
                setup.setFee(e.target.value);
              }}
            />
          </label>
          <label>
            <b>Fee limit (USD)</b>
            <input
              inputMode="decimal"
              maxLength={18}
              value={setup.ceiling}
              onChange={(e) => {
                edit();
                setup.setCeiling(e.target.value);
              }}
            />
          </label>
        </div>
      )}
      {setup.problem && <p role="alert">{setup.problem}</p>}
    </fieldset>
  );
}

const status = {
  requested: "Operator review requested",
  accepted: "Operator agreed to handle setup",
  declined: "Operator declined setup",
  closed: "Setup request closed",
  manual: "Inbox delivery unconfirmed. Handle setup manually.",
};
export function SetupStatus({
  setup,
  back,
}: {
  setup: SetupReceipt;
  back: () => void;
}) {
  return (
    <section className="wh-summary">
      <b>{status[setup.status]}</b>
      <ul>
        {choices
          .filter(([key]) => setup.setup_requests.includes(key))
          .map(([key, label]) => (
            <li key={key}>{label}</li>
          ))}
      </ul>
      {setup.reviewed_fee_cents ? (
        <p>
          Reviewed fee {usd(setup.reviewed_fee_cents)} · ceiling{" "}
          {usd(setup.fee_limit_cents)}
        </p>
      ) : null}
      <p className="wh-note">
        Agent access to these steps · none. Spending authorized ·{" "}
        {usd(setup.authorized_fee_cents)}. Confirm any changed fee separately.
      </p>
      <button className="b" onClick={back}>
        Open manual setup
      </button>
    </section>
  );
}
