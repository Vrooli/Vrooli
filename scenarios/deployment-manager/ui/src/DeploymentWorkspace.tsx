import { storeEntry } from "./nashira/storeEntry";
import { useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { StoreWorkspace } from "./nashira/StoreWorkspace";
import type { Catalog } from "./nashira/shops";
import type { DeploymentProfile } from "./api/profiles";
import * as Pages from "./workspacePages";

// New deployments can start without an existing profile. Only routes that
// edit a saved setup should demand a profile before showing the workspace.
export function DeploymentWorkspace({
  page,
  catalog,
  all,
}: {
  page: string;
  catalog: Catalog;
  all: DeploymentProfile[];
}) {
  const [params, navigate] = useSearchParams();
  const selected = params.get("app") ?? "";
  const profileId = params.get("profile");
  const pick = params.get("pick");
  const state: unknown = useLocation().state;
  const history = useNavigate();
  const back = () => navigate({ page: "street" });
  const deploy = (app: string) =>
    navigate({ page: "deploy", ...(app ? { pick: app } : {}) });
  if (page === "website") return <Pages.Website back={back} />;
  if (page === "agent") {
    if (
      !selected ||
      !state ||
      typeof state !== "object" ||
      !("issues" in state) ||
      !Array.isArray(state.issues) ||
      !state.issues.every((issue: unknown) => typeof issue === "string") ||
      !("subject" in state) ||
      typeof state.subject !== "string"
    ) {
      return (
        <section className="pg nar">
          <h1>Choose a task</h1>
          <button className="b" onClick={() => deploy("")}>
            Choose a deployment
          </button>
        </section>
      );
    }
    const resume = () => history(-1);
    function manual(issue: string) {
      if (
        state &&
        typeof state === "object" &&
        "store" in state &&
        typeof state.store === "string"
      ) {
        const origin = new URLSearchParams(state.store);
        const step = storeEntry(issue)?.requirement;
        if (
          step &&
          origin.get("page") === "stores" &&
          origin.get("app") === selected
        ) {
          origin.set("step", step);
          navigate(origin, { replace: true });
          return;
        }
      }
      resume();
    }
    return (
      <Pages.Agent
        app={selected}
        subject={state.subject}
        issues={state.issues}
        back={resume}
        done={resume}
        manual={manual}
        label={
          "label" in state && typeof state.label === "string"
            ? state.label
            : undefined
        }
      />
    );
  }
  const run = params.get("id");
  if (page === "building" && run)
    return (
      <Pages.Building
        id={run}
        home={() => back()}
        back={(app) => navigate({ page: "prepare", app, from: run })}
        review={(id) => navigate({ page: "review", id })}
      />
    );
  if (page === "review" && run) return <Pages.ReleaseReview id={run} />;
  if (page === "prepare" || page === "stores") {
    const saved = all.filter((p) => p.scenario === selected);
    const app =
      catalog.apps?.find((a) => a.id === selected) ??
      (saved[0] && { id: selected, name: saved[0].name, description: "" });
    if (!app)
      return <Pages.Deploy catalog={catalog} profiles={all} back={back} />;
    const exit = () => deploy("");
    if (page === "stores")
      return <StoreWorkspace app={app} profiles={saved} back={exit} />;
    return (
      <Pages.Planner
        app={app.id === "web-console" ? { ...app, name: "Web Console" } : app}
        profiles={profileId ? saved.filter((p) => p.id === profileId) : saved}
        back={exit}
      />
    );
  }
  if (["deploy", "directory", "add"].includes(page))
    return (
      <Pages.Deploy
        catalog={catalog}
        profiles={all}
        back={page === "directory" ? () => deploy("") : back}
      />
    );
  if (page === "plan" && pick) {
    const chosen = catalog.apps?.find((a) => a.id === pick);
    if (chosen)
      return (
        <Pages.AddApp
          app={chosen}
          catalog={catalog}
          done={(app, id) => navigate({ page: "street", app, profile: id })}
          back={() => deploy(pick)}
        />
      );
    return (
      <section className="pg nar">
        <h1>App unavailable</h1>
        <button className="b" onClick={() => deploy("")}>
          Choose another app
        </button>
      </section>
    );
  }

  return (
    <section className="pg nar">
      <h1>Build unavailable</h1>
      <button className="b" onClick={back}>
        The street
      </button>
    </section>
  );
}
