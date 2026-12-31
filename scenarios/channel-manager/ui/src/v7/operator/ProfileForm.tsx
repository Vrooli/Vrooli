import { useState } from "react";
import { display, input, type Ledger, type Profile, type Save } from "./ledger";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { Commit } from "./Commit";

export function ProfileForm({ ledger, save, current }: { ledger: Ledger; save: Save; current?: Profile }) {
  const [platform, setPlatform] = useState(
    current?.platform_id || ledger.platforms.x?.id || Object.keys(ledger.platforms)[0] || "",
  );
  const conditions = Array.from(
    new Set(
      Object.values(ledger.programs || {})
        .filter((p) => p.platform_id === platform)
        .flatMap((p) => p.preconditions),
    ),
  );
  return (
    <Commit
      testId={current ? undefined : selectors.operator.createButton}
      label={current ? i18n.t(strings.operations.saveProfile) : i18n.t(strings.operations.createProfile)}
      submit={(data) => {
        const ref = input(data, "approval");
        const changes = {
          handle: input(data, "handle"),
          display_label: input(data, "label"),
          purpose: input(data, "purpose"),
          environment_ref: input(data, "environment"),
          owner_ref: input(data, "owner"),
          notes: input(data, "notes"),
          goals: input(data, "goals").split("\n").filter(Boolean),
          d009_acceptance_ref: ref,
          automation_mode: ref ? "operator-gated" : "manual",
        };
        if (current)
          return save(
            "/identities/" + encodeURIComponent(current.id),
            { ...current, ...changes },
            i18n.t(strings.operations.profileUpdated),
            "PUT",
          );
        else
          return save(
            "/identities",
            {
              ...changes,
              id: input(data, "id"),
              platform_id: platform,
              attestations: Object.fromEntries(conditions.map((c) => [c, data.has(c)])),
            },
            i18n.t(strings.operations.profileCreated),
          );
      }}
    >
      {!current && (
        <div className="op-grid">
          <label>
            {" "}
            {i18n.t(strings.operations.platform)}{" "}
            <select value={platform} onChange={(e) => setPlatform(e.target.value)}>
              {Object.keys(ledger.platforms).map((id) => (
                <option key={id}>{id}</option>
              ))}
            </select>
          </label>
          <label>
            {" "}
            {i18n.t(strings.operations.profileID)}{" "}
            <input
              name="id"
              data-testid={selectors.operator.identityInput}
              pattern="[A-Za-z0-9_][A-Za-z0-9_.\-]*"
              required
            />
          </label>
        </div>
      )}
      <div className="op-grid">
        <label>
          {" "}
          {i18n.t(strings.operations.publicHandle)}{" "}
          <input
            name="handle"
            data-testid={selectors.operator.handle}
            required
            defaultValue={current?.handle}
          />
        </label>
        <label>
          {" "}
          {i18n.t(strings.operations.displayName)}{" "}
          <input name="label" defaultValue={current?.display_label} />
        </label>
        <label>
          {" "}
          {i18n.t(strings.operations.purpose)}{" "}
          <input name="purpose" required defaultValue={current?.purpose || "brand"} />
        </label>
        <label>
          {" "}
          {i18n.t(strings.operations.environmentReference)}{" "}
          <input
            name="environment"
            data-testid={selectors.operator.environment}
            required
            defaultValue={current?.environment_ref}
          />
        </label>
        <label>
          {" "}
          {i18n.t(strings.operations.ownerReference)} <input name="owner" defaultValue={current?.owner_ref} />
        </label>
        <label>
          {" "}
          {i18n.t(strings.operations.browserApprovalReferenceOptional)}{" "}
          <input name="approval" defaultValue={current?.d009_acceptance_ref} />
        </label>
      </div>
      <small> {i18n.t(strings.operations.useExistingReferencesOnlyNeverEnterC)} </small>
      <div className="op-grid">
        <label>
          {" "}
          {i18n.t(strings.operations.goalsOnePerLine)}{" "}
          <textarea name="goals" defaultValue={current?.goals?.join("\n")} />
        </label>
        <label>
          {" "}
          {i18n.t(strings.operations.notes)} <textarea name="notes" defaultValue={current?.notes} />
        </label>
      </div>
      {!current && conditions.length > 0 && (
        <div>
          <b>{i18n.t(strings.operations.warmingPrerequisites)}</b>
          <small>{i18n.t(strings.operations.confirmOnlyTheChecksYouCompletedStar)}</small>
          {conditions.map((c) => (
            <label className="op-check" key={c}>
              <input
                data-testid={
                  c === "region_locked" ? selectors.operator.region : selectors.operator.fingerprint
                }
                name={c}
                type="checkbox"
              />
              {display(c)}
            </label>
          ))}
        </div>
      )}
    </Commit>
  );
}
