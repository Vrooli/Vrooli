import { CheckCircle2, Clock, FileArchive } from "lucide-react";
import { Hold } from "./Hold";
import { reviewStage, type Shop } from "./shops";

export function ReviewDecision({
  name,
  shop,
  busy,
  confirm,
}: {
  name: string;
  shop: Pick<
    Shop,
    | "id"
    | "actions"
    | "state"
    | "parts"
    | "digest"
    | "profile"
    | "version"
    | "approval_id"
    | "review_time"
  >;
  busy: boolean;
  confirm: (verb: string) => void;
}) {
  const stage = reviewStage(shop);
  if (!stage) return null;
  const sent = stage !== "submit";
  const approved = stage === "open" || stage === "waiting";
  const missing = shop.parts.length;
  const canIdentify = Boolean(
    shop.approval_id && shop.version && shop.digest && shop.profile,
  );
  const verb = stage === "submit" || stage === "open" ? stage : undefined;
  return (
    <section className="store-review" aria-labelledby="review-title">
      <h2 id="review-title">
        {
          {
            submit: "Send to Google for review",
            review: "With Google for review",
            open: "Open in the Chrome Web Store",
            waiting: "Waiting for the public listing",
          }[stage]
        }
      </h2>
      <div className="review-steps">
        <div>
          <FileArchive size={20} />
          <span>
            <b>
              {name} {shop.version}
            </b>
            <small>Private ZIP uploaded</small>
          </span>
        </div>
        <div>
          {approved ? <CheckCircle2 size={20} /> : <Clock size={20} />}
          <span>
            <b>
              {approved
                ? "Approved by Google"
                : sent
                  ? "Review requested"
                  : "Google reviews it"}
            </b>
            <small>{approved ? "Staged release" : shop.review_time}</small>
          </span>
        </div>
        <div>
          <Clock size={20} />
          <span>
            <b>
              {stage === "waiting" ? "Publication requested" : "Still private"}
            </b>
            <small>
              {stage === "waiting"
                ? "Check the public copy to confirm."
                : "Opening needs a separate decision."}
            </small>
          </span>
        </div>
      </div>
      {verb && (
        <div className="holdr">
          <Hold
            key={JSON.stringify([
              verb,
              shop.profile,
              shop.approval_id,
              shop.digest,
              shop.version,
            ])}
            label={verb === "submit" ? "send for review" : "open"}
            disabled={busy || !canIdentify || missing > 0}
            confirm={() => confirm(verb)}
          />
          <small>
            {!canIdentify
              ? "Refresh to check the upload receipt."
              : missing
                ? "Finish the remaining checks below."
                : verb === "open"
                  ? "This requests publication of the approved version."
                  : "Google can review this version. It stays private."}
          </small>
        </div>
      )}
    </section>
  );
}
