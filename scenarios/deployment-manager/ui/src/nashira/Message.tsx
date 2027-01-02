import { SupportCheck, RepairEvidence, type SupportWalk } from "./SupportCheck";
import { appIcon } from "./icons";
import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Copy, Check, Ellipsis, Star } from "lucide-react";
import { request } from "./shops";
import "./money.css";

type Build = { version: string; digest: string };
export type Question = {
  sign_in?: Build & { recorded_at: string };
  repair_walk_id?: string;
  repair?: SupportWalk;
  id: number;
  revision: number;
  key: string;
  app: string;
  shop: string;
  kind: string;
  reviewer?: string;
  wish?: string;
  stars?: number;
  body: string;
  due: string;
  notice?: "queued" | "retrying" | "handed_off" | "suppressed";
  draft: string;
  answered: boolean;
};
export function Message({
  item,
  name,
  shopId,
  build,
}: {
  item: Question;
  name: string;
  shopId?: string;
  build?: Build;
}) {
  const client = useQueryClient();
  const [wish, setWish] = useState(item.wish ?? "");
  const [draft, edit] = useState(item.draft);
  const [more, showMore] = useState(false);
  const [copy, setCopy] = useState("");
  const { repair, repair_walk_id: linkedId = "", ...message } = item;
  const [walkId, link] = useState(linkedId);
  const canLink =
    !item.answered &&
    (item.kind === "Review" || item.kind === "Request") &&
    /^(linux|(?:your )?website)$/i.test(item.shop.trim());
  const changedLink = canLink && walkId !== linkedId;
  const save = useMutation({
    mutationFn: (decision: boolean | "sign-in") =>
      request(
        "business/people",
        {
          ...message,
          ...(changedLink ? { link_walk_id: walkId } : {}),
          draft,
          answered: decision === true,
          ...(decision === "sign-in" ? { confirm_sign_in: build } : {}),
          ...(wish !== (item.wish ?? "") ? { wish } : {}),
        },
        "PUT",
      ),
    onSuccess: () => client.invalidateQueries({ queryKey: ["inbox"] }),
  });
  return (
    <article className={"voice" + (item.answered ? " sent" : "")}>
      <header>
        <img
          width={32}
          height={32}
          src={appIcon(item.app)}
          alt={item.reviewer ? name : ""}
          onError={(e) => {
            e.currentTarget.hidden = true;
          }}
        />
        <b>{item.reviewer || item.kind + " · " + name}</b>
        {item.stars && (
          <span
            className="stars"
            role="img"
            aria-label={String(item.stars) + " out of 5 stars"}
          >
            {[1, 2, 3, 4, 5].map((n) => (
              <Star
                key={n}
                size={15}
                aria-hidden="true"
                strokeWidth={0}
                className={n <= Number(item.stars) ? "on" : ""}
              />
            ))}
          </span>
        )}
        <small>{item.shop}</small>
      </header>
      <p>{item.body}</p>
      {repair && <RepairEvidence walk={repair} />}
      {linkedId && !repair && (
        <details className="repair-evidence">
          <summary>Linked check unavailable</summary>
          <div>Original check <code>{linkedId}</code></div>
        </details>
      )}
      {item.sign_in && (
        <p>
          Manual sign-in confirmed for {item.sign_in.version} ·{" "}
          <time dateTime={item.sign_in.recorded_at}>
            {new Date(item.sign_in.recorded_at).toLocaleString()}
          </time>
        </p>
      )}
      {!item.answered && item.kind === "Store refusal" && (
        <aside>
          {shopId && (
            <a
              className="b"
              href={
                "?" +
                new URLSearchParams({
                  page: "street",
                  app: item.app,
                  shop: shopId,
                }).toString()
              }
            >
              Open {item.shop} refusal
            </a>
          )}
          {build && (
            <details key={build.digest}>
              <summary>Check reviewer sign-in</summary>
              <p>
                Open the submitted build on a clean device. Use the reviewer
                account from App Store Connect and check that you can reach the
                app. Keep passwords out of the reply.
              </p>
              <p>
                Version {build.version} · <code>{build.digest}</code>
              </p>
              <button
                className="b"
                disabled={save.isPending || !draft.trim()}
                onClick={() => save.mutate("sign-in")}
              >
                I signed in on {build.version}
              </button>
              <p>
                This records your check and saves your draft. Nothing is sent to
                Apple.
              </p>
            </details>
          )}
          <b>Before asking for another review</b>
          <p>
            Check the submitted build against the reviewer’s steps. Save the
            corrected listing or build and repeat the shopper check before
            resubmitting.
          </p>
          <a
            className="b"
            href={
              "?" +
              new URLSearchParams({ page: "listing", app: item.app }).toString()
            }
          >
            Review listing
          </a>
          <a
            className="b"
            href={
              "?" +
              new URLSearchParams({
                page: "versions",
                app: item.app,
              }).toString()
            }
          >
            Check versions
          </a>
        </aside>
      )}
      {!item.answered && item.due && (
        <b className="deadline">
          Due{" "}
          <time dateTime={item.due}>
            {new Date(item.due).toLocaleString(undefined, {
              dateStyle: "medium",
              timeStyle: "short",
            })}
          </time>
        </b>
      )}
      {!item.answered && item.notice && (
        <small className="mut">
          {item.notice === "handed_off"
            ? "Alert passed to Events. Phone delivery is unconfirmed."
            : item.notice === "retrying"
              ? "Checking alert handoff. Failed attempts retry automatically."
              : "Deadline alert queued."}
        </small>
      )}
      {item.answered ? (
        <>
          <p>{item.draft}</p>
          <p className="ansd">
            <Check size={18} />
            Marked answered
          </p>
        </>
      ) : (
        <>
          <textarea
            rows={2}
            aria-label={"Your answer to " + item.key}
            value={draft}
            maxLength={4096}
            onChange={(e) => {
              edit(e.target.value);
              setCopy("");
            }}
          />
          <div className="reply-actions">
            {" "}
            <button
              className="b pri"
              disabled={!draft.trim()}
              onClick={async () => {
                try {
                  await navigator.clipboard.writeText(draft);
                  setCopy(
                    "Copied. Paste your reply in " +
                      item.shop +
                      " and send it there.",
                  );
                  showMore(true);
                } catch {
                  setCopy("Select your answer to copy it manually.");
                }
              }}
            >
              <Copy size={16} />
              Copy reply
            </button>
            <button
              className="b"
              aria-label="Reply options"
              aria-expanded={more}
              onClick={() => showMore(!more)}
            >
              <Ellipsis size={20} />
            </button>
          </div>
          {more && (
            <>
              <label className="wish-label">
                Requested change (optional)
                <input
                  value={wish}
                  onChange={(e) => setWish(e.target.value)}
                  maxLength={100}
                />
              </label>
              {canLink && (
                <SupportCheck
                  app={item.app}
                  shop={item.shop}
                  linked={repair}
                  value={walkId}
                  onChange={link}
                />
              )}
              <div className="row">
                <button
                  className="b"
                  disabled={
                    !draft.trim() ||
                    save.isPending ||
                    (!changedLink &&
                      draft === item.draft &&
                      wish === (item.wish ?? ""))
                  }
                  onClick={() => save.mutate(false)}
                >
                  Save draft
                </button>
                <button
                  className="b"
                  disabled={save.isPending || !draft.trim()}
                  onClick={() => save.mutate(true)}
                >
                  Mark answered
                </button>
              </div>
            </>
          )}
          {copy && <p role="status">{copy}</p>}
          {save.error && <p role="alert">{save.error.message}</p>}
        </>
      )}
    </article>
  );
}
