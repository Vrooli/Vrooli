import type { ReactNode } from "react";
import { ArrowLeft } from "lucide-react";
import { AppIcon } from "./BusinessScope";
import { closeup } from "./illustration";
import { reviewSignal, stages, type StoreReview } from "./storeReview";
import { reviewStage, status, type Shop } from "./shops";

interface Props {
  shop: Shop;
  app: string;
  name: string;
  back: () => void;
  manual?: StoreReview;
  report?: string;
  refusalCount: number;
  checked: boolean;
  rejection: boolean;
  installer: boolean;
  inspect?: () => void;
  jumpTo: (id: string, block?: ScrollLogicalPosition) => void;
  children: ReactNode;
}

export function ShopHeader({
  shop,
  app,
  name,
  back,
  manual,
  report,
  refusalCount,
  checked,
  rejection,
  installer,
  inspect,
  jumpTo,
  children,
}: Props) {
  const reported = manual?.latest;
  const state = (manual && reviewSignal(shop)) ?? status(shop.state);
  const decision = reviewStage(shop);
  const test = shop.opening?.play;
  const published = ["open", "listed", "partly_open"].includes(shop.state);
  const responseLink = refusalCount > 0 && (
    <button
      className={checked ? "b" : "refusal-link"}
      onClick={() => jumpTo("shop-refusals")}
    >
      {refusalCount === 1
        ? checked
          ? "Review reply"
          : "Read store refusal"
        : String(refusalCount) + " store refusals"}{" "}
      ↓
    </button>
  );

  return (
    <section className="sky front">
      <div className="fw1">
        <button className="back" onClick={back}>
          <ArrowLeft size={20} />
          The street
        </button>
        <div className="fcols">
          <div
            dangerouslySetInnerHTML={{
              __html: closeup(shop, {
                pose: state.pose,
                apps: [app],
              }),
            }}
          />
          <div className="ft">
            <p className="who">
              <AppIcon id={app} />
              <span>
                {name} {shop.version || reported?.version}
              </span>
            </p>
            <h1 data-testid="shop-heading">{shop.name}</h1>
            <p>
              {refusalCount > 0 &&
                shop.state !== "refused" &&
                !inspect &&
                "Last shop status · "}
              {reported && shop.state === "none"
                ? "Manual report · " + stages[reported.stage]
                : decision === "open"
                  ? "Google approved this version. You decide when it opens."
                  : decision === "submit"
                    ? "The ZIP is private. Google hasn’t reviewed it yet."
                    : inspect && shop.state === "stuck"
                      ? "The shopper turned back"
                      : shop.state === "none" && test?.pending && test.day > 0
                        ? "No public copy yet"
                        : installer && shop.state === "none"
                          ? "No public copy checked yet"
                          : state.label}
            </p>
            {test?.pending && !published && (
              <button
                className="test-link"
                onClick={() => jumpTo("closed-test")}
              >
                {test.day
                  ? `Closed test · Day ${test.day} of ${test.duration}`
                  : `Closed test · ${test.minimum} people for ${test.duration} days`}{" "}
                ↓
              </button>
            )}
            {!checked && responseLink}
            <div className="acts">
              {manual && (
                <button className="b" onClick={() => jumpTo("store-title")}>
                  {reported ? "Review status" : "Track store review"} ↓
                </button>
              )}
              {!reported &&
                !manual?.unavailable &&
                state.label !== "Not sure" &&
                !["listed", "partly_open"].includes(shop.state) && (
                  <span
                    aria-hidden="true"
                    className={"plate " + (state.pose === "open" ? "on" : "")}
                  >
                    <b>
                      <i>CLOSED</i>
                      <i>OPEN</i>
                    </b>
                  </span>
                )}
              {checked && responseLink}
              {rejection && (
                <button
                  className="b"
                  onClick={() => jumpTo("desktop-package", "center")}
                >
                  See what to fix
                </button>
              )}
              {inspect ? (
                <button className="b" aria-haspopup="dialog" onClick={inspect}>
                  See what happened
                </button>
              ) : (
                !checked && !rejection && children
              )}
            </div>
          </div>
        </div>
      </div>
      {report && (
        <div className="walk-report">
          <svg viewBox="0 0 38 64" width="38" height="64" aria-hidden="true">
            <path fill="#151943" d="M15 40h12v23H16v-3h7V49h-4v9H9v-3h6z" />
            <circle cx="20" cy="17" r="9" fill="#c77946" />
            <path
              fill="#151943"
              d="M7 12h26v4H7zm6-2 2-7h11l2 7zm-2 7h16v4H13z"
            />
            <path fill="#f49b35" d="M13 8h15v4H13z" />
            <path fill="#b97428" d="M10 25h19l5 24H8z" />
            <path fill="#edb44f" d="M10 24h19l-9 13z" />
            <path
              fill="white"
              stroke="#151943"
              d="M2 32h10v14H2zM4 36h6m-6 4h5"
            />
          </svg>
          <p>{report}</p>
        </div>
      )}
      <div className="pave" />
    </section>
  );
}
