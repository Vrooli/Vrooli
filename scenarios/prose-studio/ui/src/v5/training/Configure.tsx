import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import {
  Link,
  useLocation,
  useNavigate,
  useSearchParams,
} from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useStudioSettings } from "../settings/preferences";
import {
  type Corpus,
  type Page,
  type Sample,
  call,
  path,
  url,
  useAction,
  useData,
} from "./api";
import { Notice } from "./common";
import { Plan } from "./Plan";
type Ready = {
  ready: boolean;
  bases: { id: string; model: string }[];
  ramGiB: number;
  vramGiB: number;
  diskGiB: number;
  cpu: number;
  observedAt: string;
  issues: string[];
};
type Recipe = {
  id: string;
  name: string;
  description: string;
  available: boolean;
  minimum?: { min_vram_gb: number; min_ram_gb: number; min_disk_gb: number };
  reason: string;
};
type Check = { ready: boolean; issues: string[] };
function Capacity({
  name,
  value,
  minimum,
}: {
  name: string;
  value?: number;
  minimum?: number;
}) {
  const { t } = useTranslation();
  return (
    <div className="tx-cap">
      <span>{name}</span>
      <b>
        {minimum ? String(minimum) + " / " : ""}
        {value
          ? value.toLocaleString() + " GiB"
          : t(strings.studioTraining.noMeasure)}
      </b>
      {!!minimum && !!value && (
        <progress
          aria-label={name}
          value={minimum}
          max={value}
          className={minimum > value ? "tx-over" : ""}
        />
      )}
    </div>
  );
}
function Inventory({ c }: { c: Corpus }) {
  const { t } = useTranslation();

  const [offset, setOffset] = useState(0);
  const data = useData<Page<Sample>>(
    path(c) + "/samples?limit=40&offset=" + String(offset),
  );
  return (
    <div>
      <Notice error={data.error} retry={data.refetch} />
      {data.data?.items.map((x) => (
        <details key={x.id}>
          <summary>
            {x.title} · {x.use}
          </summary>
          <div className="tr-excerpt">{x.text}</div>
          <span className="quiet">
            {x.id} {t(strings.studioTraining.revision)} {x.revision}
          </span>
        </details>
      ))}
      {data.data && data.data.total > 40 && (
        <>
          <button disabled={!offset} onClick={() => setOffset(offset - 40)}>
            {t(strings.studioTraining.previous)}{" "}
          </button>
          <button
            disabled={offset + 40 >= data.data.total}
            onClick={() => setOffset(offset + 40)}
          >
            {t(strings.studioTraining.next)}{" "}
          </button>
        </>
      )}
    </div>
  );
}
export function Configure({ c }: { c: Corpus }) {
  const { t } = useTranslation();

  const [params, setParams] = useSearchParams();
  const [inspect, setInspect] = useState(false);
  const [consent, setConsent] = useState<number>();
  const ready = useData<Ready>("readiness");
  const recipes = useData<Page<Recipe>>("recipes");
  const check = useQuery({
    queryKey: ["training", "check", c.id, c.revision],
    queryFn: () =>
      call<Check>(path(c) + "/check", {
        method: "POST",
        headers: { "If-Match": String(c.revision) },
      }),
    retry: false,
  });
  const action = useAction();
  const location = useLocation();
  const { settings } = useStudioSettings();
  const remote = params.get("remote") === "1";
  const ask = settings.trainingTarget === "ask" && !params.has("remote");
  const navigate = useNavigate();
  const data = ready.data;
  const base =
    data?.bases.find((b) => b.id === params.get("base")) ?? data?.bases[0];
  const recipe =
    recipes.data?.items.find(
      (r) => r.id === params.get("recipe") && r.available,
    ) ?? recipes.data?.items.find((r) => r.available);
  function change(key: string, value: string) {
    setConsent(undefined);
    if (value) params.set(key, value);
    else params.delete(key);
    setParams(params, { replace: true });
  }
  const eligible = !!(
    data?.ready &&
    base &&
    recipe &&
    check.data?.ready &&
    !check.error &&
    !ready.error &&
    !recipes.error &&
    !ask &&
    !remote
  );
  const job = params.get("job");
  if (job) return <Plan key={job} job={job} c={c} />;
  function preview() {
    if (!base || !eligible || consent !== c.revision) return;
    action.run(async (send) => {
      const frozen = c.manifest
        ? c
        : await send<Corpus>(path(c) + "/build", {}, c.revision);
      if (!frozen.manifest)
        throw new Error(t(strings.studioTraining.missingSelection));
      if (!c.manifest && settings.trainingReview === "manual") {
        await navigate(url(c));
        return;
      }
      const result = await send<{ jobId: string }>("jobs/prepare", {
        base: base.id,
        file: frozen.manifest,
        recipe: recipe.id,
      });
      if (!result.jobId) throw new Error(t(strings.studioTraining.noPlan));
      change("job", result.jobId);
    });
  }
  return (
    <div className="tr-two">
      <section>
        <h2>{t(strings.studioTraining.configureTraining)}</h2>
        <label>
          {t(strings.studioTraining.baseModel)}{" "}
          <select
            value={base?.id ?? ""}
            disabled={!base || action.busy}
            onChange={(e) => change("base", e.target.value)}
          >
            {!base && (
              <option value="">
                {ready.isLoading
                  ? t(strings.studioTraining.baseCheck)
                  : t(strings.studioTraining.baseUnavailable)}
              </option>
            )}
            {data?.bases.map((b) => (
              <option value={b.id} key={b.id}>
                {b.model}
              </option>
            ))}
          </select>
        </label>
        <label>
          {t(strings.studioTraining.trainingMethod)}{" "}
          <select
            value={recipe?.id ?? ""}
            disabled={!recipe || action.busy}
            onChange={(e) => change("recipe", e.target.value)}
          >
            {!recipe && (
              <option value="">
                {t(strings.studioTraining.noCompatibleMethod)}
              </option>
            )}
            {recipes.data?.items.map((r) => (
              <option key={r.id} value={r.id} disabled={!r.available}>
                {r.name}
              </option>
            ))}
          </select>
        </label>
        <p className="quiet">{recipe?.description}</p>
        {recipes.data?.items
          .filter((r) => !r.available)
          .map((r) => (
            <p key={r.id} className="quiet">
              {r.name} · {r.reason}
            </p>
          ))}
        <Notice error={recipes.error} retry={recipes.refetch} />
        <h3>{t(strings.studioTraining.whereToTrain)}</h3>
        {ask && (
          <p>{t(strings.studioTraining.chooseAComputerBeforePlanning)}</p>
        )}
        <div className="tr-uses">
          <button
            className={remote || ask ? "" : "tr-on"}
            aria-pressed={!remote && !ask}
            onClick={() => change("remote", "0")}
          >
            {t(strings.studioTraining.thisMachine)}{" "}
          </button>
          <button
            className={remote ? "tr-on" : ""}
            aria-pressed={remote}
            onClick={() => change("remote", "1")}
          >
            {t(strings.studioTraining.computeManager)}{" "}
          </button>
        </div>
        {remote ? (
          <p className="tr-issue">
            {t(
              strings.studioTraining
                .remoteTrainingRequiresAVerifiedWorkerPermissionTo,
            )}{" "}
          </p>
        ) : (
          <>
            <p className="quiet">
              {data
                ? "Checked " + new Date(data.observedAt).toLocaleString()
                : ready.isLoading
                  ? t(strings.studioTraining.computerCheck)
                  : t(strings.studioTraining.capacityUnavailable)}
            </p>
            {recipe?.minimum && (
              <p className="quiet">
                {t(strings.studioTraining.minimumRequiredDetectedCapacity)}
              </p>
            )}
            <div className="tx-caps">
              <Capacity
                name="GPU memory"
                minimum={recipe?.minimum?.min_vram_gb}
                value={data?.vramGiB}
              />
              <Capacity
                name="RAM"
                minimum={recipe?.minimum?.min_ram_gb}
                value={data?.ramGiB}
              />
              <Capacity
                name={t(strings.studioTraining.diskSpace)}
                minimum={recipe?.minimum?.min_disk_gb}
                value={data?.diskGiB}
              />
            </div>
            <Notice error={ready.error} retry={ready.refetch} />
            {data?.issues.map((msg) => (
              <p key={msg} className="tr-issue">
                {msg}
              </p>
            ))}
            <button
              className="link"
              disabled={ready.isFetching}
              onClick={() => void ready.refetch()}
            >
              {t(strings.studioTraining.checkAgain)}{" "}
            </button>
          </>
        )}
        <Link
          to={"/settings/" + (remote ? "computers" : "training")}
          state={{ from: location.pathname + location.search }}
        >
          {remote
            ? t(strings.studioTraining.computers)
            : t(strings.studioTraining.trainingSettings)}{" "}
          →
        </Link>
      </section>
      <section>
        <span className="tag">
          {t(strings.studioTraining.revision2)} {c.revision} · {c.train}{" "}
          {t(strings.studioTraining.training)} {c.holdout}{" "}
          {t(strings.studioTraining.heldOut)}{" "}
        </span>
        <h3>{t(strings.studioTraining.reviewThisSelection)}</h3>
        {c.description && <p>{c.description}</p>}
        <Notice error={check.error} retry={check.refetch} />
        {check.data?.issues.map((msg, i) => (
          <p key={i} className="tr-issue">
            {msg}
          </p>
        ))}
        <Link className={check.data?.ready ? "link" : "primary"} to={url(c)}>
          {t(strings.studioTraining.reviewSamples)}{" "}
        </Link>
        <label className="tr-check">
          <input
            type="checkbox"
            checked={consent === c.revision}
            disabled={!eligible || action.busy}
            onChange={(e) =>
              setConsent(e.target.checked ? c.revision : undefined)
            }
          />
          {t(
            strings.studioTraining
              .iHavePermissionToTrainAndTestTheseSamplesOnThisMa,
          )}{" "}
        </label>
        <button
          className="primary"
          disabled={!eligible || consent !== c.revision || action.busy}
          onClick={preview}
        >
          {action.busy
            ? t(strings.studioTraining.preparing)
            : !c.manifest && settings.trainingReview === "manual"
              ? t(strings.studioTraining.build)
              : t(strings.studioTraining.previewRun)}
        </button>
        <p className="quiet">
          {!c.manifest && settings.trainingReview === "manual"
            ? t(strings.studioTraining.afterBuild)
            : t(strings.studioTraining.previewHint)}{" "}
          {t(strings.studioTraining.trainingNeedsSeparateApproval)}{" "}
        </p>
        <Notice error={action.error} />
        <details
          className="tx-inspect"
          onToggle={(e) => setInspect(e.currentTarget.open)}
        >
          <summary>{t(strings.studioTraining.inspectSamples)}</summary>
          {inspect && <Inventory c={c} />}
        </details>
      </section>
    </div>
  );
}
