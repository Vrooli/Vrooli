import { ArrowLeft, ArrowRight } from "lucide-react";
import { useSearchParams } from "react-router-dom";
import { DeliveryArt } from "./DeliveryArt";
import { Folio } from "./Folio";
import { usePreset } from "./usePreset";
import { Retry, Waiting } from "./feedback";
import type { DeploymentProfile } from "../api/profiles";
import type { AvailableApp, Catalog } from "./shops";
import { destination } from "./destinations";

export function Launch({
  catalog,
  profiles,
  back,
}: {
  catalog: Catalog;
  profiles: DeploymentProfile[];
  back: () => void;
}) {
  const [params, navigate] = useSearchParams();
  const app = "web-console";
  const product = catalog.apps?.find((a) => a.id === app);
  const saved = profiles.filter((p) => p.scenario === app);
  const directory = () => navigate({ page: "directory" });
  if (params.get("target") === "plugin") {
    const apps = new Map(
      catalog.apps?.filter((a) => a.plugin).map((a) => [a.id, a]),
    );
    for (const p of profiles)
      if (destination(p) === "plugin" && !apps.has(p.scenario))
        apps.set(p.scenario, {
          id: p.scenario,
          name: p.name,
          description: "Saved plugin",
        });
    return (
      <Folio
        page="plugin"
        title="Agent plugin"
        sub="Choose a package to check."
        back={() => navigate({ page: "deploy" })}
        backLabel="Deploy"
      >
        {Array.from(apps.values(), (a) => (
          <PackageChoice key={a.id} product={a} profiles={profiles} />
        ))}
        {!apps.size && (
          <p>{catalog.apps_error || "No declared plugins yet."}</p>
        )}
        <button className="b" onClick={directory}>
          All apps and deployments
        </button>
      </Folio>
    );
  }
  const cards = [
    [
      "cloud",
      "Landing page",
      "Website on a server",
      "View website",
      () => navigate({ page: "website" }),
    ],
    [
      "desktop",
      product || saved.length ? "Web Console" : "Choose an app",
      "Desktop and mobile apps",
      "Prepare release",
      () =>
        product || saved.length
          ? navigate({ page: "prepare", app })
          : directory(),
    ],
    [
      "plugin",
      "Agent plugin",
      "Tools for an assistant",
      "Check package",
      () => navigate({ page: "deploy", target: "plugin" }),
    ],
  ] as const;
  return (
    <section className="pg dm deploy">
      <button className="back" onClick={back}>
        <ArrowLeft size={19} />
        The street
      </button>
      <div className="ph0">
        <h1>What are you deploying?</h1>
        <p>Choose where your work will run.</p>
      </div>
      <div className="delivery-options">
        {cards.map(([target, title, description, action, open]) => (
          <button
            key={target}
            className={"delivery-option " + target}
            onClick={open}
          >
            <span className="delivery-scene">
              <DeliveryArt target={target} />
            </span>
            <span className="delivery-copy">
              <strong>{title}</strong>
              <span>{description}</span>
              <b>
                {action}
                <ArrowRight size={18} />
              </b>
            </span>
          </button>
        ))}
      </div>
      <div className="dbtn">
        <button
          className="b"
          onClick={() => navigate({ page: "website", view: "setup" })}
        >
          Connect another website
        </button>
        <button className="b" onClick={() => navigate({ page: "stores", app })}>
          Set up stores
        </button>
        <button className="b txt" onClick={directory}>
          All apps and deployments
          <ArrowRight size={18} />
        </button>
      </div>
    </section>
  );
}

function PackageChoice({
  product,
  profiles,
}: {
  product: AvailableApp;
  profiles: DeploymentProfile[];
}) {
  const [, navigate] = useSearchParams();
  const app = product.id;
  const setup = usePreset(app, product.name);
  const saved = profiles.filter(
    (p) => p.scenario === app && destination(p) === "plugin",
  );
  function open() {
    if (saved.length > 1) return navigate({ page: "plugin", app });
    if (saved[0])
      return navigate({ page: "plugin", app, profile: saved[0].id });
    setup.mutate("plugin", {
      onSuccess: (p) => navigate({ page: "plugin", app, profile: p.id }),
    });
  }
  return (
    <>
      <button className="shortcut" disabled={setup.isPending} onClick={open}>
        <span>
          <strong>{product.name}</strong>
          <small>{app}</small>
        </span>
        <ArrowRight size={18} />
      </button>
      {setup.isPending && (
        <Waiting since={setup.submittedAt}>Opening plugin…</Waiting>
      )}
      {setup.error && (
        <Retry
          title="Couldn’t open the plugin"
          error={setup.error}
          retry={open}
        />
      )}
    </>
  );
}
