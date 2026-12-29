import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";
import {
  ArrowRight,
  Laptop,
  Monitor,
  RefreshCw,
  ShieldAlert,
  Smartphone,
} from "lucide-react";
import type { DeploymentProfile } from "../api/profiles";
import type { AvailableApp } from "./shops";
import {
  releaseInventory,
  suggestion,
  versionProblem,
  type Device,
  type Inventory,
} from "./releaseInventory";
import { Folio } from "./Folio";
import { PhasePauses } from "./PhasePauses";
import { getBuild, startBuild, type BuildPlan } from "./builds";
import { useAssignment } from "./useAssignment";
import "./planner.css";

const systems = [
  ["linux", "Linux", "linux", Monitor],
  ["windows", "Windows", "win", Monitor],
  ["macos", "macOS", "mac", Laptop],
  ["android", "Android", "play", Smartphone],
  ["ios", "iOS", "ios", Smartphone],
] as const;

type Props = {
  app: AvailableApp;
  profiles: DeploymentProfile[];
  back: () => void;
};

function defaults(profiles: DeploymentProfile[], devices: Device[]) {
  const shops = profiles.flatMap((p) => {
    const ids = p.settings?.opening_shops;
    return Array.isArray(ids)
      ? ids.filter((id): id is string => typeof id === "string")
      : [];
  });
  const saved = systems
    .filter(([, , shop]) => shops.includes(shop))
    .map(([id]) => id);
  if (saved.length) return saved;
  return [
    ...new Set(
      devices.filter((d) => d.status === "available").map((d) => d.platform),
    ),
  ];
}

function status(d: Device) {
  if (d.automatic) return "Emulator · Test after build";
  const kind =
    d.kind === "emulator"
      ? d.platform === "ios"
        ? "Simulator"
        : "Emulator"
      : "";
  const condition =
    d.status === "available"
      ? "Manual test"
      : d.status === "unreachable"
        ? "Offline"
        : d.status.charAt(0).toUpperCase() + d.status.slice(1);
  return [kind, condition].filter(Boolean).join(" · ");
}

export function Planner(props: Props) {
  const [params, navigate] = useSearchParams();
  const from = params.get("from");
  const previous = useQuery({
    queryKey: ["build", from],
    queryFn: () => getBuild(from ?? ""),
    enabled: !!from,
    retry: false,
  });
  if (from && previous.isPending)
    return (
      <p role="status" className="pg">
        Opening plan…
      </p>
    );
  if (from && (!previous.data || previous.data.scenario !== props.app.id)) {
    return (
      <section className="pg nar">
        <h1>Plan unavailable</h1>
        <button
          className="b"
          onClick={() => navigate({ page: "prepare", app: props.app.id })}
        >
          Start a new plan
        </button>
      </section>
    );
  }
  return (
    <Plan
      key={props.app.id + (from ?? "")}
      {...props}
      previous={from ? previous.data : undefined}
    />
  );
}

const names = (ids: string[]) =>
  systems.filter(([id]) => ids.includes(id)).map(([, name]) => name);
const toggle = (items: string[], id: string) =>
  items.includes(id) ? items.filter((i) => i !== id) : [...items, id];
