import { selectors } from "../consts/selectors";
import { useState } from "react";
import { Link } from "react-router-dom";
import { BriefcaseBusiness, Cpu, Globe, HardDrive, Monitor } from "lucide-react";
import { Header, Sheet } from "../app/controls";
import { FolderList } from "./LibrarySettings";
import { Choice, InlineError } from "./fields";
import { active, assetName, taskName, useJobs } from "./jobs";
import { bytes, useHost, useModels, usePolicy, useSpace, useStorage } from "./data";
import { useSettings } from "../features/settings/settingsContext";
import { useWords } from "../app/words";

export function SpaceWarning() {
  const w = useWords();
  const { settings } = useSettings();
  const { data: report } = useStorage(settings.storageWarnings);
  if (!settings.storageWarnings || !report) return null;
  const candidate = report.candidates.find((c) => !c.protected.length);
  if (report.mode !== "reserve_deficit" && report.headroomBytes > 0n && !candidate?.selected) return null;
  return (
    <p className="tz-danger" role="status">
      {w(
        candidate
          ? "Space is tight. Remove an unused model before starting a large download."
          : "Space is tight. Free up some storage before a large download.",
      )}{" "}
      {candidate && (
        <Link className="plain" to={"/toolkit?tab=models&q=" + encodeURIComponent(candidate.modelId)}>
          {w("Review")} {candidate.modelId} · {bytes(Number(candidate.bytes))}
        </Link>
      )}
    </p>
  );
}

export function StorageBar({ compact = false }: { compact?: boolean }) {
  const w = useWords();
  const storage = useStorage();
  const report = storage.data;
  const used = Number(report?.installedBytes ?? 0);
  const free = Number(report?.freeBytes ?? 0);
  const total = used + free;
  const sizes = report?.candidates.map((item) => Number(item.bytes)).filter((n) => n > 0) ?? [];
  return (
    <>
      <InlineError error={storage.error} retry={() => void storage.refetch()} />
      {report && (
        <>
          <p className={compact ? "" : "soft"}>
            <b>{bytes(used)}</b> {w("of models here")}, {bytes(free)} {w("free")}
          </p>
          <div
            className="ht-space"
            role="meter"
            aria-valuenow={used}
            aria-valuemin={0}
            aria-valuemax={Math.max(1, total)}
            aria-label={w("Model storage")}
          >
            {(compact && sizes.length ? sizes : used ? [used] : []).map((n, i) => (
              <i key={i} style={{ width: `${(100 * n) / (total || 1)}%`, opacity: 1 - (i % 5) * 0.09 }} />
            ))}
          </div>
          <SpaceWarning />
        </>
      )}
    </>
  );
}

