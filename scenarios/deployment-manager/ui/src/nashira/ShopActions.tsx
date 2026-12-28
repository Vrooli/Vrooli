import { useEffect, useRef } from "react";
import { Hold } from "./Hold";
import { reviewStage, type Shop } from "./shops";
import { labels, type ShopAction } from "./useShopAction";

interface ActionProps {
  action: ShopAction;
  shop: Shop;
}

export function OperationReceipt({
  action,
  shop,
  websiteSettings,
}: ActionProps & { websiteSettings?: () => void }) {
  const feedback = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    // A confirmed operation can remove its own button far below the
    // receipt. Keep the result reachable for keyboard and touch users.
    const result = feedback.current;
    if (!result) return;
    result.focus({ preventScroll: true });
    result.scrollIntoView?.({ block: "center" });
  }, [action.data, action.error]);

  return (
    <>
      {action.isPending && (
        <p role="status" className="operation-receipt">
          Waiting for {shop.name} to confirm ·{" "}
          {labels[action.variables] ?? action.variables}…
        </p>
      )}
      {action.error && (
        <p
          className="operation-receipt"
          ref={feedback}
          tabIndex={-1}
          role="alert"
        >
          {action.error.message}
        </p>
      )}
      {action.data && (
        <p
          className="operation-receipt"
          ref={feedback}
          tabIndex={-1}
          role={
            ["not_sure", "refused"].includes(action.data.state)
              ? "alert"
              : "status"
          }
        >
          {action.data.message} · {new Date(action.data.at).toLocaleString()}
          {websiteSettings &&
            action.variables === "status" &&
            action.data.state === "refused" && (
              <button className="b txt" onClick={websiteSettings}>
                Website settings
              </button>
            )}
        </p>
      )}
    </>
  );
}

export function HeldActions({
  action,
  shop,
  name,
  viaVersions,
}: ActionProps & { name: string; viaVersions: boolean }) {
  const decision = reviewStage(shop);
  return (
    <>
      {shop.actions
        .filter(
          (v) =>
            [
              "submit",
              "open",
              "halt",
              "withdraw",
              "restore",
              "pack",
              "put",
            ].includes(v) &&
            !(shop.private_installer && v === "pack") &&
            decision !== v &&
            !(viaVersions && v === "open" && shop.state === "ready"),
        )
        .map((v) => (
          <div
            key={JSON.stringify([
              v,
              shop.version,
              shop.digest,
              shop.approval_id,
              shop.release_id,
              shop.platform,
            ])}
            className="holdr"
          >
            <Hold
              disabled={
                action.isPending ||
                (v !== "pack" && (!shop.version || !shop.digest))
              }
              label={labels[v] ?? v}
              confirm={() => action.mutate(v)}
            />
            <small>
              {v === "pack"
                ? `Prepare a private build for ${shop.name}.`
                : !shop.version || !shop.digest
                  ? "A verified build is required."
                  : v === "open"
                    ? `Publish ${name} ${shop.version} on ${shop.name}.`
                    : name + " · " + shop.version}
            </small>
          </div>
        ))}
    </>
  );
}
