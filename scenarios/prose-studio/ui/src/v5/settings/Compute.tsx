import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { Quote } from "./Quote";
import { useState } from "react";
import { useLocation } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import {
  ComputeProvider,
  createComputeClients,
  createDoor,
  useCompute,
  useComputers,
  useTasks,
  useEnded,
} from "@vrooli/compute-ui";
import "@vrooli/compute-ui/styles.css";
import { API_BASE, transport } from "../../api/client";
import { request } from "../../features/models/client";
import { useIntegration } from "./preferences";
import { Item, Jump, External } from "./Shared";

const clients = createComputeClients({
  compute: transport,
  pairing: transport,
  tasks: transport,
  door: createDoor(API_BASE),
});
const pages = {
  home: "/",
  more: "/get-more",
  costs: "/costs",
  accounts: "/accounts",
  account: "/accounts",
  watcher: "/accounts",
  ask: "/",
};
type Host = {
  ready: boolean;
  cpu: number;
  ramGiB: number;
  vramGiB: number;
  diskGiB: number;
  issues: string[];
};
const space = (n: number) => (n ? n.toFixed(1) + " GiB" : "unknown");
export default function Compute() {
  const { t } = useTranslation();

  const manager = useIntegration("compute-manager");
  const address = manager.data?.url.replace(/\/+$/, "");
  const [error, setError] = useState("");
  const location = useLocation();
  const host = useQuery({
    queryKey: ["studio", "readiness"],
    queryFn: () => request<Host>("/api/v1/models/readiness"),
    retry: false,
  });
  const h = host.data;
  return (
    <>
      <p>
        {t(
          strings.studioSettings
            .checkThisComputerOrExploreOtherMachinesWithComput,
        )}
      </p>
      <Item
        name={t(strings.studioSettings.thisComputer)}
        status={
          host.isFetching
            ? t(strings.studioSettings.checking)
            : host.error
              ? t(strings.studioSettings.unavailable)
              : h?.ready
                ? t(strings.studioSettings.readyForPlanning)
                : t(strings.studioSettings.needsAttention)
        }
        on={h?.ready}
        hint={
          h ? (
            <>
              {t(strings.studioSettings.gPUMemory)} {space(h.vramGiB)}{" "}
              {t(strings.studioSettings.rAM)} {space(h.ramGiB)}{" "}
              {t(strings.studioSettings.freeDisk)} {space(h.diskGiB)}
              {h.issues.map((issue) => (
                <div key={issue}>{issue}</div>
              ))}
            </>
          ) : (
            host.error?.message
          )
        }
      >
        <button
          className="outline"
          onClick={() => void host.refetch()}
          disabled={host.isFetching}
        >
          {t(strings.studioSettings.checkAgain)}{" "}
        </button>
      </Item>
      <p className="st-note">
        {t(
          strings.studioSettings
            .trainingStaysOnThisComputerProseStudioCanInspectP,
        )}{" "}
      </p>
      <ComputeProvider
        clients={clients}
        locale={document.documentElement.lang || "en"}
        startWith={location.hash === "#activity" ? [{ kind: "activity" }] : []}
        go={(place) => {
          if (place.to === "url") {
            if (/^https?:\/\//i.test(place.href))
              window.open(place.href, "_blank", "noopener");
            return;
          }
          if (!address) {
            setError(t(strings.studioSettings.computeManagerIsUnavailable));
            return;
          }
          window.open(
            address +
              (place.to === "computer"
                ? "/computers/" + encodeURIComponent(place.id)
                : pages[place.to]),
            "_blank",
            "noopener",
          );
        }}
      >
        <Panels />
      </ComputeProvider>
      {error && <p role="alert">{error}</p>}
      <h3>{t(strings.studioSettings.manageCompute)}</h3>
      <div className="row">
        <Jump to="credits">{t(strings.studioSettings.credits)}</Jump>
        {address && (
          <>
            <External href={address}>
              {t(strings.studioSettings.computers)}
            </External>
            <External href={address + "/costs"}>
              {t(strings.studioSettings.costs)}
            </External>
            <External href={address + "/accounts"}>
              {t(strings.studioSettings.providers)}
            </External>
          </>
        )}
      </div>
    </>
  );
}
function Panels() {
  const { t } = useTranslation();

  const { open } = useCompute();
  const [quoting, setQuoting] = useState(false);
  const computers = useComputers(),
    tasks = useTasks(),
    ended = useEnded();
  return (
    <>
      <div className="row">
        <button className="outline" onClick={() => open({ kind: "connect" })}>
          {t(strings.studioSettings.pairComputer)}{" "}
        </button>
        <button
          className="link"
          onClick={() => open({ kind: "sign-in", reason: "see" })}
        >
          {t(strings.studioSettings.ownerSignIn)}{" "}
        </button>
        <button className="link" onClick={() => open({ kind: "activity" })}>
          {t(strings.studioSettings.activity)}{" "}
        </button>
      </div>
      {computers.isPending && (
        <p role="status">{t(strings.studioSettings.lookingForComputers)}</p>
      )}
      {computers.error ? (
        <p role="alert">
          {t(strings.studioSettings.computeManagerUnavailable)}{" "}
          <button className="link" onClick={() => void computers.refetch()}>
            {t(strings.studioSettings.retry)}{" "}
          </button>
        </p>
      ) : (
        computers.data?.computers.map((c) => (
          <Item
            key={c.id}
            name={c.name}
            status={
              c.thisComputer
                ? t(strings.studioSettings.local)
                : t(strings.studioSettings.paired)
            }
            hint={c.hardware?.gpuName || c.hardware?.os}
          >
            <button
              className="outline"
              onClick={() => open({ kind: "peek", computerId: c.id })}
            >
              {t(strings.studioSettings.inspect)}{" "}
            </button>
          </Item>
        ))
      )}
      {computers.data && (
        <button className="outline" onClick={() => open({ kind: "plan" })}>
          {t(strings.studioSettings.explorePlans)}{" "}
        </button>
      )}
      <details onToggle={(e) => setQuoting(e.currentTarget.open)}>
        <summary>{t(strings.studioSettings.checkRental)}</summary>
        {quoting && <Quote />}
      </details>
      <h3>{t(strings.studioSettings.scheduledTasks)}</h3>
      {tasks.error ? (
        <p className="quiet">
          {t(strings.studioSettings.systemMonitorCouldNotLoadTasks)}
        </p>
      ) : tasks.data?.tasks.length === 0 ? (
        <p className="quiet">{t(strings.studioSettings.noUpcomingTasks)}</p>
      ) : (
        tasks.data?.tasks.map((task) => (
          <Item
            key={task.id}
            name={task.spec?.title || task.id}
            hint={task.computerName}
          >
            <button
              className="link"
              onClick={() => open({ kind: "task", id: task.id })}
            >
              {t(strings.studioSettings.details)}{" "}
            </button>
          </Item>
        ))
      )}
      <h3>{t(strings.studioSettings.rentalReceipts)}</h3>
      {ended.error ? (
        <p className="quiet">{t(strings.studioSettings.receiptsUnavailable)}</p>
      ) : ended.data?.receipts.length === 0 ? (
        <p className="quiet">{t(strings.studioSettings.noCompletedRentals)}</p>
      ) : (
        ended.data?.receipts.map((r) => (
          <Item key={r.rentalId} name={r.computerName} hint={r.providerName}>
            <button
              className="link"
              onClick={() => open({ kind: "receipt", rentalId: r.rentalId })}
            >
              {t(strings.studioSettings.receipt)}{" "}
            </button>
          </Item>
        ))
      )}
    </>
  );
}
