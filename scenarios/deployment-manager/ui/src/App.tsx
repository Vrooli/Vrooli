import { deviceTarget } from "./nashira/deviceTargets";
import { DeviceCheckPage } from "./nashira/DeviceCheck";
import { PlayPage } from "./nashira/PlayPage";
import { AppPicker } from "./nashira/AppPicker";
import { appNames } from "./nashira/appNames";
import { AppShell } from "@vrooli/react-component-library/AppShell/1";
import { Office } from "./nashira/Office";
import { Money, People } from "./nashira/Money";
import { lazy, Suspense, useEffect, useState } from "react";
import {
  BrowserRouter,
  Routes,
  Route,
  useSearchParams,
  useLocation,
} from "react-router-dom";
import { useQueries, useQuery } from "@tanstack/react-query";
import { getProxyInfo } from "@vrooli/api-base";
import {
  Store,
  Images,
  Package,
  Wallet,
  MessageCircle,
  FileBadge,
  ArrowRight,
} from "lucide-react";
import { listProfiles } from "./api/profiles";
import { Versions } from "./nashira/Versions";

import { buildings, layout, panorama } from "./nashira/illustration";
import { readShops, WorkspaceAccessError } from "./nashira/shops";
import { Street } from "./nashira/Street";
import { AddApp } from "./nashira/AddApp";
import { ShopPage } from "./nashira/ShopPage";

const ReleaseDetail = lazy(async () => ({
  default: (await import("./features/releases/ReleaseDetail")).ReleaseDetail,
}));

const Listing = lazy(async () => ({
  default: (await import("./nashira/Listing")).Listing,
}));

const tabs = [
  ["street", "Street", Store],
  ["listing", "Listing", Images],
  ["versions", "Versions", Package],
  ["money", "Money", Wallet],
  ["people", "People", MessageCircle],
  ["office", "Office", FileBadge],
] as const;

