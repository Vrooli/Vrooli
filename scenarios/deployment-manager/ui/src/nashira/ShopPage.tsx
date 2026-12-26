import { DeviceChecks } from "./DeviceCheck";
import { trialOptions, stopDetail, automaticStop } from "./trial";
import { ReviewDecision } from "./ReviewDecision";
import { BuildShop } from "./BuildShop";
import { useEffect, useRef } from "react";
import { AppIcon } from "./BusinessScope";
import { PlayProgress } from "./OpeningDays";
import { Message, type Question } from "./Message";
import { useMutation, useQueryClient, useQuery } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";
import { closeup } from "./illustration";
import { useShopperWalk } from "./useShopperWalk";
import { ShopperWalk } from "./ShopperWalk";
import { usePackageReport } from "./usePackageReport";
import { StorePackage } from "./StorePackage";
import { Hold } from "./Hold";
import { reviewStage, request, status, type Receipt, type Shop } from "./shops";
import type { DeploymentProfile } from "../api/profiles";

const labels: Record<string, string> = {
  check: "Check requirements",
  status: "Check status",
  observe: "Check the public copy",
  submit: "send for review",
  halt: "pause updates",
  open: "open",
  withdraw: "close",
  restore: "restore",
  pack: "prepare files",
  put: "upload privately",
  report: "Get report",
};

export function ChromeInstall({
  shop,
}: {
  shop: Pick<Shop, "id" | "state" | "chrome_item" | "version">;
}) {
  const item = shop.chrome_item;
  if (
    shop.id !== "chrome" ||
    !["open", "listed"].includes(shop.state) ||
    !item ||
    !/^[a-p]{32}$/.test(item)
  )
    return null;
  return (
    <div className="install-check">
      <p>
        Use a fresh Chrome profile. Install from the store, then open Manage
        extensions and check the ID and version.
      </p>
      <p>
        Version <b>{shop.version}</b> · <code>{item}</code>
      </p>
      <a
        href={"https://chromewebstore.google.com/detail/" + item}
        target="_blank"
        rel="noopener noreferrer"
      >
        Open Chrome Web Store ↗
      </a>
      <small>
        Checking the public copy only verifies the listing. Installation stays
        unverified until there’s independent evidence.
      </small>
    </div>
  );
}

