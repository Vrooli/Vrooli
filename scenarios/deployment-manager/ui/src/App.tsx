import { DeploymentWorkspace } from "./DeploymentWorkspace";
import * as Pages from "./workspacePages";
import {
  WorkspaceFrame,
  WorkspaceLocked,
  ProfilePicker,
} from "./WorkspaceFrame";
import { useWorkspaceData, usePhone } from "./useWorkspaceData";
import { deviceTarget } from "./nashira/deviceTargets";
import { AppPicker } from "./nashira/AppPicker";
import { appNames } from "./nashira/appNames";
import { Money, People } from "./nashira/Money";
import { Suspense, useState } from "react";
import {
  BrowserRouter,
  Routes,
  Route,
  useSearchParams,
  useLocation,
} from "react-router-dom";
import { getProxyInfo } from "@vrooli/api-base";
import { WorkspaceAccessError } from "./nashira/shops";
import { Street } from "./nashira/Street";
import { ReleaseActivity } from "./nashira/ReleaseActivity";
import { Waiting, Retry } from "./nashira/feedback";
import { destination } from "./nashira/destinations";

export function Workspace() {
  const [params, navigate] = useSearchParams();
  const { pathname } = useLocation();
  const [dark, theme] = useState(
    () => localStorage.getItem("nashira.theme") === "dark",
  );
  const phone = usePhone();
  const page =
    params.get("page") || (pathname === "/releases" ? "versions" : "street");
  const selected = params.get("app") || "";
  const shopId = params.get("shop") || "";
  const profileId = params.get("profile");
  const {
    all,
    profiles,
    catalog,
    apps,
    rows,
    profile,
    row,
    shop,
    summary,
    visible,
    error,
    loading,
    retry,
  } = useWorkspaceData({ page, selected, shopId, profileId });
  function go(tab: string, app = selected, shop = "") {
    const keepProfile =
      profileId && profile?.scenario === app && profile.id === profileId;
    navigate({
      page: tab,
      ...(keepProfile ? { profile: profileId } : {}),
      ...(app ? { app } : {}),
      ...(shop ? { shop } : {}),
    });
  }
  const back = () => go("street");
  const checklist = () =>
    profile && shopId
      ? navigate({
          page: "street",
          app: profile.scenario,
          profile: profile.id,
          shop: shopId,
          part: "preparation",
        })
      : back();
  const add = () => go("add");
  const deploy = (app = selected) =>
    navigate({ page: "deploy", ...(app ? { pick: app } : {}) });
  const pick = params.get("pick");
  function body() {
    if (catalog.error instanceof WorkspaceAccessError) {
      return (
        <WorkspaceLocked
          error={catalog.error}
          phone={phone}
          fetching={catalog.isFetching}
          retry={() => {
            void profiles.refetch();
            void catalog.refetch();
          }}
        />
      );
    }
    if (
      !profiles.isPending &&
      !profiles.error &&
      profileId &&
      (profile?.id !== profileId || profile.scenario !== selected)
    ) {
      return (
        <section className="pg nar">
          <h1>Deployment unavailable</h1>
          <p>
            This profile doesn’t belong to the selected app or has been removed.
          </p>
          <button className="b" onClick={() => deploy("")}>
            Choose a deployment
          </button>
        </section>
      );
    }
    if (page === "office" || page === "turn" || page === "seller")
      return (
        <Pages.Office
          key={page + (params.get("paper") ?? "")}
          focusPaper={params.get("paper") ?? undefined}
          names={appNames(rows)}
          dark={dark}
          apps={rows
            .filter((r) => page !== "turn" || !selected || r.app === selected)
            .map((r) => r.app)}
          plans={Object.fromEntries(
            apps.map((p, i) => [
              p.scenario,
              { profile: p.id, planned: rows[i]?.planned },
            ]),
          )}
          toggle={() => {
            theme(!dark);
            localStorage.setItem("nashira.theme", dark ? "light" : "dark");
          }}
          listing={(app) => go("listing", app)}
          visit={(app, shop, id) =>
            id
              ? navigate({ page: "street", app, shop, profile: id })
              : go("street", app, shop)
          }
          start={page === "turn" || page === "seller" ? page : undefined}
          back={params.has("paper") ? checklist : back}
        />
      );
    if (page === "money" || page === "people") {
      const Page = page === "money" ? Money : People;
      return (
        <Page
          shops={catalog.data?.shops}
          scope={selected}
          setScope={(key) => go(page, key)}
          names={appNames(rows)}
        />
      );
    }
    if (
      catalog.data &&
      Pages.isDeploymentPage(page, pick) &&
      ((!loading && !error) || Pages.profileIndependent(page))
    )
      return (
        <DeploymentWorkspace page={page} catalog={catalog.data} all={all} />
      );
    if (error)
      return (
        <section className="pg">
          <Retry
            title={
              profiles.error
                ? "Couldn’t load deployment profiles"
                : "Couldn’t read the street"
            }
            error={error}
            retry={retry}
          />
        </section>
      );
    if (loading)
      return (
        <div className="pg">
          <Waiting>
            {!profiles.data
              ? "Loading deployments…"
              : !catalog.data
                ? "Finding apps…"
                : "Reading your shops…"}
          </Waiting>
        </div>
      );
    if (page === "device-check") {
      const id = params.get("check");
      if (
        !id ||
        !profile ||
        profile.id !== profileId ||
        profile.scenario !== selected ||
        !deviceTarget(shopId)
      )
        return (
          <p className="pg">
            This device check is unavailable. Ask for a new link.
          </p>
        );
      return (
        <Pages.DeviceCheckPage
          key={id}
          scope={{ app: selected, profile: profile.id, shop: shopId }}
          id={id}
          name={profile.name}
          back={() => go("street", selected, shopId)}
        />
      );
    }
    if (selected && !profile)
      return (
        <section className="pg">
          <h1>App unavailable</h1>
          <button className="b" onClick={() => go("street", "")}>
            All apps
          </button>
        </section>
      );
    if (page === "street" && !shopId && catalog.data)
      return (
        <Street
          activity={
            <>
              <Suspense fallback={null}>
                <Pages.BuildActivity
                  open={(id) => navigate({ page: "building", id })}
                />
              </Suspense>
              {!!all.length && (
                <ReleaseActivity profiles={all} app={selected} />
              )}
            </>
          }
          suggestedApp={catalog.data.apps?.find((a) => a.id === "web-console")}
          catalog={catalog.data.shops}
          reviewRows={
            summary &&
            visible.map((p) => ({
              app: p.scenario,
              profile: p.id,
              shops: summary.get(p.id)?.shops ?? [],
            }))
          }
          rows={rows}
          selected={row && selected ? selected : ""}
          choose={(app) =>
            navigate({
              page: "street",
              ...(app ? { app } : {}),
              ...(params.has("queue") ? { queue: "1" } : {}),
            })
          }
          website={() => navigate({ page: "website" })}
          prepare={(app) => navigate({ page: "prepare", app })}
          visit={(id, app, profile) =>
            profile
              ? navigate({ page: "street", app, profile, shop: id })
              : rows.length
                ? go("street", app, id)
                : add()
          }
          add={() => deploy("")}
          plan={() => go("plan")}
          money={() => go("money")}
          people={(app) => go("people", app)}
          office={(turn) => go(turn ? "turn" : "office")}
          seller={() => go("seller")}
          answers={(app) => navigate({ page: "listing", app, part: "answers" })}
          versions={(app, profile) =>
            navigate({ page: "versions", app, profile })
          }
          phone={phone}
        />
      );
    if (!profile)
      return (
        <AppPicker
          key={page + shopId}
          rows={rows}
          shop={catalog.data?.shops.find((s) => s.id === shopId)}
          choose={(app) => go(page, app, shopId)}
          add={add}
        />
      );
    const requested =
      page === "plugin" || page === "cloud"
        ? page
        : page === "plan"
          ? "desktop"
          : undefined;
    const choices = all.filter(
      (p) =>
        p.scenario === profile.scenario &&
        (!requested || !destination(p) || destination(p) === requested),
    );
    if (
      !choices.length ||
      (profileId && !choices.some((p) => p.id === profileId))
    ) {
      return (
        <section className="pg nar">
          <h1>Choose another destination</h1>
          <p>
            This profile doesn’t support the selected destination. Choose a
            setup for {row?.name || profile.name}.
          </p>
          <button
            type="button"
            className="b pri"
            onClick={() => deploy(profile.scenario)}
          >
            Deployment options
          </button>
        </section>
      );
    }
    if (
      (shopId ||
        ["plan", "versions", "plugin", "cloud", "checks"].includes(page)) &&
      (choices.length > 1 || choices[0]?.id !== profile.id) &&
      profile.id !== profileId
    )
      return (
        <ProfilePicker
          name={row?.name || profile.scenario}
          choices={choices}
          back={back}
        />
      );
    if (page === "plan" && profile && catalog.data)
      return (
        <Pages.AddApp
          key={profile.id}
          catalog={catalog.data}
          app={{
            id: profile.scenario,
            name: row?.name || profile.name,
            description: "",
          }}
          edit={{ profile, planned: row?.planned }}
          done={back}
          back={back}
        />
      );
    if (page === "cloud" || page === "plugin" || page === "checks") {
      const Page =
        page === "cloud"
          ? Pages.Cloud
          : page === "plugin"
            ? Pages.Plugin
            : Pages.Checks;
      return (
        <Page
          key={profile.id}
          profile={profile}
          back={() => deploy(profile.scenario)}
        />
      );
    }
    if (
      shop?.store_page &&
      shop.id === "play" &&
      params.get("part") === "store-page"
    )
      return (
        <Pages.PlayPage
          name={row?.name || profile.name}
          app={profile.scenario}
          data={shop.store_page}
          back={() => go("street", profile.scenario, shop.id)}
          edit={() => go("listing", profile.scenario)}
        />
      );
    if (shop)
      return (
        <Pages.ShopPage
          key={profile.id + shop.id}
          trialSource={
            ["website", "linux"].includes(shop.id)
              ? row?.shops.find((s) => s.trial_profile === profile.id)?.id
              : undefined
          }
          versions={() =>
            navigate({
              page: "versions",
              app: profile.scenario,
              profile: profile.id,
            })
          }
          profile={profile}
          name={row?.name || profile.name}
          shop={shop}
          back={back}
          listing={(part) =>
            navigate({
              page: "listing",
              app: profile.scenario,
              profile: profile.id,
              ...(part ? { part } : {}),
            })
          }
          office={(paper) =>
            paper
              ? navigate({
                  page: "turn",
                  app: profile.scenario,
                  profile: profile.id,
                  shop: shopId,
                  paper,
                })
              : go("office")
          }
          preparing={params.get("part") === "preparation"}
          prepare={checklist}
          storePage={() =>
            navigate({
              page: "street",
              app: profile.scenario,
              profile: profile.id,
              shop: shop.id,
              part: "store-page",
            })
          }
        />
      );
    if (page === "listing")
      return (
        <Pages.Listing
          part={params.get("part") ?? undefined}
          app={profile.scenario}
          onBack={back}
          apps={rows}
          choose={(app) => go("listing", app)}
        />
      );
    if (page === "versions" && row)
      return (
        <Pages.Versions
          key={profile.id}
          profile={profile}
          row={row}
          rows={rows}
          choose={(app) => go("versions", app)}
          visit={(id) => go("street", profile.scenario, id)}
        />
      );

    return (
      <section className="pg">
        <div className="ph0">
          <h1>Shop unavailable</h1>
          <p>{profile.name}</p>
        </div>
        <p>This shop could not be found.</p>
        <button className="b" onClick={back}>
          The street
        </button>
      </section>
    );
  }
  return (
    <WorkspaceFrame
      page={page}
      phone={phone}
      dark={dark}
      go={go}
      deploy={() => deploy("")}
      disabled={!!catalog.error || !catalog.data}
    >
      {body()}
    </WorkspaceFrame>
  );
}

export default function App() {
  const proxy = getProxyInfo();
  const basename = (proxy?.primary?.path ?? proxy?.basePath ?? "").replace(
    /\/+$/,
    "",
  );
  return (
    <BrowserRouter basename={basename}>
      <Suspense fallback={<p role="status">Loading…</p>}>
        <Routes>
          <Route
            path="/releases/:id"
            element={
              <main>
                <Pages.ReleaseDetail />
              </main>
            }
          />
          <Route path="*" element={<Workspace />} />
        </Routes>
      </Suspense>
    </BrowserRouter>
  );
}
