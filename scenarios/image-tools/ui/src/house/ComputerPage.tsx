import { selectors } from "../consts/selectors";
import { Spending } from "./Spending";
import { Link } from "react-router-dom";
import { BriefcaseBusiness, Clock3, Globe, HardDrive, Monitor, RefreshCw, ChevronRight } from "lucide-react";
import { Header, IconButton } from "../app/controls";
import { FolderList } from "./LibrarySettings";
import { Choice, InlineError } from "./fields";
import { active, assetName, jobPath, taskName, useJobs } from "./jobs";
import { bytes, useHost, useModels, usePolicy, useSpace, useStorage } from "./data";
import { useSettings } from "../features/settings/settingsContext";
import { useWords } from "../app/words";

import { JobProgress } from "./ActivityPageControls";
import { requirement } from "./modelStatus";
import { formatNumber } from "../i18n/format";
import "./ComputerPage.css";

export function SpaceWarning() {
  const w = useWords();
  const { settings } = useSettings();
  const { data: report } = useStorage(settings.storageWarnings);
  if (!settings.storageWarnings || !report) return null;
  const eligible = report.candidates.filter((c) => !c.protected.length && c.bytes > 0n);
  const candidate = eligible.find((c) => c.selected) ?? eligible[0];
  if (report.mode !== "reserve_deficit" && report.headroomBytes > 0n && !candidate?.selected) return null;
  return (
    <p className="tz-danger" role="status">
      {w(
        candidate
          ? "Space is tight. Remove an unused model before starting a large download."
          : "Space is tight. Free up some storage before a large download.",
      )}{" "}
      {candidate && (
        <Link className="plain" to={"/toolkit?tab=models&model=" + encodeURIComponent(candidate.modelId)}>
          {w("Review")} {candidate.modelId} · <bdi dir="ltr">{bytes(Number(candidate.bytes))}</bdi>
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
  return (
    <>
      <InlineError error={storage.error} retry={() => void storage.refetch()} />
      {storage.isLoading && <p role="status">{w("Checking storage…")}</p>}
      {report && (
        <>
          <p className={compact ? "computer-storage" : "computer-storage soft"}>
            <span>
              {w("Models")}{" "}
              <b>
                <bdi dir="ltr">{bytes(used)}</bdi>
              </b>
            </span>
            <span>
              {w("Free")} <bdi dir="ltr">{bytes(free)}</bdi>
            </span>
          </p>
          <div
            className="ht-space"
            role="meter"
            aria-valuenow={used}
            aria-valuemin={0}
            aria-valuemax={Math.max(1, total)}
            aria-label={w("Model storage")}
            aria-valuetext={[w("Models"), bytes(used), w("Free"), bytes(free)].join(" ")}
          >
            {used > 0 && <i style={{ width: `${(100 * used) / total}%` }} />}
          </div>
          {!compact && report.stagingBytes > 0n && (
            <p className="soft">
              <bdi dir="ltr">{bytes(Number(report.stagingBytes))}</bdi> {w("in partial downloads")}
            </p>
          )}
          <SpaceWarning />
        </>
      )}
    </>
  );
}

export function ComputerPage() {
  const w = useWords();
  const { data: host, error, refetch } = useHost();
  const activity = useJobs();
  const work = activity.jobs.filter(active);
  const models = useModels();
  const policy = usePolicy();
  const { data, update } = policy;
  const space = useSpace();
  const memory = host?.vramTotalGb || 0;
  const measured = host?.hasGpu && host.vramKnown && memory > 0 && host.vramFreeGb >= 0 && host.vramFreeGb <= memory;
  const incompatible = models.data?.filter((m) => requirement(m, host)) ?? [];
  return (
    <>
      <Header title={w("This computer")}>
        <IconButton label={w("Refresh hardware")} onClick={() => void refetch()}>
          <RefreshCw size={18} />
        </IconButton>
      </Header>
      <div className="scroll">
        <div className="ht-settings" data-testid={selectors.surface.computer}>
          <section>
            <h2>{w("Graphics card")}</h2>
            <InlineError error={error} retry={() => void refetch()} />
            <InlineError error={models.error} retry={() => void models.refetch()} />
            {host === null && !error && <p className="soft">{w("Hardware details unavailable.")}</p>}
            {host === undefined && !error && (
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
                      {host.ramGb > 0 && (
                        <bdi dir="ltr">
                          {formatNumber(host.ramGb)} {w("GB")} {w("RAM")}
                        </bdi>
                      )}
                      {host.ramGb > 0 && host.cpuCores > 0 && " · "}
                      {host.cpuCores > 0 && (
                        <>
                          {formatNumber(host.cpuCores)} {w("CPU cores")}
                        </>
                      )}
                    </small>
                  </span>
                  {measured && (
                    <b>
                      <bdi dir="ltr">
                        {formatNumber(memory)} {w("GB")}
                      </bdi>
                    </b>
                  )}
                </div>
                {measured && (
                  <div className="computer-memory">
                    <span>
                      {w("In use")}
                      <small>
                        <bdi dir="ltr">
                          {formatNumber(memory - host.vramFreeGb)} {w("GB")}
                        </bdi>
                      </small>
                    </span>
                    <span>
                      {w("Free")}
                      <small>
                        <bdi dir="ltr">
                          {formatNumber(host.vramFreeGb)} {w("GB")}
                        </bdi>
                      </small>
                    </span>
                    <div className="ht-space" aria-hidden="true">
                      {memory > host.vramFreeGb && (
                        <i style={{ width: String((100 * (memory - host.vramFreeGb)) / memory) + "%" }} />
                      )}
                    </div>
                  </div>
                )}
                {host.hasGpu && !measured && <p className="soft">{w("Card memory could not be measured.")}</p>}
                {!!incompatible.length && (
                  <details>
                    <summary>
                      {w("Models that do not fit here")} · {incompatible.length}
                    </summary>
                    {incompatible.map((m) => (
                      <Link
                        className="ht-row computer-link"
                        key={m.id}
                        to={"/toolkit?tab=models&model=" + encodeURIComponent(m.id)}
                      >
                        <span>
                          <b>{m.name || m.id}</b>
                          <small>{w(requirement(m, host))}</small>
                        </span>
                        {m.hardware?.gpuRequired && !m.hardware.cpuCapable && m.hardware.minVramGb > 0 && (
                          <small>
                            <bdi dir="ltr">
                              {formatNumber(m.hardware.minVramGb)} {w("GB")}
                            </bdi>{" "}
                            {w("VRAM")}
                          </small>
                        )}
                        <ChevronRight size={18} />
                      </Link>
                    ))}
                  </details>
                )}
              </>
            )}
          </section>
          {(work.length > 0 || activity.error) && (
            <section>
              <h2>{w("Current jobs")}</h2>
              <InlineError error={activity.error} retry={() => void activity.refetch()} />
              {work.map((j) => (
                <Link key={j.id} className="ht-row computer-link" to={jobPath(j.id)}>
                  <Clock3 size={18} />
                  <span>
                    {[w(taskName(j)), assetName(j)].filter(Boolean).join(" · ")}
                    <JobProgress job={j} compact />
                  </span>
                  <ChevronRight size={18} />
                </Link>
              ))}
            </section>
          )}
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
          <Spending {...policy} />
          <section>
            <h2>{w("Space")}</h2>
            <StorageBar />
            <InlineError error={space.error} retry={() => void space.refetch()} />
            {space.data && (
              <div className="ht-row">
                <HardDrive size={20} />
                <span>
                  <bdi dir="ltr">{bytes(space.data.disk.floor_bytes)}</bdi> {w("kept free for this computer")}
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
    </>
  );
}
