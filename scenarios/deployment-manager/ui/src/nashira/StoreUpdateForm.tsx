import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { request } from "./shops";
import { Waiting } from "./feedback";
import {
  stages,
  reasons,
  submissionPath,
  type StoreScope,
  type StoreUpdate,
} from "./storeReview";
import type { Report } from "./usePackageReport";

export interface Edit {
  revision: number;
  current?: StoreUpdate;
  package?: Pick<Report, "version" | "sha256">;
}
export function StoreUpdateForm({
  edit,
  scope,
  done,
  stale,
}: {
  edit: Edit;
  scope: StoreScope;
  done: (saved: boolean) => void;
  stale: boolean;
}) {
  const client = useQueryClient();
  const current = edit.current;
  const [stage, setStage] = useState<string>(current?.stage ?? "preparing");
  const key = ["shops", scope.app, scope.profile];
  const save = useMutation({
    retry: false,
    mutationFn: (form: FormData) => {
      const digest = form.get("digest");
      return request<StoreUpdate>(submissionPath, {
        ...Object.fromEntries(
          Array.from(form).filter(([, value]) => value !== ""),
        ),
        ...scope,
        digest:
          typeof digest === "string"
            ? digest
                .trim()
                .replace(/^sha256:/i, "")
                .toLowerCase()
            : "",
        expected_revision: edit.revision,
      });
    },
    onSuccess: async () => {
      // Read the server projection, including device checks, before showing
      // the next action. A just-reported release can already have reports.
      await client.invalidateQueries({ queryKey: key, exact: true });
      done(true);
    },
  });
  const same = !!edit.current;
  const fixed = same || !!edit.package;
  return (
    <form
      className="submission-form"
      onSubmit={(event) => {
        event.preventDefault();
        if (!stale && !save.isPending)
          save.mutate(new FormData(event.currentTarget));
      }}
    >
      <fieldset disabled={save.isPending}>
        <legend>{same ? "Update this submission" : "Track a build"}</legend>
        <label>
          Build version
          <input
            name="version"
            autoFocus={!fixed}
            required
            readOnly={fixed}
            maxLength={64}
            defaultValue={current?.version ?? edit.package?.version}
            autoCapitalize="none"
            spellCheck={false}
          />
        </label>
        <label>
          Build SHA-256
          <input
            name="digest"
            required
            readOnly={fixed}
            defaultValue={current?.digest ?? edit.package?.sha256}
            autoCapitalize="none"
            spellCheck={false}
            pattern="(sha256:)?[a-fA-F0-9]{64}"
            title="Enter the 64 hexadecimal digits from the build report."
          />
        </label>
        <label>
          Store status
          <select
            name="stage"
            autoFocus={fixed}
            value={stage}
            onChange={(e) => setStage(e.target.value)}
          >
            {Object.entries(stages).map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </select>
        </label>
        <label>
          Store reference{stage === "preparing" ? " (optional)" : ""}
          <input
            name="reference"
            required={stage !== "preparing"}
            maxLength={96}
            spellCheck={false}
            autoCapitalize="none"
            autoComplete="off"
            defaultValue={current?.reference}
            placeholder="Submission ID or build number"
          />
        </label>
        {stage === "changes_requested" && (
          <label>
            What needs work
            <select name="reason" required defaultValue={current?.reason ?? ""}>
              <option value="" disabled>
                Choose a reason
              </option>
              {Object.entries(reasons).map(([value, label]) => (
                <option key={value} value={value}>
                  {label}
                </option>
              ))}
            </select>
          </label>
        )}
        <label>
          Follow up on the Street (optional)
          <input
            name="follow_up"
            type="date"
            defaultValue={
              stage === current?.stage ? current.follow_up : undefined
            }
            key={stage}
          />
        </label>
      </fieldset>
      {edit.revision > 0 && edit.current?.revision !== edit.revision && (
        <p>
          This becomes the build tracked on the Street. The previous report
          stays in history and its reminder ends.
        </p>
      )}
      <p className="mut">
        Only record what the dashboard shows. Leave out private links and
        credentials. Saving here never submits or publishes a build.
      </p>
      {(save.error || stale) && (
        <p role="alert">
          {stale
            ? "Another update arrived. Check the latest entry before editing again."
            : save.error?.message}{" "}
          <button
            type="button"
            className="b"
            onClick={() => {
              done(false);
              void client.invalidateQueries({ queryKey: key, exact: true });
            }}
          >
            Reload status
          </button>
        </p>
      )}
      <div className="row">
        <button className="b pri" disabled={save.isPending || stale}>
          {save.isPending ? (
            <Waiting since={save.submittedAt}>Saving update…</Waiting>
          ) : (
            "Save update"
          )}
        </button>
        <button
          type="button"
          className="b"
          disabled={save.isPending}
          onClick={() => done(false)}
        >
          Cancel
        </button>
      </div>
    </form>
  );
}