export function ComputerPage() {
  const w = useWords();
  const { data: host, error, refetch } = useHost();
  const { jobs } = useJobs();
  const models = useModels();
  const policy = usePolicy();
  const { data, update } = policy;
  const { data: space } = useSpace();
  const [limit, setLimit] = useState<number>();
  const memory = host?.vramTotalGb || 0;
  const incompatible = models.data?.filter((m) => m.hardware?.gpuRequired && m.hardware.minVramGb > memory) ?? [];
  const caps = [5, 10, 25, 0];
  if (data && !caps.includes(data.monthly_usd)) caps.unshift(data.monthly_usd);
  return (
    <>
      <Header title={w("This computer")} />
      <div className="scroll">
        <div className="ht-settings" data-testid={selectors.surface.computer}>
          <section>
            <h2>{w("Graphics card")}</h2>
            <InlineError error={error} retry={() => void refetch()} />
            {!host && !error && (
              <p role="status" className="soft">
                {w("Checking hardware…")}
              </p>
            )}
            {host && (
              <>
                <div className="ht-row">
                  <span>
                    {host.hasGpu ? host.gpuName || w("Graphics card") : w("No card in this computer")}
                    <small>
                      {host.ramGb} {w("GB")} · {host.cpuCores} {w("CPU cores")}
                    </small>
                  </span>
                  {host.vramKnown && (
                    <b>
                      {memory} {w("GB")}
                    </b>
                  )}
                </div>
                {host.vramKnown && memory > 0 && (
                  <div className="ht-gauge">
                    <span style={{ flexGrow: Math.max(0, memory - host.vramFreeGb) }}>
                      {w("In use")}
                      <small>
                        {memory - host.vramFreeGb} {w("GB")}
                      </small>
                    </span>
                    <span style={{ flexGrow: host.vramFreeGb }}>
                      {w("Free")}
                      <small>
                        {host.vramFreeGb} {w("GB")}
                      </small>
                    </span>
                  </div>
                )}
                {host.hasGpu && !host.vramKnown && <p className="soft">{w("Card memory could not be measured.")}</p>}
                {jobs.filter(active).map((j) => (
                  <Link to="/activity" key={j.id} className="ht-row">
                    <Cpu size={18} />
                    <span>
                      {w(taskName(j))}
                      <small>{assetName(j) || j.message}</small>
                    </span>
                    {j.progress > 0 && <progress max={100} value={j.progress} />}
                  </Link>
                ))}
                {!!incompatible.length && (!host.hasGpu || host.vramKnown) && (
                  <details>
                    <summary>
                      {w("Models that need a bigger card")} · {incompatible.length}
                    </summary>
                    {incompatible.map((m) => (
                      <div className="ht-row" key={m.id}>
                        <span>{m.name}</span>
                        {m.hardware?.minVramGb} {w("GB")}
                      </div>
                    ))}
                  </details>
                )}
              </>
            )}
          </section>
          <section>
            <h2>{w("Where things may run")}</h2>
            <div className="ht-row">
              <Monitor size={20} />
              <span>
                {w("This computer")}
                <small>{w("Local work uses your processor or graphics card.")}</small>
              </span>
            </div>
            <InlineError error={policy.error} retry={() => void policy.refetch()} />
            {data && (
              <div className="ht-row">
                <Globe size={20} />
                <span>
                  {w("Online")}
                  <small>{w("An online step needs an available service and permission to spend.")}</small>
                </span>
                <Choice
                  name="Send online"
                  value={data.away}
                  disabled={update.isPending}
                  options={[
                    ["no", "Never"],
                    ["ask", "Ask"],
                    ["yes", "Yes"],
                  ]}
                  change={(away) => update.mutate({ away })}
                />
              </div>
            )}
            <p className="soft">{w("Other computers and rentals are unavailable on this installation.")}</p>
          </section>
          {data && (
            <section>
              <h2>{w("Spending")}</h2>
              <Choice
                name="Never spend more than"
                note={w("In a month. Lower service limits still apply.")}
                value={data.monthly_usd}
                options={caps.map((n) => [n, n ? `$${n}` : "Nothing"])}
                disabled={update.isPending}
                change={setLimit}
              />
              <button className="line" type="button" onClick={() => setLimit(data.monthly_usd)}>
                {w("Set another limit")}
              </button>
            </section>
          )}
          <section>
            <h2>{w("Space")}</h2>
            <StorageBar />
            {space && (
              <div className="ht-row">
                <HardDrive size={20} />
                <span>
                  {bytes(space.disk.floor_bytes)} {w("kept free for this computer")}
                </span>
              </div>
            )}
            <Link className="line" to="/toolkit?tab=models">
              <BriefcaseBusiness size={18} />
              {w("See the models")}
            </Link>
          </section>
          <FolderList simple />
        </div>
      </div>
      {limit !== undefined && (
        <Sheet title={w("Monthly spending limit")} onClose={() => setLimit(undefined)}>
          <form
            className="tz-form"
            onSubmit={(event) => {
              event.preventDefault();
              update.mutate({ monthly_usd: limit }, { onSuccess: () => setLimit(undefined) });
            }}
          >
            <label>
              {w("USD")}
              <input
                type="number"
                min={0}
                step={0.01}
                required
                value={limit}
                onChange={(e) => setLimit(Number(e.currentTarget.value))}
              />
            </label>
            <p className="soft">{w("Use zero to prevent paid work. This change does not buy anything.")}</p>
            <InlineError error={update.error} />
            <button className="solid" disabled={update.isPending}>
              {w("Apply")}
            </button>
          </form>
        </Sheet>
      )}
    </>
  );
}
