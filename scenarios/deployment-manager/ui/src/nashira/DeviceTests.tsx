import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Monitor, Smartphone } from "lucide-react";
import { request } from "./shops";
import { releaseInventory, type Device } from "./releaseInventory";
import type { Build, BuildTrack } from "./builds";

type Props = { run: Build; track: BuildTrack; hash: string };
type Action =
  "confirm-offline-launch" | boolean | "confirm-temporary-test" | "refresh";

export function DeviceTests(props: Props) {
  const { run, track } = props;
  const devices = run.devices[track.id] ?? [];
  const inventory = useQuery({
    ...releaseInventory(run.scenario),
    enabled: track.id === "android" && devices.length > 0,
  });
  if (!devices.length) return null;
  return (
    <div>
      {devices.map((device) => (
        <DeviceTest
          key={device}
          {...props}
          device={device}
          target={inventory.data?.devices.find((d) => d.id === device)}
        />
      ))}
      {inventory.error && track.id === "android" && (
        <small>
          Device inventory unavailable. You can report a manual check.
        </small>
      )}
    </div>
  );
}

type DeviceProps = Props & { device: string; target?: Device };

function useDeviceCheck({ run, track, hash, device }: DeviceProps) {
  const client = useQueryClient();
  const [confirming, confirm] = useState(false);
  const prior = track.reports?.find((r) => r.device === device);
  const pending = track.emulator_runs?.[device];
  const { mutate, isPending, error } = useMutation({
    mutationFn: (action: Action) => {
      const path = "builds/" + encodeURIComponent(run.id);
      const input = { device, sha256: hash };
      return typeof action === "boolean"
        ? request<Build>(path + "/devices/" + track.id, {
            ...input,
            passed: action,
          })
        : request<Build>(
            path +
              (action === "confirm-offline-launch"
                ? "/linux-launch"
                : "/emulator"),
            { ...input, action },
          );
    },
    onSuccess: (updated) => {
      client.setQueryData(["build", run.id], updated);
      confirm(false);
    },
    onError: () => confirm(false),
  });
  // Reopening saved results only refreshes the producer's existing run.
  useEffect(() => {
    if (!pending || prior || isPending || error) return;
    const timer = window.setTimeout(() => mutate("refresh"), 3000);
    return () => window.clearTimeout(timer);
  }, [pending, prior, isPending, error, mutate]);
  return { mutate, confirm, isPending, error, prior, pending, confirming };
}

function DeviceTest(props: DeviceProps) {
  const { hash, device } = props;
  const { mutate, confirm, isPending, error, prior, pending, confirming } =
    useDeviceCheck(props);
  const { linux, automatic, name } = deviceLabel(props);
  return (
    <div className="build-device">
      <b>{name}</b>
      {prior ? (
        <TestReport prior={prior} />
      ) : !hash ? (
        <span>File digest unavailable. Device checks pending.</span>
      ) : pending ? (
        <PendingCheck
          pending={pending}
          error={error}
          isPending={isPending}
          refresh={() => mutate("refresh")}
        />
      ) : confirming ? (
        <>
          <p>
            {linux
              ? "Open this AppImage in an isolated session on the build computer, without network access. This checks startup only."
              : "Use only a dedicated test emulator. Device Control installs this package temporarily, records the test, checks launch and resume, then verifies removal."}
          </p>
          <small style={{ overflowWrap: "anywhere" }}>
            {device} · Package {hash.slice(0, 12)}
          </small>
          <button
            className="b pri"
            disabled={isPending}
            onClick={() =>
              mutate(
                linux ? "confirm-offline-launch" : "confirm-temporary-test",
              )
            }
          >
            {isPending
              ? "Starting…"
              : linux
                ? "Run offline check"
                : "Install and test"}
          </button>
          <button
            className="b"
            disabled={isPending}
            onClick={() => confirm(false)}
          >
            Cancel
          </button>
        </>
      ) : (
        <>
          {automatic && (
            <button
              className="b pri"
              disabled={isPending}
              onClick={() => confirm(true)}
            >
              {linux ? (
                <>
                  <Monitor size={18} />
                  Check offline launch
                </>
              ) : (
                <>
                  <Smartphone size={18} />
                  Test on emulator
                </>
              )}
            </button>
          )}
          <span>Device checks pending. Did this file install and open?</span>
          <button
            className="b"
            disabled={isPending}
            onClick={() => mutate(true)}
          >
            Yes
          </button>
          <button
            className="b"
            disabled={isPending}
            onClick={() => mutate(false)}
          >
            No
          </button>
        </>
      )}
      {error && <p role="alert">{error.message}</p>}
    </div>
  );
}

function TestReport({
  prior,
}: {
  prior: NonNullable<BuildTrack["reports"]>[number];
}) {
  return (
    <>
      <span>
        {prior.method === "offline-launch"
          ? "Offline startup passed"
          : prior.run_id
            ? prior.passed
              ? "Emulator checks passed"
              : "Emulator checks did not pass"
            : prior.passed
              ? "Installed and opened"
              : "Install or launch failed"}
      </span>
      {prior.run_id && (
        <small style={{ overflowWrap: "anywhere" }}>
          Android test · {prior.run_id}
        </small>
      )}
    </>
  );
}

function PendingCheck({
  pending,
  error,
  isPending,
  refresh,
}: {
  pending: string;
  error: Error | null;
  isPending: boolean;
  refresh: () => void;
}) {
  return (
    <>
      {!error && <span role="status">Testing on the emulator…</span>}
      {error && (
        <button className="b" disabled={isPending} onClick={refresh}>
          Refresh result
        </button>
      )}
      <small style={{ overflowWrap: "anywhere" }}>
        Android test · {pending}
      </small>
    </>
  );
}

function deviceLabel({ run, track, target, device }: DeviceProps) {
  const linux =
    run.scenario === "web-console" &&
    track.id === "linux" &&
    track.target === "linux-amd64" &&
    device === "local";
  const automatic = linux || (track.id === "android" && target?.automatic);
  const name = device === "local" ? "This computer" : target?.name || device;
  return { linux, automatic, name };
}
