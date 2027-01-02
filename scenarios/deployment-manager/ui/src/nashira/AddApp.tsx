import { preparationWork } from "./preparation";
import { useState } from "react";
import { ArrowLeft, PaintRoller } from "lucide-react";
import { useMutation, useQueryClient, useQuery } from "@tanstack/react-query";
import {
  openPreset,
  saveOpeningPlan,
  type DeploymentProfile,
} from "../api/profiles";
import { Code, ConnectError } from "@connectrpc/connect";
import { useSearchParams } from "react-router-dom";
import { closeup } from "./illustration";

import { shortDate, readShops, type AvailableApp, type Catalog } from "./shops";

export function AddApp({
  catalog,
  app,
  edit,
  done,
  back,
}: {
  catalog: Catalog;
  app: AvailableApp;
  edit?: { profile: DeploymentProfile; planned?: string[] };
  done: (app: string, id: string) => void;
  back: () => void;
}) {
  const [showPapers, setShowPapers] = useState(false);
  const chosen = app;
  const [, navigate] = useSearchParams();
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
      if (edit && revision !== undefined) {
        await saveOpeningPlan(edit.profile.id, revision, input.shopIds);
        return edit.profile.id;
      }
      const profile = await openPreset(
        input.scenario,
        input.name,
        "desktop",
        input.shopIds,
      );
      return profile.id;
    },
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ["profiles"] });
    },
  });
  const conflict =
    add.error instanceof ConnectError && add.error.code === Code.Aborted;
  const estimate = useQuery({
    queryKey: ["shops", chosen.id],

    queryFn: () => readShops(chosen.id),
    retry: false,
  });

  const shops = estimate.data?.shops ?? catalog.shops;
  const selected = shops.filter((shop) => targets.includes(shop.id));
  const { papers, minutes, count } = preparationWork([
    { app: chosen.id, shops: selected },
  ]);
  return (
    <section className="pg shop-plan">
      <button className="back" disabled={add.isPending} onClick={back}>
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
              onClick={() => {
                if (edit) {
                  window.location.reload();
                  return;
                }
                void client
                  .invalidateQueries({ queryKey: ["profiles"] })
                  .then(() =>
                    navigate({
                      page: "plan",
                      app: chosen.id,
                      profile: "profile-" + chosen.id + "-desktop",
                    }),
                  );
              }}
            >
              Reload saved plan
            </button>
          </>
        ) : (
          add.error && (
            <p role="alert">
              {add.error instanceof ConnectError &&
              [Code.Unavailable, Code.Unknown, Code.DeadlineExceeded].includes(
                add.error.code,
              )
                ? "Couldn’t confirm the save. Save again to reopen the same plan."
                : add.error.message}
            </p>
          )
        )}
        <button
          className="b pri"
          disabled={conflict || add.isPending || !selected.length}
          onClick={() =>
            add.mutate(
              {
                scenario: chosen.id,
                name: chosen.name,
                shopIds: selected.map((s) => s.id),
              },
              { onSuccess: (id, input) => done(input.scenario, id) },
            )
          }
        >
          <PaintRoller size={19} />
          {add.isPending ? "Saving…" : "Save opening plan"}
        </button>
      </div>
    </section>
  );
}