export function ShopPage({
  shop,
  profile,
  name,
  back,
  listing,
  office,
  preparing,
  prepare,
  trialSource,
  versions,
  storePage,
}: {
  shop: Shop;
  profile: DeploymentProfile;
  name: string;
  back: () => void;
  listing: (section?: string) => void;
  office: (paper?: string) => void;
  preparing: boolean;
  prepare: () => void;
  trialSource?: string;
  versions?: () => void;
  storePage?: () => void;
}) {
  const queryClient = useQueryClient();
  const trial = useQuery({
    ...trialOptions(profile.scenario, profile.id, trialSource ?? "linux"),
    enabled: !!trialSource,
  });
  const update =
    trialSource && !trial.isError && trial.data?.state === "stopped"
      ? trial.data
      : undefined;
  const state = status(shop.state);
  const decision = reviewStage(shop);
  const visit = useShopperWalk({ app: profile.scenario, shop });
  const stopped = visit.stopped;
  const stableReport =
    stopped?.decision?.reason ||
    (update?.stable_version &&
      "The website lists " + update.stable_version + " as stable.");
  const test = shop.opening?.play;
  const refusals = useQuery({
    queryKey: ["inbox", "refusals", profile.scenario, shop.name],
    queryFn: () =>
      request<Question[]>(
        "business/people?" +
          new URLSearchParams({
            app: profile.scenario,
            refusals_for: shop.name,
          }).toString(),
      ),
    retry: false,
    refetchInterval: 45000,
  });
  const outstanding = refusals.data ?? [];
  const build =
    shop.id === "ios" &&
    shop.version &&
    shop.digest &&
    /^sha256:[0-9a-f]{64}$/.test(shop.digest)
      ? { version: shop.version, digest: shop.digest }
      : undefined;
  const check =
    build && !refusals.error && outstanding.length === 1
      ? outstanding[0]?.sign_in
      : undefined;
  const checked =
    check && check.digest === build?.digest && check.version === build.version
      ? check
      : undefined;
  const { query: desktopBuild } = usePackageReport(
    profile.scenario,
    shop.id === "win" ? "win" : "mac",
    shop.version,
    shop.id === "mac" || shop.id === "win",
  );
  const packaged = shop.id === "mac" || shop.id === "win";
  const archive =
    packaged &&
    !desktopBuild.isError &&
    desktopBuild.data?.status === "local_only" &&
    desktopBuild.data.app === profile.scenario &&
    desktopBuild.data.shop === shop.id &&
    (!shop.version || desktopBuild.data.version === shop.version)
      ? desktopBuild.data
      : undefined;
  const rejection =
    shop.id === "mac" &&
    !desktopBuild.isError &&
    desktopBuild.data?.status === "gatekeeper_refused"
      ? desktopBuild.data
      : undefined;
  const report =
    stableReport ||
    (rejection &&
      "Gatekeeper refused the local build of " + rejection.version + ".") ||
    (checked &&
      "Manual sign-in confirmed · " +
        new Date(checked.recorded_at).toLocaleString(undefined, {
          month: "short",
          day: "numeric",
          hour: "numeric",
          minute: "2-digit",
        }));
  const published = ["open", "listed", "partly_open"].includes(shop.state);
  const install = shop.parts.find(
    (part) => part.shop_action === "verify-install",
  );
  const preparation = shop.parts.filter((part) => part !== install);
  const action = useMutation({
    mutationFn: (verb: string) =>
      request<Receipt>("shops/" + encodeURIComponent(shop.id) + "/" + verb, {
        key: crypto.randomUUID(),
        app: profile.scenario,
        platform: shop.platform ?? "linux",
        profile: profile.id,
        version: shop.version,
        digest: shop.digest,
        approval_id: ["halt", "withdraw", "restore"].includes(verb)
          ? shop.release_id || shop.approval_id
          : shop.approval_id,
        note:
          (labels[verb] ?? verb) +
          " " +
          profile.scenario +
          " " +
          (shop.version ?? "") +
          " on " +
          shop.name,
      }),
    retry: false,
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: ["shops", profile.scenario] }),
  });
  const feedback = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    // A confirmed operation can remove its own button far below the
    // receipt. Keep the result reachable for keyboard and touch users.
    const result = feedback.current;
    if (!result) return;
    result.focus({ preventScroll: true });
    result.scrollIntoView?.({ block: "center" });
  }, [action.data, action.error]);

  const canPlan = shop.state === "none" && !stopped && !outstanding.length;
  const building =
    !rejection &&
    ((canPlan && preparing) ||
      (shop.state === "working" && !stopped && !outstanding.length));
  const responseLink = outstanding.length > 0 && (
    <button
      className={checked ? "b" : "refusal-link"}
      onClick={() => {
        const heading = document.getElementById("shop-refusals");
        heading?.focus({ preventScroll: true });
        heading?.scrollIntoView({ block: "start" });
      }}
    >
      {outstanding.length === 1
        ? checked
          ? "Review reply"
          : "Read store refusal"
        : String(outstanding.length) + " store refusals"}{" "}
      ↓
    </button>
  );
  const checks = shop.actions
    .filter((v) => ["check", "status", "observe", "report"].includes(v))
    .map((v) => (
      <button
        className="b"
        key={v}
        disabled={action.isPending}
        onClick={() => action.mutate(v)}
      >
        {labels[v]}
      </button>
    ));
  return (
    <>
      {building ? (
        <BuildShop
          app={profile.scenario}
          shop={shop}
          name={name}
          back={back}
          listing={listing}
          office={office}
        />
      ) : (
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
                    apps: [profile.scenario],
                  }),
                }}
              />
              <div className="ft">
                <p className="who">
                  <AppIcon id={profile.scenario} />
                  <span>
                    {name} {shop.version}
                  </span>
                </p>
                <h1 data-testid="shop-heading">{shop.name}</h1>
                <p>
                  {outstanding.length > 0 &&
                    shop.state !== "refused" &&
                    !stopped &&
                    "Last shop status · "}
                  {decision === "open"
                    ? "Google approved this version. You decide when it opens."
                    : decision === "submit"
                      ? "The ZIP is private. Google hasn’t reviewed it yet."
                      : stopped && shop.state === "stuck"
                        ? "The shopper turned back"
                        : shop.state === "none" && test?.pending && test.day > 0
                          ? "No public copy yet"
                          : state.label}
                </p>
                {test?.pending && !published && (
                  <button
                    className="test-link"
                    onClick={() => {
                      const panel = document.getElementById("closed-test");
                      panel?.focus({ preventScroll: true });
                      panel?.scrollIntoView({ block: "start" });
                    }}
                  >
                    {test.day
                      ? `Closed test · Day ${test.day} of ${test.duration}`
                      : `Closed test · ${test.minimum} people for ${test.duration} days`}{" "}
                    ↓
                  </button>
                )}
                {!checked && responseLink}
                <div className="acts">
                  {state.label !== "Not sure" &&
                    !["listed", "partly_open"].includes(shop.state) && (
                      <span
                        aria-hidden="true"
                        className={
                          "plate " + (state.pose === "open" ? "on" : "")
                        }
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
                      onClick={() => {
                        const panel =
                          document.getElementById("desktop-package");
                        panel?.focus({ preventScroll: true });
                        panel?.scrollIntoView({ block: "center" });
                      }}
                    >
                      See what to fix
                    </button>
                  )}
                  {stopped ? (
                    <button
                      className="b"
                      aria-haspopup="dialog"
                      onClick={() => visit.inspect(stopped.id)}
                    >
                      See what happened
                    </button>
                  ) : (
                    !checked && !rejection && checks
                  )}
                </div>
              </div>
            </div>
          </div>
          {report && (
            <div className="walk-report">
              <svg
                viewBox="0 0 38 64"
                width="38"
                height="64"
                aria-hidden="true"
              >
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
      )}
      <ShopperWalk
        key={[profile.scenario, shop.id, shop.version, shop.digest].join(":")}
        visit={visit}
      />
      <section className="under">
        {trialSource && versions && (update || shop.state === "ready") && (
          <section className="business" aria-label="Website updates">
            <h2>
              {update
                ? update.version +
                  (automaticStop(update) ? " stopped itself" : " was stopped")
                : "Choose who gets the update"}
            </h2>
            {update && (
              <p>
                {stopDetail(update)}{" "}
                {update.stable_version &&
                  "Stable version · " + update.stable_version}
              </p>
            )}
            {trial.isError && <p>Couldn’t check the current trial.</p>}
            <button className="b" onClick={versions}>
              Review versions
            </button>
          </section>
        )}
        {refusals.error && (
          <p role="status">
            Couldn’t check for store refusals.{" "}
            <button className="b" onClick={() => void refusals.refetch()}>
              Try again
            </button>
          </p>
        )}
        {outstanding.length > 0 && (
          <section className="business" aria-labelledby="shop-refusals">
            <h2 id="shop-refusals" tabIndex={-1}>
              What the reviewer said
            </h2>
            {checked && !stopped && <div className="row">{checks}</div>}
            {outstanding.map((item) => (
              <Message
                key={String(item.id) + "-" + String(item.revision)}
                item={item}
                build={build}
                name={name}
              />
            ))}
          </section>
        )}
        {(stopped || building) && checks.length > 0 && (
          <div className="acts walk-checks">{checks}</div>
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
            role="status"
          >
            {action.data.message} · {new Date(action.data.at).toLocaleString()}
          </p>
        )}
        <ReviewDecision
          name={name}
          shop={shop}
          busy={action.isPending || profile.id !== shop.profile}
          confirm={(verb) => action.mutate(verb)}
        />
        {shop.store_page && storePage && (
          <button className="b" onClick={storePage}>
            Prepare Google Play page
          </button>
        )}
        {shop.opening?.play && (
          <PlayProgress app={profile.scenario} test={shop.opening.play} />
        )}
        {shop.opening && !published && !building && !decision && (
          <p className="mut">
            Estimated opening · {shop.opening.date} ·{" "}
            {shop.opening.steps.map((s) => s.name).join(" → ")}
          </p>
        )}
        {install && published && (
          <div className="line">
            <h2>{install.what}</h2>
            <ChromeInstall shop={shop} />
          </div>
        )}
        {!building && (
          <>
            {canPlan && (
              <button className="b" onClick={prepare}>
                See the opening checklist
              </button>
            )}{" "}
            <h2>
              {preparation.length
                ? published
                  ? "Before the next update"
                  : "What’s left"
                : "How this shop works"}
            </h2>
            {preparation.length > 0 && (
              <ol className="line">
                {preparation.map((part, i) => (
                  <li
                    key={`${part.what}-${i}`}
                    className={i === 0 ? "now" : ""}
                  >
                    <b>{part.what}</b>
                    <small>
                      {part.who}
                      {part.minutes > 0 ? ` · ${part.minutes} min` : ""}{" "}
                      {part.waits_for}
                    </small>
                  </li>
                ))}
              </ol>
            )}
          </>
        )}
        {rejection && !stopped && <div className="row">{checks}</div>}
        {(shop.id === "win" || shop.id === "mac") && (
          <StorePackage
            key={JSON.stringify([profile.scenario, shop.id, shop.version])}
            app={profile.scenario}
            shop={shop.id}
            version={shop.version}
          />
        )}
        <DeviceChecks
          app={profile.scenario}
          profile={profile.id}
          shop={shop.id}
          version={packaged ? archive?.version : shop.version}
          digest={packaged ? archive?.sha256 : shop.digest}
        />
        <dl className="terms">
          {[
            ["Who checks it", shop.reviewer],
            ["Review time", shop.review_time],
            ["Fees", shop.fee],
            ["Your part", shop.human_jobs?.join(". ")],
            ["Rollout", shop.small_start],
            ["Stop", shop.stop],
            ["Go back", shop.back],
          ]
            .filter(([, value]) => value)
            .map(([term, value]) => (
              <div key={term}>
                <dt>{term}</dt>
                <dd>{value}</dd>
              </div>
            ))}
        </dl>
        <button className="b" onClick={() => listing()}>
          Edit listing
        </button>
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
              decision !== v &&
              !(
                trialSource &&
                versions &&
                v === "open" &&
                shop.state === "ready"
              ),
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
      </section>
    </>
  );
}
