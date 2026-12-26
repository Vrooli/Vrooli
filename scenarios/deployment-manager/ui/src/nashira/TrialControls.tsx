import { useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { CircleCheck } from "lucide-react";
import type { DeploymentProfile } from "../api/profiles";
import { request, type Shop, type Receipt } from "./shops";
import { Hold } from "./Hold";

import { type Trial } from "./trial";
interface Draft {
  base: string;
  head: string;
  lines: { text: string; commit: string }[];
}

export function TrialControls({
  shop,
  profile,
  trial,
  preview,
  review,
}: {
  shop: Shop;
  profile: DeploymentProfile;
  trial: Trial;
  preview: boolean;
  review: (active: boolean) => void;
}) {
  const heading = useRef<HTMLHeadingElement>(null);
  const [manual, edit] = useState<string>();
  const draft = useMutation({
    mutationFn: () =>
      request<Draft>(`shops/${shop.id}/notes`, {
        app: profile.scenario,
        profile: profile.id,
        approval_id: shop.approval_id,
        digest: shop.digest,
      }),
    retry: false,
  });
  const suggestion =
    draft.data?.lines.map((line) => line.text).join("\n") ?? "";
  const notes = manual ?? suggestion;
  const [compatible, attest] = useState(false);
  const [everyone, select] = useState(false);
  const client = useQueryClient();
  const action = useMutation({
    mutationFn: (mode: "stop" | "everyone" | "first_ten") =>
      request<Receipt>(
        `shops/${shop.id}/${mode === "stop" ? "halt" : "open"}`,
        {
          key: crypto.randomUUID(),
          profile: profile.id,
          app: profile.scenario,
          platform: "linux",
          channel: "stable",
          approval_id: shop.approval_id,
          version: mode === "stop" ? trial.version : shop.version,
          digest: shop.digest,
          audience: mode === "everyone" ? "everyone" : "first_ten",
          trial_artifact: mode === "everyone" ? 0 : trial.artifact_id,
          predecessor: trial.revision,
          compatibility: compatible ? "compatible" : "",
          note:
            mode === "stop"
              ? `Stop the trial of ${trial.version}`
              : notes.trim(),
        },
      ),
    retry: false,
    onSettled: async () => {
      await Promise.all(
        [
          ["shops", profile.scenario],
          ["trial", profile.id],
          ["releases", profile.id],
        ].map((queryKey) => client.invalidateQueries({ queryKey })),
      );
    },
  });
  const repair = trial.state === "stopped";
  const active = trial.state === "testing" || trial.state === "ready";
  const next =
    shop.state === "ready" &&
    shop.actions.includes("open") &&
    shop.version &&
    shop.digest &&
    shop.approval_id;
  const sendAll = trial.state === "ready" || everyone;
  const assessment =
    trial.candidate?.version === shop.version ? trial.candidate : undefined;
  const blocked = !sendAll && !assessment?.eligible;
  const sending =
    action.isPending ||
    action.data?.state === "waiting" ||
    action.data?.state === "not_sure";
  return (
    <>
      {trial.state !== "none" && !(repair && preview) && (
        <section>
          {active && (
            <div className="reach" role="group" aria-label="Trial progress">
              <div className={trial.admitted ? "on" : ""}>
                <i />
                <b>Offered</b>
                <small>
                  {trial.admitted} of {trial.limit ?? 10}
                </small>
              </div>
              <div className={trial.opened ? "on" : ""}>
                <i />
                <b>Opened</b>
                <small>
                  {trial.opened} of {trial.admitted}
                </small>
              </div>
              <div className={trial.state === "ready" ? "on" : ""}>
                <i />
                <b>Review</b>
                <small>
                  {trial.state === "ready"
                    ? "Ready"
                    : trial.admitted > trial.opened
                      ? `${trial.admitted - trial.opened} pending`
                      : "Waiting"}
                </small>
              </div>
              <div>
                <i />
                <b>Everyone</b>
                <small>On hold</small>
              </div>
            </div>
          )}
          {active && (
            <div className="holdr">
              <Hold
                disabled={sending}
                label="stop the trial"
                confirm={() => action.mutate("stop")}
              />
              <small>Keep the stable version available.</small>
            </div>
          )}
          {repair && (
            <ol className="line">
              <li className="done">
                <b>Nobody new gets it</b>
                {trial.stable_version && (
                  <small>The stable version is {trial.stable_version}.</small>
                )}
              </li>
              <li className="now">
                <b>Check the repair</b>
                <small>
                  {trial.admitted
                    ? "Test the fix with the same group first."
                    : "Choose a first group for the fix."}
                </small>
              </li>
              <li>
                <b>You decide who gets it</b>
                <small>Review the results before sending it to everyone.</small>
              </li>
            </ol>
          )}
        </section>
      )}
      {next &&
        trial.state !== "testing" &&
        (!repair || shop.version !== trial.version) &&
        (trial.state !== "ready" || shop.version === trial.version) && (
          <section className="sec">
            {!preview && (
              <h2 className="version-review" ref={heading} tabIndex={-1}>
                Review {shop.version}
              </h2>
            )}
            <p className="mut">
              {shop.name} · Linux ·{" "}
              {sendAll
                ? "Everyone"
                : repair && trial.admitted
                  ? `Original group of ${trial.admitted}`
                  : "First 10 installations"}
            </p>
            <h2>What people will notice</h2>
            {preview ? (
              <ul className="version-preview">
                {notes
                  .trim()
                  .split(/\r?\n/)
                  .filter((line) => line.trim())
                  .map((line, i) => (
                    <li key={i}>
                      <CircleCheck size={17} aria-hidden="true" />
                      {line}
                    </li>
                  ))}
              </ul>
            ) : (
              <>
                <textarea
                  className="version-notes"
                  maxLength={800}
                  rows={4}
                  value={notes}
                  onChange={(e) => edit(e.target.value)}
                  aria-label="Release notes"
                  placeholder="What changed for customers?"
                />
                {!draft.data && (
                  <button
                    type="button"
                    disabled={draft.isPending || sending}
                    onClick={() => draft.mutate()}
                  >
                    {draft.isPending
                      ? "Comparing versions…"
                      : "Suggest notes from changes"}
                  </button>
                )}
                {draft.isError && (
                  <p role="status">
                    {draft.error.message} You can still write your own notes.
                  </p>
                )}
                {draft.data &&
                  (suggestion ? (
                    <details>
                      <summary>Review suggested lines and sources</summary>
                      <p>
                        Git Control Tower compared{" "}
                        {draft.data.base.slice(0, 10)} to{" "}
                        {draft.data.head.slice(0, 10)}. Check the wording before
                        sending.
                      </p>
                      {draft.data.lines.map(({ text, commit }) => (
                        <p key={commit}>
                          {text}{" "}
                          <code title={commit}>{commit.slice(0, 10)}</code>
                        </p>
                      ))}
                      {manual === "" && (
                        <button type="button" onClick={() => edit(undefined)}>
                          Use these lines
                        </button>
                      )}
                    </details>
                  ) : (
                    <p role="status">
                      No customer changes stood out in this comparison. Write
                      your own notes.
                    </p>
                  ))}
              </>
            )}
            <div className="version-review-actions">
              <button
                className="b"
                disabled={!preview && !notes.trim()}
                onClick={() => {
                  review(!preview);
                  if (preview) {
                    heading.current?.focus({ preventScroll: true });
                    heading.current?.scrollIntoView?.({ block: "start" });
                  }
                }}
              >
                {preview ? "Edit notes" : "Preview update"}
              </button>
              <details>
                <summary>Check the file</summary>
                <p>
                  {shop.name} · {shop.version}
                </p>
                <code>{shop.digest}</code>
              </details>
            </div>
            <h2>Who gets {shop.version} first</h2>
            {trial.state === "none" && (
              <div className="seg" role="group" aria-label="Who gets it first">
                <button aria-pressed={!everyone} onClick={() => select(false)}>
                  10 installations
                </button>
                <button aria-pressed={everyone} onClick={() => select(true)}>
                  Everyone
                </button>
              </div>
            )}
            {sendAll ? (
              <p>This makes the update available to everyone on Linux.</p>
            ) : blocked ? (
              <p role="status">
                {assessment?.reason ||
                  "The website hasn’t confirmed this version for a limited release. Refresh Versions to check again."}
              </p>
            ) : (
              <>
                <p>
                  Stop after a failed launch. Everyone else keeps the stable
                  version.
                </p>
                <label className="row trial-compatibility">
                  <input
                    type="checkbox"
                    checked={compatible}
                    onChange={(e) => attest(e.target.checked)}
                  />
                  The stable app can still read data saved by this version.
                </label>
              </>
            )}
            <div className="holdr">
              <Hold
                key={String(sendAll) + notes + String(compatible)}
                disabled={
                  sending ||
                  blocked ||
                  !notes.trim() ||
                  (!sendAll && !compatible)
                }
                label={
                  sendAll
                    ? "send to everyone"
                    : repair
                      ? "send the fix"
                      : "send to the first 10"
                }
                confirm={() =>
                  action.mutate(sendAll ? "everyone" : "first_ten")
                }
              />
            </div>
          </section>
        )}
      {action.error && <p role="alert">{action.error.message}</p>}
      {action.data && <p role="status">{action.data.message}</p>}
    </>
  );
}