type PlanProps = Props & { previous?: BuildPlan };
function selectedDevices(
  available: Device[],
  platforms: string[],
  changed: string[],
  previous?: BuildPlan,
) {
  // Preserve exclusions from the earlier build. New platforms still default to
  // all available devices, and stale selections cannot enter a new request.
  const omitted = available
    .filter((d) => {
      const excluded =
        !!previous?.platforms.includes(d.platform) &&
        !previous.devices[d.platform]?.includes(d.id);
      return excluded !== changed.includes(d.id);
    })
    .map((d) => d.id);
  const devices: Record<string, string[]> = {};
  for (const d of available) {
    if (
      platforms.includes(d.platform) &&
      d.status === "available" &&
      !omitted.includes(d.id)
    ) {
      (devices[d.platform] ??= []).push(d.id);
    }
  }
  return devices;
}
function usePlan({ app, profiles, previous }: PlanProps) {
  const [edited, edit] = useState(previous?.version);
  const [selection, select] = useState(previous?.platforms);
  const [changed, changeDevice] = useState<string[]>([]);

  const inventory = useQuery(releaseInventory(app.id));
  const build = useMutation({ mutationFn: startBuild });
  const info = inventory.data;
  const available = info?.devices ?? [];
  const version = edited ?? (info ? suggestion(info) : "");
  const platforms: string[] =
    selection ??
    defaults(
      profiles.filter((p) => p.scenario === app.id),
      available,
    );
  const devices = selectedDevices(available, platforms, changed, previous);
  const problem = versionProblem(version, info);
  const gaps = platforms.filter((id) => !devices[id]?.length);
  const busy = inventory.isFetching || build.isPending;
  const refresh = (
    <button
      className="planner-refresh"
      aria-label="Refresh devices"
      title="Refresh devices"
      disabled={busy}
      onClick={() => {
        if (info) select(platforms);
        build.reset();
        void inventory.refetch();
      }}
    >
      <RefreshCw size={16} />
    </button>
  );

  return {
    app,
    inventory,
    info,
    build,
    available,
    platforms,
    select,
    devices,
    gaps,
    changed,
    changeDevice,
    version,
    edit,
    problem,
    refresh,
    busy,
  };
}

type PlanState = ReturnType<typeof usePlan>;

function Plan(props: PlanProps) {
  const plan = usePlan(props);
  const { app, back } = props;
  const { platforms, gaps, inventory, info, refresh } = plan;
  return (
    <Folio
      page="app"
      title={app.name}
      sub={
        app.brand
          ? "Downloads for " + app.brand
          : "Desktop and mobile downloads"
      }
      back={back}
      backLabel="Deploy"
      count={platforms.length}
      stub={
        <div className="stub" aria-live="polite">
          <b>{platforms.length} selected</b>
          <span>{platforms.length - gaps.length} testable</span>
        </div>
      }
    >
      {inventory.isPending && (
        <p role="status">Checking versions and devices…</p>
      )}
      {inventory.error && (
        <div className="dnotice" role="alert">
          {inventory.error.message}
          {!info && refresh}
        </div>
      )}
      {info && (
        <>
          <Edition {...plan} info={info} />
          <Choices {...plan} info={info} />
          <PhasePauses app={app.id} />
        </>
      )}

      <Actions {...plan} />
    </Folio>
  );
}

function Edition({
  info,
  build,
  problem,
  version,
  edit,
}: PlanState & { info: Inventory }) {
  return (
    <>
      {" "}
      <div className="edition">
        <div>
          <h2>Release version</h2>
          <small>
            {info.history_unavailable
              ? "Release history unavailable"
              : info.previous
                ? "Previous · " + info.previous
                : "Project · " + (info.version || "No version")}
          </small>
        </div>
        <input
          aria-label="Release version"
          maxLength={64}
          aria-invalid={!!problem}
          style={{ width: 112 }}
          value={version}
          disabled={build.isPending}
          onChange={(event) => edit(event.target.value)}
        />
      </div>
      {problem && <small role="alert">{problem}</small>}
    </>
  );
}