function usePhone() {
  const [phone, setPhone] = useState(() => window.innerWidth < 700);
  useEffect(() => {
    const update = () => setPhone(window.innerWidth < 700);
    window.addEventListener("resize", update);
    return () => window.removeEventListener("resize", update);
  }, []);
  return phone;
}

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
  const profiles = useQuery({
    queryKey: ["profiles"],
    queryFn: listProfiles,
    retry: false,
  });
  const needShops = page === "street" || page === "versions";
  const catalog = useQuery({
    queryKey: ["shops", ""],
    queryFn: () => readShops(""),
    retry: false,
  });
  const all = profiles.data ?? [];
  const profileId = params.get("profile");
  const apps = Array.from(new Set(all.map((p) => p.scenario)), (scenario) => {
    const choices = all.filter((p) => p.scenario === scenario);
    return choices.find((p) => p.id === profileId) ?? choices[0];
  }).filter((p) => p !== undefined);
  const shops = useQueries({
    queries: apps.map((p) => ({
      queryKey: ["shops", p.scenario, p.id],
      queryFn: () => readShops(p.scenario, p.id),
      staleTime: 15000,
      enabled: needShops && (!selected || selected === p.scenario),
    })),
  });
  const rows = apps.map((profile, i) => ({
    app: profile.scenario,
    name: shops[i]?.data?.listing?.name || profile.name,
    shops: shops[i]?.data?.shops ?? [],
    planned: Array.isArray(profile.settings?.opening_shops)
      ? profile.settings.opening_shops.filter(
          (id): id is string => typeof id === "string",
        )
      : undefined,
  }));
  const profile =
    apps.find((p) => p.scenario === selected) ??
    (!selected && apps.length === 1 ? apps[0] : undefined);
  const row = rows.find((r) => r.app === profile?.scenario);
  const shop = row?.shops.find((s) => s.id === shopId);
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
  const inScope = shops.filter(
    (_, i) => needShops && (!selected || apps[i]?.scenario === selected),
  );
  const error =
    profiles.error ||
    (page !== "listing" && catalog.error) ||
    inScope.find((q) => q.error)?.error;
  function body() {
    if (catalog.error instanceof WorkspaceAccessError) {
      const { signedOut, recovery, message } = catalog.error;
      const art = layout(
        buildings
          .slice(0, phone ? 3 : buildings.length)
          .map((b) => ({ ...b, building: b.roof })),
      );
      const width = art.reduce((w, p) => w + p.building.w + 24, 70);
      return (
        <section className="sky locked">
          <div className="sh">
            <h1>{message}</h1>
            <p>
              {signedOut
                ? "Open Nashira from your signed-in Vrooli workspace, then return here."
                : "Ask the workspace owner for Deployment Manager read access."}
            </p>
            {signedOut && /^https:\/\//.test(recovery) && (
              <a
                className="b pri"
                href={recovery}
                target="_blank"
                rel="noopener noreferrer"
              >
                Sign in
              </a>
            )}
            <button
              className="b"
              disabled={catalog.isFetching}
              onClick={() => {
                void profiles.refetch();
                void catalog.refetch();
              }}
            >
              Check access
            </button>
          </div>
          <div
            className="locked-art"
            aria-hidden="true"
            dangerouslySetInnerHTML={{ __html: panorama(art, [], width) }}
          />
        </section>
      );
    }
    if (page === "office" || page === "turn" || page === "seller")
      return (
        <Office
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
    if (error)
      return (
        <section className="pg" role="alert">
          <h1>Couldn’t read the street</h1>
          <p>{error.message}</p>
          <button
            className="b"
            onClick={() => {
              void profiles.refetch();
              void catalog.refetch();
              shops.forEach((q) => void q.refetch());
            }}
          >
            Try again
          </button>
        </section>
      );
    if (
      !profiles.data ||
      inScope.some((q) => q.isPending) ||
      (page !== "listing" && !catalog.data)
    )
      return (
        <p role="status" className="pg">
          Reading your shops…
        </p>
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
        <DeviceCheckPage
          key={id}
          scope={{ app: selected, profile: profile.id, shop: shopId }}
          id={id}
          name={profile.name}
          back={() => go("street", selected, shopId)}
        />
      );
    }
    if (page === "add" && catalog.data)
      return (
        <AddApp
          catalog={catalog.data}
          existing={rows.map((r) => r.app)}
          done={(app) => go("street", app)}
          back={back}
        />
      );
    if (selected && !profile)
      return (
        <section className="pg">
          <h1>App unavailable</h1>
          <button className="b" onClick={() => go("street", "")}>
            All apps
          </button>
        </section>
      );
    if (page === "plan" && profile && catalog.data)
      return (
        <AddApp
          key={profile.id}
          catalog={catalog.data}
          existing={[]}
          edit={{ profile, planned: row?.planned }}
          done={back}
          back={back}
        />
      );
    if (page === "street" && !shopId && catalog.data)
      return (
        <Street
          catalog={catalog.data.shops}
          rows={rows}
          selected={row && selected ? selected : ""}
          choose={(app) => go("street", app)}
          visit={(id, app) => (rows.length ? go("street", app, id) : add())}
          add={add}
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
    const choices = all.filter((p) => p.scenario === profile.scenario);
    if (
      (shopId || page === "versions") &&
      choices.length > 1 &&
      profile.id !== profileId
    )
      return (
        <section className="pg nar">
          <h1>Choose a deployment profile</h1>
          <p>
            {profile.scenario} has several destinations. Choose the one to
            inspect.
          </p>
          <div className="rows">
            {choices.map((p) => (
              <button
                key={p.id}
                className="arow"
                onClick={() => {
                  const next = new URLSearchParams(params);
                  next.set("profile", p.id);
                  next.set("app", p.scenario);
                  navigate(next);
                }}
              >
                <b>{p.name}</b>
                <small>{p.id}</small>
                <ArrowRight />
              </button>
            ))}
          </div>
          <button className="b" onClick={back}>
            The street
          </button>
        </section>
      );
    if (
      shop?.store_page &&
      shop.id === "play" &&
      params.get("part") === "store-page"
    )
      return (
        <PlayPage
          name={row?.name || profile.name}
          app={profile.scenario}
          data={shop.store_page}
          back={() => go("street", profile.scenario, shop.id)}
          edit={() => go("listing", profile.scenario)}
        />
      );
    if (shop)
      return (
        <ShopPage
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
        <Listing
          part={params.get("part") ?? undefined}
          app={profile.scenario}
          onBack={back}
          apps={rows}
          choose={(app) => go("listing", app)}
        />
      );
    if (page === "versions" && row)
      return (
        <Versions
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
  function nav() {
    return (
      <nav className={phone ? "bot" : "side"} aria-label="Main">
        {tabs
          .filter(([id]) => !phone || id !== "office")
          .map(([id, title, Icon]) => (
            <button
              key={id}
              onClick={() => go(id)}
              aria-current={page === id ? "page" : undefined}
            >
              <Icon size={20} />
              <span>{title}</span>
            </button>
          ))}
      </nav>
    );
  }
  const brand = (
    <div className="top">
      <button
        className="logo"
        aria-label="Nashira, the street"
        onClick={() => go("street", "")}
      >
        <svg viewBox="0 0 40 40" width="30" height="30" aria-hidden="true">
          <path d="M4 16h32l-3 -9h-26z" fill="var(--sig)" />
          <path
            d="M4 16a4 4 0 0 0 8 0a4 4 0 0 0 8 0a4 4 0 0 0 8 0a4 4 0 0 0 8 0"
            fill="var(--sig2)"
          />
          <path
            d="M7 22v12h26v-12"
            fill="none"
            stroke="currentColor"
            strokeWidth="3.500"
          />
          <path
            d="M20 21l2 5l5 .4l-3.800 3.300l1.200 5l-4.400 -2.700l-4.400 2.700l1.200 -5l-3.800 -3.300l5 -.4z"
            fill="var(--sig)"
          />
        </svg>
        <b>Nashira</b>
      </button>
      {!phone && nav()}
      <span className="sp0" />
      {phone && (
        <button className="offb" onClick={() => go("office")}>
          <FileBadge size={20} />
          Office
        </button>
      )}
    </div>
  );
  return (
    <div id="stage">
      <div id="app" className={(phone ? "phn" : "wid") + (dark ? " dark" : "")}>
        <AppShell
          key={
            page === "money" || page === "people"
              ? page
              : JSON.stringify([page, selected, shopId, params.get("part")])
          }
          title="Nashira"
          navigationMode="managed"
          navigationLabel="Workspace"
          navigation={phone ? nav() : brand}
          headerMode={phone ? "visible" : "hidden"}
          header={phone ? brand : undefined}
          mainMode="flush"
        >
          {body()}
        </AppShell>
      </div>
    </div>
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
              <main className="operations">
                <ReleaseDetail />
              </main>
            }
          />
          <Route path="*" element={<Workspace />} />
        </Routes>
      </Suspense>
    </BrowserRouter>
  );
}
