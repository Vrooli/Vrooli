import { preparationWork } from "./preparation";
import { useState } from "react";
import { ArrowLeft, Search, Plus, PaintRoller } from "lucide-react";
import { useMutation, useQueryClient, useQuery } from "@tanstack/react-query";
import {
  createProfile,
  saveOpeningPlan,
  type DeploymentProfile,
} from "../api/profiles";
import { Code, ConnectError } from "@connectrpc/connect";
import { closeup } from "./illustration";

import { shortDate, readShops, type AvailableApp, type Catalog } from "./shops";

export function AddApp({
  catalog,
  existing,
  edit,
  done,
  back,
}: {
  catalog: Catalog;
  existing: string[];
  edit?: { profile: DeploymentProfile; planned?: string[] };
  done: (app: string) => void;
  back: () => void;
}) {
  const [showPapers, setShowPapers] = useState(false);
  const [search, setSearch] = useState("");
  const [chosen, choose] = useState<AvailableApp | undefined>(
    edit
      ? { id: edit.profile.scenario, name: edit.profile.name, description: "" }
      : undefined,
  );
  const [targets, setTargets] = useState<string[]>(
    edit?.planned ?? catalog.shops.map((s) => s.id),
  );
  const client = useQueryClient();
  // A background refetch must never rebase an unsaved selection.
  const [revision] = useState(edit?.profile.version);
  const add = useMutation({
    mutationFn: async (input: {
      scenario: string;
      name: string;
      shopIds: string[];
    }) => {
      if (edit && revision !== undefined)
        return saveOpeningPlan(edit.profile.id, revision, input.shopIds);
      await createProfile({
        scenario: input.scenario,
        name: input.name,
        tiers: [2],
        settings: { opening_shops: input.shopIds },
      });
    },
    onSuccess: async (_, input) => {
      await client.invalidateQueries({ queryKey: ["profiles"] });
      done(input.scenario);
    },
  });
  const conflict =
    add.error instanceof ConnectError && add.error.code === Code.Aborted;
  const apps = catalog.apps?.filter(
    (app) =>
      !existing.includes(app.id) &&
      [app.id, app.name].some((t) =>
        t.toLowerCase().includes(search.trim().toLowerCase()),
      ),
  );
  const estimate = useQuery({
    queryKey: ["shops", chosen?.id],
    enabled: !!chosen,
    queryFn: () => readShops(chosen?.id ?? ""),
    retry: false,
  });
  if (chosen) {
    const shops = estimate.data?.shops ?? catalog.shops;
    const selected = shops.filter((shop) => targets.includes(shop.id));
    const { papers, minutes, count } = preparationWork([
      { app: chosen.id, shops: selected },
    ]);
    return (
      <section className="pg shop-plan">
        <button
          className="back"
          disabled={add.isPending}
          onClick={() => {
            if (edit) return back();
            setShowPapers(false);
            choose(undefined);
            add.reset();
          }}
        >
          <ArrowLeft size={20} />
          {edit ? "The street" : "Pick another app"}
        </button>
        <div className="ph0">
          <h1>Where should {chosen.name} open?</h1>
        </div>
        <div className="destinations">
          {shops.map((shop) => {
            const active = targets.includes(shop.id);
            return (
              <button
                type="button"
                key={shop.id}
                aria-pressed={active}
                aria-label={shop.name}
                disabled={add.isPending}
                onClick={() =>
                  setTargets(
                    active
                      ? targets.filter((id) => id !== shop.id)
                      : [...targets, shop.id],
                  )
                }
              >
                <span
                  dangerouslySetInnerHTML={{
                    __html: closeup(shop, {
                      pose: active ? "ready" : "none",
                      apps: [chosen.id],
                    }),
                  }}
                />
                <b>{shop.name}</b>
                <span>{shop.fee}</span>
                <strong>
                  {shop.opening
                    ? shop.opening.days === 1
                      ? "As early as today"
                      : "About " + shortDate(shop.opening.date)
                    : shop.review_time}
                </strong>
              </button>
            );
          })}
        </div>
        <div className="plan-summary">
          <div aria-live="polite">
            <b>
              {selected.length} {selected.length === 1 ? "shop" : "shops"}
            </b>
            <b>
              {estimate.isPending
                ? "Checking…"
                : minutes
                  ? String(minutes) + " min from you"
                  : count || estimate.error
                    ? "Time unknown"
                    : "No tasks yet"}
            </b>
            {estimate.data && !estimate.error ? (
              papers.length ? (
                <button
                  className="plan-papers"
                  aria-expanded={showPapers}
                  aria-controls="plan-requirements"
                  onClick={() => setShowPapers(!showPapers)}
                >
                  {papers.length} {papers.length === 1 ? "paper" : "papers"}{" "}
                  {showPapers ? "▴" : "▾"}
                </button>
              ) : (
                <b>No papers due</b>
              )
            ) : (
              <b>Papers unknown</b>
            )}
          </div>
          <ul
            id="plan-requirements"
            hidden={!showPapers || !papers.length || !!estimate.error}
          >
            {papers.map(({ part, shops }) => (
              <li key={part.office_id}>
                <b>{part.what}</b>
                <span>{[...shops].join(" · ")}</span>
                {part.waits_for && <span>First, {part.waits_for}</span>}
              </li>
            ))}
          </ul>
          <small>
            {estimate.error ? "Estimates unavailable." : "Dates are estimates."}{" "}
            Nothing goes public.
          </small>
          {conflict ? (
            <>
              <p role="alert">
                Someone changed this profile. Reload to review the saved plan
                before editing again.
              </p>
              <button
                className="b pri"
                onClick={() => window.location.reload()}
              >
                Reload saved plan
              </button>
            </>
          ) : (
            add.error && <p role="alert">{add.error.message}</p>
          )}
          <button
            className="b pri"
            disabled={conflict || add.isPending || !selected.length}
            onClick={() =>
              add.mutate({
                scenario: chosen.id,
                name: chosen.name,
                shopIds: selected.map((s) => s.id),
              })
            }
          >
            <PaintRoller size={19} />
            {add.isPending ? "Saving…" : "Save opening plan"}
          </button>
        </div>
      </section>
    );
  }
  return (
    <section className="pg nar">
      <button className="back" onClick={back}>
        <ArrowLeft size={20} />
        The street
      </button>
      <div className="ph0">
        <h1>Add an app</h1>
        <p>Pick an app to prepare its shops. You decide when it opens.</p>
      </div>
      <label className="find">
        <Search size={20} />
        <input
          aria-label="Search apps"
          data-testid="app-search"
          value={search}
          placeholder="Search apps"
          onChange={(e) => setSearch(e.target.value)}
        />
      </label>
      {catalog.apps_error && <p role="alert">{catalog.apps_error}</p>}
      {add.error && <p role="alert">{add.error.message}</p>}
      {!apps ? (
        <p role="alert">Couldn’t read the app directory.</p>
      ) : !apps.length ? (
        <p>No matching apps to add.</p>
      ) : (
        <div className="rows">
          {apps.map((app) => (
            <button
              className="arow"
              key={app.id}
              disabled={add.isPending}
              onClick={() => {
                choose(app);
                setTargets(catalog.shops.map((shop) => shop.id));
                document.querySelector("main")?.scrollTo?.(0, 0);
              }}
            >
              <span>
                <b>{app.name}</b>
                <small>{app.description || app.id}</small>
              </span>
              <Plus size={20} />
            </button>
          ))}
        </div>
      )}
    </section>
  );
}