function Choices({
  refresh,
  platforms,
  available,
  devices,
  build,
  select,
  info,
  changeDevice,
  changed,
  gaps,
}: PlanState & { info: Inventory }) {
  const [expanded, expand] = useState<string[]>([]);
  return (
    <>
      {" "}
      <div className="legend">
        <b>Build for</b>
        <b>Test on {refresh}</b>
      </div>
      {systems.map(([id, name, , Icon]) => {
        const enabled = platforms.includes(id);
        const rows = available
          .filter((d) => d.platform === id)
          .sort(
            (a, b) =>
              Number(b.status === "available") -
                Number(a.status === "available") ||
              Number(b.kind === "emulator") - Number(a.kind === "emulator"),
          );
        const open = expanded.includes(id);
        const choices = open ? rows : rows.slice(0, 1);
        const more = rows.length - 1;
        const hiddenCount = rows
          .slice(1)
          .filter((d) => devices[id]?.includes(d.id)).length;
        return (
          <div className={"device " + (enabled ? "picked" : "")} key={id}>
            <label>
              <input
                type="checkbox"
                checked={enabled}
                disabled={build.isPending}
                onChange={() => select(toggle(platforms, id))}
              />
              <Icon size={20} />
              {name}
            </label>
            {!rows.length && (
              <label>
                <input
                  type="checkbox"
                  className="switch"
                  disabled
                  checked={false}
                  readOnly
                  aria-label={"Test on " + name}
                />
                <span>
                  No device
                  <small>
                    {info.inventory_unavailable ? "Unknown" : "Disconnected"}
                  </small>
                </span>
              </label>
            )}
            {choices.map((d) => (
              <label className="planner-choice" key={d.id}>
                <input
                  className="switch"
                  type="checkbox"
                  aria-label={"Test on " + d.name}
                  disabled={
                    !enabled || d.status !== "available" || build.isPending
                  }
                  checked={devices[id]?.includes(d.id) ?? false}
                  onChange={() => changeDevice(toggle(changed, d.id))}
                />
                <span>
                  {d.name}
                  <small>{status(d)}</small>
                </span>
              </label>
            ))}
            {more > 0 && (
              <button
                className="planner-more"
                aria-expanded={open}
                onClick={() => expand(toggle(expanded, id))}
              >
                {open
                  ? "Show fewer"
                  : "+ " +
                    String(more) +
                    " more" +
                    (hiddenCount
                      ? " · " + String(hiddenCount) + " selected"
                      : "")}
              </button>
            )}
          </div>
        );
      })}
      {info.inventory_unavailable && (
        <p role="status">
          Device Control is unavailable. Refresh to check connected devices.
        </p>
      )}
      {gaps.length > 0 && (
        <div className="dnotice" role="status">
          <ShieldAlert size={20} />
          <span>
            No device test for {names(gaps).join(", ")}. Review before
            publishing.
          </span>
        </div>
      )}
    </>
  );
}

function Actions({
  build,
  busy,
  app,
  platforms,
  devices,
  info,
  problem,
  inventory,
  version,
  gaps,
}: PlanState) {
  const [, navigate] = useSearchParams();
  const assign = useAssignment(app.id);
  return (
    <>
      {" "}
      {build.error && (
        <div role="alert" className="dnotice">
          {build.error.message}
        </div>
      )}
      <div className="dbtn">
        <button
          className="b pri"
          disabled={
            busy || !platforms.length || !info || !!inventory.error || !!problem
          }
          onClick={() =>
            build.mutate(
              { scenario: app.id, version, platforms, devices },
              {
                onSuccess: (result) =>
                  navigate({ page: "building", id: result.id }),
              },
            )
          }
        >
          {build.isPending
            ? "Starting…"
            : "Build " +
              String(platforms.length) +
              " " +
              (platforms.length === 1 ? "target" : "targets")}
          <ArrowRight size={17} />
        </button>
        <button
          className="b"
          disabled={build.isPending}
          onClick={() =>
            assign("Prepare " + app.name + " " + version, [
              "Check package readiness",
              ...names(platforms).map((name) => "Test " + name),
              ...names(gaps).map((name) => "Find a test device for " + name),
            ])
          }
        >
          Ask an agent
        </button>
        <button
          className="b"
          disabled={build.isPending}
          onClick={() => navigate({ page: "stores", app: app.id })}
        >
          Store setup
        </button>
        <button
          className="b"
          disabled={build.isPending}
          onClick={() => navigate({ page: "deploy", pick: app.id })}
        >
          More destinations
        </button>
      </div>
    </>
  );
}
