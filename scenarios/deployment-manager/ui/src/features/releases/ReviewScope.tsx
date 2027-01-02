import { inputs, type useReviewScope } from "./useReviewScope";
import { Retry, Waiting } from "../../nashira/feedback";
import "./reviewScope.css";

export function ReviewScope({
  scope,
  disabled,
  onChange,
}: {
  scope: ReturnType<typeof useReviewScope>;
  disabled: boolean;
  onChange: () => void;
}) {
  const { identity, query, verified, fields } = scope;
  if (!identity) return null;
  if (query.error)
    return (
      <Retry
        title="Couldn’t read the signed build’s declarations"
        error={query.error}
        retry={() => void query.refetch()}
      />
    );
  if (!query.data) return <Waiting>Reading declarations at the signed commit…</Waiting>;
  const known = Object.entries(inputs).filter(([key]) => verified[key]);
  return (
    <fieldset className="rd-scope" disabled={disabled}>
      <legend>Which checks apply?</legend>
      <p>
        Choose who this release reaches and how they pay. These choices apply only to this
        build and destination.
      </p>
      <div className="rd-questions">
        {fields.map((field) => (
          <label key={field.label}>
            {field.label}
            <select
              required
              value={field.value}
              onChange={(e) => {
                onChange();
                scope.change(field, e.target.value);
              }}
            >
              <option value="">Choose…</option>
              {field.options.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.name}
                </option>
              ))}
            </select>
          </label>
        ))}
      </div>
      {scope.facts.paid_release === "true" && (
        <p>
          Paid releases also need independent checks of onboarding, support and what
          happens when payment stops.
        </p>
      )}
      {!!known.length && (
        <details>
          <summary>{known.length} declarations from the build</summary>
          <p>
            Signed target and app declarations at{" "}
            <code>{identity.candidateCommit.slice(0, 10)}</code>. Each applicable check
            still needs evidence.
          </p>
          <ul>
            {known.map(([key, label]) => (
              <li key={key}>
                {label} · {verified[key] === "true" ? "Yes" : "No"}
              </li>
            ))}
          </ul>
        </details>
      )}
    </fieldset>
  );
}
