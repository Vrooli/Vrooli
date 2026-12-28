import { usePreset } from "./usePreset";
import {
  ArrowLeft,
  ArrowRight,
  CheckCheck,
  Search,
  Store,
  X,
} from "lucide-react";
import { useState } from "react";
import { useSearchParams } from "react-router-dom";
import type { DeploymentProfile } from "../api/profiles";
import type { AvailableApp, Catalog } from "./shops";
import {
  destination,
  destinations,
  type Destination,
  type Preset,
} from "./destinations";
import { appIcon } from "./icons";
import { ReleaseActivity } from "./ReleaseActivity";
import { DeliveryArt } from "./DeliveryArt";
import { Retry, Waiting } from "./feedback";

export function Deploy({
  catalog,
  profiles,
  back,
}: {
  catalog: Catalog;
  profiles: DeploymentProfile[];
  back: () => void;
}) {
  const [params, navigate] = useSearchParams();
  const onlyNew = params.get("page") === "add";
  const chosen = params.get("pick");
  const query = params.get("q") || "";
  const saved = new Set(profiles.map((p) => p.scenario));
  const directory = new Map(catalog.apps?.map((a) => [a.id, a]));
  for (const p of profiles)
    if (!directory.has(p.scenario))
      directory.set(p.scenario, {
        id: p.scenario,
        name: p.name,
        description: "",
      });
  const app = chosen && directory.get(chosen);
  const visible = [...directory.values()]
    .filter(
      (a) =>
        (!onlyNew || !saved.has(a.id)) &&
        [a.id, a.name, a.brand].some((value) =>
          value?.toLowerCase().includes(query.trim().toLowerCase()),
        ),
    )
    .sort((a, b) => Number(saved.has(b.id)) - Number(saved.has(a.id)));
  function update(key: string, value: string, replace = false) {
    const next = new URLSearchParams(params);
    if (value) next.set(key, value);
    else next.delete(key);
    navigate(next, { replace });
  }
  if (app)
    return (
      <Destinations
        key={app.id}
        app={app}
        profiles={profiles.filter((p) => p.scenario === app.id)}
        change={() => update("pick", "")}
      />
    );
  return (
    <section className="pg nar deploy-directory">
      <button className="back" onClick={back}>
        <ArrowLeft size={20} />
        The street
      </button>
      <div className="ph0">
        <h1>{onlyNew ? "Add an app" : "What are you deploying?"}</h1>
        <p>
          {onlyNew
            ? "Pick an app, then choose where it should go."
            : "Continue a deployment or choose another app."}
        </p>
      </div>
      <div className="find">
        <Search size={20} aria-hidden />
        <input
          type="search"
          aria-label="Search apps"
          data-testid="app-search"
          value={query}
          placeholder="Search by name or scenario"
          onChange={(e) => update("q", e.target.value, true)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && visible.length === 1 && visible[0])
              update("pick", visible[0].id);
          }}
        />
        {query && (
          <button
            aria-label="Clear search"
            onClick={() => update("q", "", true)}
          >
            <X size={18} />
          </button>
        )}
      </div>
      {catalog.apps_error && <p role="alert">{catalog.apps_error}</p>}
      {chosen && <p role="alert">That app isn’t in this workspace.</p>}
      {!catalog.apps && <p role="alert">Couldn’t read the app directory.</p>}
      {!visible.length && (
        <p role="status">
          {query
            ? "No matching apps. Try a scenario ID."
            : "No other apps to add."}
        </p>
      )}
      {!onlyNew && !query && profiles.length > 0 && (
        <ReleaseActivity profiles={profiles} />
      )}
      <div className="rows">
        {visible.map((a) => (
          <button
            className="arow"
            key={a.id}
            onClick={() => update("pick", a.id)}
          >
            <img
              src={appIcon(a.id)}
              width="38"
              height="38"
              loading="lazy"
              alt=""
              onError={(e) => {
                e.currentTarget.hidden = true;
              }}
            />
            <span>
              <b>{a.name}</b>
              <small>{a.id !== a.name ? a.id : a.description || a.id}</small>
            </span>
            {saved.has(a.id) && <small>Continue</small>}
            <ArrowRight size={19} />
          </button>
        ))}
      </div>
    </section>
  );
}

