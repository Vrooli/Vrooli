import { ShopHeader } from "./ShopHeader";
import { OperationReceipt, HeldActions } from "./ShopActions";
import { useShopAction, labels } from "./useShopAction";
import { DeviceChecks } from "./DeviceCheck";
import { AssistantInstall, ChromeInstall } from "./ShopInstallation";
import { trialOptions, stopDetail, automaticStop } from "./trial";
import { ReviewDecision } from "./ReviewDecision";
import { DesktopInstaller } from "./DesktopInstaller";
import { BuildShop } from "./BuildShop";
import { PlayProgress } from "./OpeningDays";
import { Message, type Question } from "./Message";
import { useQuery } from "@tanstack/react-query";
import { useShopperWalk } from "./useShopperWalk";
import { ShopperWalk } from "./ShopperWalk";
import { usePackageReport } from "./usePackageReport";
import { StoreReviewPanel } from "./StoreReviewPanel";
import { StorePackage } from "./StorePackage";
import { reviewStage, request, type Shop } from "./shops";
import type { DeploymentProfile } from "../api/profiles";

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
  const trial = useQuery({
    ...trialOptions(profile.scenario, profile.id, trialSource ?? "linux"),
    enabled: !!trialSource,
  });
  const update =
    trialSource && !trial.isError && trial.data?.state === "stopped"
      ? trial.data
      : undefined;
  const manual = shop.profile === profile.id ? shop.store_review : undefined;
  const reported = manual?.latest;
  const decision = reviewStage(shop);
  const visit = useShopperWalk({ app: profile.scenario, shop });
  const stopped = visit.stopped;
  const stableReport =
    stopped?.decision?.reason ||
    (update?.stable_version &&
      "The website lists " + update.stable_version + " as stable.");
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
    shop.id !== "ios"
      ? undefined
      : shop.version && shop.digest && /^sha256:[0-9a-f]{64}$/.test(shop.digest)
        ? { version: shop.version, digest: shop.digest }
        : reported?.stage === "changes_requested" &&
            reported.reason === "access" &&
            outstanding.length === 1 &&
            !shop.version &&
            !shop.digest
          ? { version: reported.version, digest: "sha256:" + reported.digest }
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
  const preparation = shop.parts.filter(
    (part) => part !== install && part.shop_action !== "verify-assistant",
  );
  const deviceBuild =
    reported?.stage === "released"
      ? reported
      : packaged
        ? archive && { version: archive.version, digest: archive.sha256 }
        : (reported ?? { version: shop.version, digest: shop.digest });
  const action = useShopAction(shop, profile);
  const canPlan = shop.state === "none" && !stopped && !outstanding.length;
  const building =
    !rejection &&
    ((canPlan && preparing) ||
      (shop.state === "working" && !stopped && !outstanding.length));
  function jumpTo(id: string, block: ScrollLogicalPosition = "start") {
    const panel = document.getElementById(id);
    if (panel instanceof HTMLDetailsElement) panel.open = true;
    panel?.focus({ preventScroll: true });
    panel?.scrollIntoView?.({ block });
  }
  const installer = shop.private_installer && profile.tiers.includes(2) && (
    <DesktopInstaller
      key={JSON.stringify([
        profile.scenario,
        profile.id,
        shop.id,
        shop.platform,
      ])}
      platform={shop.platform}
      app={profile.scenario}
      profile={profile.id}
      shop={shop.id}
      candidate={shop.desktop_candidate}
      canBuild={shop.actions.includes("pack")}
      icon={() => listing("brand")}
    />
  );
  const walk = !visit.assistant && (
    <ShopperWalk
      key={[profile.scenario, shop.id, shop.version, shop.digest].join(":")}
      visit={visit}
    />
  );
  // A failed step needs to stay beside the shopper’s warning on phones.
  // Reorder keyed panels without resetting a private build in progress.
  const privateBuild = !building && installer;
  const panels =
    stopped || shop.state === "stuck"
      ? [walk, privateBuild]
      : [privateBuild, walk];
  const checks = shop.actions
    .filter((v) => ["check", "status", "observe", "report"].includes(v))
    .map((v) => (
      <button
        className="b"
        key={v}
        disabled={action.isPending}
        onClick={() => action.mutate(v)}
      >
        {action.isPending && action.variables === v ? "Checking…" : labels[v]}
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
        >
          {installer}
        </BuildShop>
      ) : (
        <ShopHeader
          shop={shop}
          app={profile.scenario}
          name={name}
          back={back}
          manual={manual}
          report={report}
          refusalCount={outstanding.length}
          checked={!!checked}
          rejection={!!rejection}
          installer={!!installer}
          inspect={stopped && (() => visit.inspect(stopped.id))}
          jumpTo={jumpTo}
        >
          {checks}
        </ShopHeader>
      )}
      {panels}
      <section className="under">
        {visit.assistant && <AssistantInstall shop={shop} profile={profile} />}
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
        <OperationReceipt
          action={action}
          shop={shop}
          websiteSettings={
            installer ? () => jumpTo("desktop-website") : undefined
          }
        />
        <ReviewDecision
          name={name}
          shop={shop}
          busy={action.isPending || profile.id !== shop.profile}
          confirm={(verb) => action.mutate(verb)}
        />
        {manual && (
          <StoreReviewPanel
            key={JSON.stringify([profile.scenario, profile.id, shop.id])}
            scope={{
              app: profile.scenario,
              profile: profile.id,
              shop: shop.id,
            }}
            review={manual}
            archive={archive}
            onCheck={() => jumpTo("device-checks")}
            onPackage={() => jumpTo("desktop-package")}
          />
        )}
        {shop.store_page && storePage && (
          <button className="b" onClick={storePage}>
            Prepare Google Play page
          </button>
        )}
        {shop.opening?.play && (
          <PlayProgress app={profile.scenario} test={shop.opening.play} />
        )}
        {shop.opening &&
          !published &&
          !building &&
          !decision &&
          (!reported || reported.stage === "preparing") && (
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
            <div className="shop-preparation-heading">
              <h2>
                {reported
                  ? "Workspace checklist"
                  : preparation.length
                    ? published
                      ? "Before the next update"
                      : "What’s left"
                    : "How this shop works"}
              </h2>
              {canPlan && (
                <button className="b" onClick={prepare}>
                  See the opening checklist
                </button>
              )}
            </div>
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
            onReview={manual ? () => jumpTo("store-title") : undefined}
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
          version={deviceBuild?.version}
          digest={deviceBuild?.digest}
          publicRelease={reported?.stage === "released"}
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
        <HeldActions
          action={action}
          shop={shop}
          name={name}
          viaVersions={!!(trialSource && versions)}
        />
      </section>
    </>
  );
}
