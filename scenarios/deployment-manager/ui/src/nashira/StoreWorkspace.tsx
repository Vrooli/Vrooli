import { useState } from "react";
import { useSearchParams } from "react-router-dom";
import { StoreSetup } from "../workspacePages";
import { ProfilePicker } from "../WorkspaceFrame";
import type { DeploymentProfile } from "../api/profiles";
import type { AvailableApp } from "./shops";
import { usePreset } from "./usePreset";
import { useAssignment } from "./useAssignment";
import { destination } from "./destinations";
import { Retry, Waiting } from "./feedback";

export function StoreWorkspace({
  app,
  profiles,
  back,
}: {
  app: AvailableApp;
  profiles: DeploymentProfile[];
  back: () => void;
}) {
  const [params, navigate] = useSearchParams();
  const assign = useAssignment(app.id);
  const create = usePreset(app.id, app.name);
  const [retryPage, setRetryPage] = useState("stores");
  const choices = profiles.filter((p) => destination(p) === "desktop");
  const selected = params.get("profile");
  const shop = params.get("shop") || "play";
  if (choices.length > 1 && !selected)
    return <ProfilePicker choices={choices} name={app.name} back={back} />;
  const profile = choices.find((p) => !selected || p.id === selected)?.id;
  if (selected && !profile)
    return (
      <section className="pg nar">
        <h1>Store setup unavailable</h1>
        <button
          className="b"
          onClick={() => navigate({ page: "stores", app: app.id, shop })}
        >
          Choose a desktop setup
        </button>
      </section>
    );
  const scope = { app: app.id, ...(profile ? { profile } : {}) };
  function ensure(page: string) {
    if (profile) return navigate({ page, ...scope });
    setRetryPage(page);
    create.mutate("desktop", {
      onSuccess: (p) =>
        navigate({
          page,
          app: app.id,
          profile: p.id,
          ...(page === "stores" ? { shop } : {}),
        }),
    });
  }
  return (
    <>
      {create.isPending && (
        <Waiting since={create.submittedAt}>Saving setup…</Waiting>
      )}
      {create.error && (
        <Retry
          title="Couldn’t save setup"
          error={create.error}
          retry={() => ensure(retryPage)}
        />
      )}
      <StoreSetup
        app={app.id}
        name={app.name}
        profile={profile ?? ""}
        shop={shop}
        initialStep={params.get("step") ?? undefined}
        onShop={(next) => navigate({ page: "stores", ...scope, shop: next })}
        onAgent={(issues) => assign(app.name + " · " + shop, issues)}
        onBuild={() => navigate({ page: "prepare", ...scope })}
        onListing={() => ensure("listing")}
        onProfile={() => ensure("stores")}
        onWebsite={() => navigate({ page: "website" })}
        back={back}
      />
    </>
  );
}