function Destinations({
  app,
  profiles,
  change,
}: {
  app: AvailableApp;
  profiles: DeploymentProfile[];
  change: () => void;
}) {
  const [, navigate] = useSearchParams();
  const setup = usePreset(app.id, app.name);
  const [choose, setChoose] = useState<Destination>();
  function open(p: DeploymentProfile, page: string) {
    navigate({
      page: page === "desktop" ? "street" : page,
      app: p.scenario,
      profile: p.id,
      ...(page === "desktop" ? { shop: "website" } : {}),
    });
  }
  function start(preset: Preset) {
    setup.mutate(preset, {
      onSuccess: (profile) =>
        open(profile, preset === "web-console/staging" ? "cloud" : preset),
    });
  }
  const options: Destination[] = ["cloud", "desktop", "plugin"];
  const match = (target: Destination) =>
    profiles.filter((p) => destination(p) === target);
  const primary =
    (profiles[0] && destination(profiles[0])) ||
    (app.cloud ? "cloud" : app.plugin ? "plugin" : "desktop");
  const ordered = [primary, ...options.filter((t) => t !== primary)];
  function enter(target: Destination) {
    const saved = match(target);
    if (saved.length > 1 || (target === "cloud" && app.id === "web-console")) {
      setup.reset();
      setChoose(target);
    } else if (saved[0]) open(saved[0], target);
    else start(target);
  }
  const active = choose && match(choose);
  return (
    <section className="pg deploy">
      <button
        className="back"
        disabled={setup.isPending}
        onClick={choose ? () => setChoose(undefined) : change}
      >
        <ArrowLeft size={20} />
        {choose ? "Destinations" : "Pick another app"}
      </button>
      <div className="ph0">
        <h1>
          {choose
            ? destinations[choose].name + " for " + app.name
            : "Deploy " + app.name}
        </h1>
        <p>
          {choose
            ? "Choose a saved setup or start a separate one."
            : "Choose a destination. Setup is private and never orders a server."}
        </p>
      </div>
      {setup.error && (
        <Retry
          title="Couldn’t confirm setup"
          error={setup.error}
          unconfirmed="Try again to reopen any setup that was saved. This won’t create a duplicate."
          retry={() => start(setup.variables)}
        />
      )}
      {choose && active ? (
        <div className="rows">
          {active.map((p) => (
            <button
              className="arow"
              disabled={setup.isPending}
              key={p.id}
              onClick={() => open(p, choose)}
            >
              <span>
                <b>{p.name}</b>
                <small>{p.id}</small>
              </span>
              <ArrowRight />
            </button>
          ))}
          {choose === "cloud" &&
            app.id === "web-console" &&
            !profiles.some((p) => p.id === "web-console/staging") && (
              <button
                className="arow"
                disabled={setup.isPending}
                onClick={() => start("web-console/staging")}
              >
                <span>
                  <b>Set up staging</b>
                  <small>
                    Use an existing staging server or prepare a new one.
                  </small>
                </span>
                <ArrowRight />
              </button>
            )}
          {!profiles.some(
            (p) => p.id === "profile-" + app.id + "-" + choose,
          ) && (
            <button
              className="arow"
              disabled={setup.isPending}
              onClick={() => start(choose)}
            >
              <span>
                <b>
                  {choose === "cloud"
                    ? app.id === "web-console"
                      ? "Inspect other deployments"
                      : "Use an existing deployment"
                    : "Start a new setup"}
                </b>
                <small>
                  Keep existing profiles and their history separate.
                </small>
              </span>
              <ArrowRight />
            </button>
          )}
          {setup.isPending && (
            <Waiting since={setup.submittedAt}>Opening setup…</Waiting>
          )}
        </div>
      ) : (
        <>
          {profiles.length > 0 && (
            <ReleaseActivity profiles={profiles} app={app.id} />
          )}
          <div className="delivery-options">
            {ordered.map((target) => {
              const entry = destinations[target];
              const saved = match(target);
              return (
                <button
                  key={target}
                  className={"delivery-option " + target}
                  disabled={setup.isPending}
                  onClick={() => enter(target)}
                >
                  <span className="delivery-scene">
                    <DeliveryArt target={target} />
                  </span>
                  <span className="delivery-copy">
                    <strong>{entry.name}</strong>
                    <span>{entry.detail}</span>
                    {setup.isPending && setup.variables === target ? (
                      <Waiting since={setup.submittedAt}>
                        Opening setup…
                      </Waiting>
                    ) : (
                      <b>
                        {saved.length
                          ? "Continue"
                          : target === "plugin" && !app.plugin
                            ? "Check requirements"
                            : "Set up"}{" "}
                        <ArrowRight size={18} />
                      </b>
                    )}
                  </span>
                </button>
              );
            })}
          </div>
          <button
            className="arow delivery-shops"
            disabled={setup.isPending}
            onClick={() => {
              const desktop = match("desktop");
              if (desktop.length > 1) navigate({ page: "plan", app: app.id });
              else if (desktop[0]) open(desktop[0], "plan");
              else navigate({ page: "plan", pick: app.id });
            }}
          >
            <Store size={24} />
            <span>
              <b>Choose shops</b>
              <small>Plan downloads, store submissions and review time.</small>
            </span>
            <ArrowRight size={20} />
          </button>
          {profiles.length > 0 && (
            <section className="saved-profiles">
              <h2>Saved deployments</h2>
              {profiles.map((p) => {
                const target = destination(p);
                return (
                  <div key={p.id}>
                    <button onClick={() => open(p, target || "versions")}>
                      <strong>
                        {target ? destinations[target].name : p.name}
                        {p.id === "web-console/staging" ? " · Staging" : ""}
                      </strong>
                      <small>
                        {p.name} · {p.id}
                      </small>
                    </button>
                    <button className="b sm" onClick={() => open(p, "checks")}>
                      <CheckCheck size={18} />
                      Readiness
                    </button>
                    <button
                      className="b sm"
                      onClick={() => open(p, "versions")}
                    >
                      Versions
                    </button>
                  </div>
                );
              })}
            </section>
          )}
        </>
      )}
    </section>
  );
}
