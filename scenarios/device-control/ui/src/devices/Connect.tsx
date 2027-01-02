import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Globe } from "lucide-react";
import { ConnectionArt } from "./ConnectionArt";
import { CapacityOffers } from "./Capacity";
import { useNavigate } from "react-router-dom";

import {
  connectDevice,
  discoverDevices,
  onboardNetwork,
  listDevices,
  refreshDevices,
  type Device,
} from "../api/deviceControl";
import {
  boot,
  detailPath,
  emulators,
  openBrowser,
  surfacesKey,
  useSurfaces,
  type Emulator,
  type BrowserProvider,
  hostedLimit
} from "../api/surfaces";
import { HostChecks, HostStatus } from "./HostChecks";
import { HostComponents } from "./HostComponents";
import { DeviceStatus } from "./status/DeviceStatus";
import { WirelessPairing } from "./status/WirelessPairing";
import { situationFromReport } from "./status/situation";
import { PairTV } from "./PairTV";
import { browserUnavailable, connectionName, discoveryTarget, displayLabel } from "./identity";
import { ChromeSetup } from "./ChromeSetup";
import { ControllerSetup } from "./ControllerSetup";
import { DeviceTypeSetup } from "./DeviceTypeSetup";
import { DesktopSetup, LocalDesktop } from "./DesktopSetup";
import { GuestSetup } from "./Guest";
import { Failure, Loading, Sheet } from "../components/Feedback";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { useOperatorScope } from "../app/operator";

const choices = ["controller", "browser", "desktop", "android", "ios", "tv", "emulator", "custom"] as const;
export type ConnectionKind = (typeof choices)[number] | "chrome";
type Step = ConnectionKind | "browser-managed" | "browser-cloud" | "choose" | "local";

type Open = (id: string) => void;

function BrowserChooser({
  onChrome,
  onManaged,
  onCloud,
}: {
  onChrome: () => void;
  onManaged: () => void;
  onCloud: () => void;
}) {
  const { t } = useTranslation();
  const { data } = useSurfaces();
  const cloud = !!hostedLimit(data);
  return (
    <div className="stack browser-chooser">
      <ConnectionArt kind="browser" />
      <div className="browser-chooser-copy">
        <strong>{t(strings.connect.browserChooseTitle)}</strong>
        <p>{t(strings.connect.browserChooseLead)}</p>
      </div>
      <div className="connect-grid browser-options">
        <button
          type="button"
          className="choice"
          aria-label={t(strings.connect.chrome)}
          onClick={onChrome}
        >
          <ConnectionArt kind="chrome" compact />
          <span>
            <strong>{t(strings.connect.chrome)}</strong>
            <small>{t(strings.connect.chromeHint)}</small>
          </span>
        </button>
        <button
          type="button"
          className="choice"
          aria-label={t(strings.connect.virtual)}
          onClick={onManaged}
        >
          <ConnectionArt kind="browser" compact />
          <span>
            <strong>{t(strings.connect.virtual)}</strong>
            <small>{t(strings.connect.browserHint)}</small>
          </span>
        </button>
        {cloud && (
          <button
            type="button"
            className="choice"
            aria-label={t(strings.connect.cloud)}
            onClick={onCloud}
          >
            <ConnectionArt kind="browser" compact />
            <span>
              <strong>{t(strings.connect.cloud)}</strong>
              <small>{t(strings.connect.cloudHint)}</small>
            </span>
          </button>
        )}
      </div>
    </div>
  );
}

function BrowserSetup({
  open,
  initialProvider,
  fixedProvider = false,
}: {
  open: Open;
  initialProvider: BrowserProvider;
  fixedProvider?: boolean;
}) {
  return <NewBrowser open={open} initialProvider={initialProvider} fixedProvider={fixedProvider} />;
}

function NewBrowser({
  open,
  initialProvider,
  fixedProvider,
}: {
  open: Open;
  initialProvider: BrowserProvider;
  fixedProvider: boolean;
}) {
  const { t } = useTranslation();
  const { data, refetch } = useSurfaces();
  const query = useQueryClient();
  const [name, setName] = useState("");
  const [provider, setProvider] = useState<BrowserProvider>(initialProvider);
  const [approved, setApproved] = useState<string>();
  const offer = data?.browserbase;
  const generation = offer?.approval_id;
  const seconds = offer?.max_seconds;
  const available = !!hostedLimit(data);
  const cloud = provider === "browserbase";
  const review = available ? String(generation) + "/" + String(seconds) : undefined;
  const disabled = cloud && (!name.trim() || !review || approved !== review);
  const last = useRef<{ name: string; key: string; provider: BrowserProvider; review?: string }>();
  const create = useMutation({
    mutationFn: () => {
      // Creation commits the profile before opening the driver. Repeating the
      // same request after a dropped response must not allocate a second one.
      const paid = cloud ? review : undefined;
      if (last.current?.name !== name || last.current.provider !== provider || last.current.review !== paid)
        last.current = { name, provider, review: paid, key: crypto.randomUUID() };
      return openBrowser(
        name,
        last.current.key,
        provider,
        cloud && generation && seconds && review && approved === review
          ? { approved: true, approval_id: generation, max_seconds: seconds }
          : undefined,
      );
    },
    onSettled: () => {
      setApproved(undefined);
      void query.invalidateQueries({ queryKey: surfacesKey });
    },
  });
  if (data?.browser_available === false)
    return (
      <div className="stack">
        <p>{t(browserUnavailable(data))}</p>
        <button onClick={() => void refetch()}>{t(strings.common.retry)}</button>
      </div>
    );
  return (
    <form
      className="stack"
      onSubmit={(event) => {
        event.preventDefault();
        if (!create.isPending && !disabled)
          create.mutate(undefined, { onSuccess: (surface) => open(surface.id) });
      }}
    >
      {!fixedProvider && <ConnectionArt kind="browser" />}
      {!fixedProvider && (available || cloud) && (
        <label className="field">
          {t(strings.connect.provider)}
          <select
            disabled={create.isPending}
            value={provider}
            onChange={(event) => {
              setProvider(event.target.value === "browserbase" ? "browserbase" : "managed");
              setApproved(undefined);
              create.reset();
            }}
          >
            <option value="managed">{t(strings.connect.managed)}</option>
            <option value="browserbase" disabled={!available}>
              {t(strings.connect.cloud)}
            </option>
          </select>
        </label>
      )}
      <p>
        {t(
          !cloud
            ? strings.connect.browserDefaultHint
            : available
              ? strings.connect.cloudRisk
              : strings.settings.hostedStale,
        )}
      </p>
      {cloud && available && (
        <strong>
          {t(strings.settings.hostedBudget, {
            account: offer?.connection_id ?? t(strings.settings.hostedDeployment),
            seconds,
          })}
        </strong>
      )}
      <label className="field">
        {t(strings.connect.browserName)}
        <input
          autoComplete="off"
          maxLength={80}
          value={name}
          disabled={create.isPending}
          required={cloud}
          onChange={(event) => {
            setName(event.target.value);
            if (cloud) setApproved(undefined);
            if (create.isError) create.reset();
          }}
        />
      </label>
      {cloud ? (
        <label className="row">
          <input
            required
            type="checkbox"
            checked={!!review && approved === review}
            disabled={create.isPending || !review}
            onChange={(event) => setApproved(event.target.checked ? review : undefined)}
          />
          {t(strings.connect.cloudApproval)}
        </label>
      ) : (
        <small>{t(strings.connect.browserAccess)}</small>
      )}
      <Failure error={create.error} />
      <button
        className="primary"
        data-testid={selectors.pages.openBrowser}
        disabled={create.isPending || disabled}
      >
        <Globe size={18} aria-hidden />
        {t(
          create.isPending
            ? strings.common.loading
            : cloud
              ? strings.connect.cloudButton
              : name.trim()
                ? strings.connect.create
                : strings.connect.default,
        )}
      </button>
    </form>
  );
}

function EmulatorSetup({ open }: { open: Open }) {
  const { t } = useTranslation();
  const [inspectSaved, setInspectSaved] = useState(false);
  return (
    <div className="stack">
      <ConnectionArt kind="emulator" />
      <GuestSetup open={open} />
      <details
        onToggle={(event) => {
          if (event.currentTarget.open) setInspectSaved(true);
        }}
      >
        <summary>{t(strings.guest.saved)}</summary>
        {inspectSaved && <SavedEmulators open={open} />}
      </details>
    </div>
  );
}

function SavedEmulators({ open }: { open: Open }) {
  const { t } = useTranslation();
  const [profile, setProfile] = useState<Emulator>();
  const list = useQuery({
    queryKey: ["emulators"],
    queryFn: ({ signal }) => emulators(signal),
    retry: false,
  });
  const start = useMutation({
    mutationFn: (item: Emulator) => boot(item.id, "POST"),
    onSuccess: (_, item) => setProfile(item),
  });
  const status = useQuery({
    queryKey: ["boot", profile?.id, start.submittedAt],
    enabled: !!profile && start.data?.state === "starting",
    queryFn: ({ signal }) => boot(profile?.id ?? "", "GET", signal),
    refetchInterval: ({ state }) =>
      state.error || (state.data && state.data.state !== "starting") ? false : 1500,
    retry: 1,
  });
  const result = status.data ?? start.data;

  if (list.isLoading) return <Loading />;
  return (
    <div className="stack">
      <Failure error={list.error} retry={() => void list.refetch()} />
      {list.isSuccess && !list.data.emulators?.length && (
        <>
          <p className="muted">{t(strings.connect.idle)}</p>
          <button onClick={() => void list.refetch()}>{t(strings.common.refresh)}</button>
        </>
      )}
      {profile ? (
        <>
          <Failure error={status.error} retry={() => void status.refetch()} />
          {result?.state === "starting" && !status.error && (
            <Loading>{t(strings.connect.booting, { name: profile.name })}</Loading>
          )}
          {result?.state === "ready" && result.target ? (
            <>
              <strong>{t(strings.connect.bootReady)}</strong>
              <button
                className="primary"
                onClick={() => {
                  if (result.target) open(result.target.id);
                }}
              >
                {t(strings.inventory.open)}
              </button>
            </>
          ) : (
            result?.state === "failed" && (
              <>
                <p role="alert">{t(strings.connect.bootFailed)}</p>
                <button
                  onClick={() => {
                    setProfile(undefined);
                    start.reset();
                  }}
                >
                  {t(strings.common.retry)}
                </button>
              </>
            )
          )}
        </>
      ) : (
        (list.data?.emulators ?? []).map((item) => (
          <div className="row" key={item.id}>
            <strong className="grow">{item.name}</strong>
            <button disabled={start.isPending} onClick={() => start.mutate(item)}>
              {t(strings.connect.boot)}
            </button>
          </div>
        ))
      )}
      <Failure error={start.error} />
      <small>{t(strings.connect.bootHint)}</small>
    </div>
  );
}

function castReady(device?: Device) {
  return device?.transports?.some(
    (route) => route.transport_kind === "cast" && route.health === "available",
  );
}

function Discovery({ open, owner }: { open: Open; owner: string }) {
  const { t } = useTranslation();
  const query = useQueryClient();
  const { data } = useSurfaces();
  const [repeat, setRepeat] = useState(false);
  const [pairing, setPairing] = useState("");
  const repeating = !!owner && repeat && !pairing;
  // This opt-in belongs to one visible chooser and operator. Never resume
  // it automatically on another login, page load or browser history restore.
  const scan = useQuery({
    queryKey: ["nearby", owner],
    queryFn: ({ signal }) => discoverDevices(signal),
    enabled: repeating,
    refetchInterval: repeating ? 60_000 : false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    gcTime: 0,
    retry: false,
  });
  useEffect(() => {
    function stop() {
      setRepeat(false);
      void query.cancelQueries({ queryKey: ["nearby", owner] });
    }
    function changed() {
      if (document.hidden) stop();
    }
    if (pairing) stop();
    document.addEventListener("visibilitychange", changed);
    window.addEventListener("pagehide", stop);
    return () => {
      document.removeEventListener("visibilitychange", changed);
      window.removeEventListener("pagehide", stop);
    };
  }, [owner, query, pairing]);
  const [paired, setPaired] = useState("");
  const refresh = useMutation({
    gcTime: 0,
    mutationFn: (id: string) => refreshDevices("google-tv", id),
    onSuccess: () => query.invalidateQueries({ queryKey: surfacesKey }),
  });
  function select(id: string, cast: boolean) {
    refresh.mutate(id, {
      onSuccess: ({ devices }) => {
        const receiver = devices[0];
        if (cast && devices.length === 1 && receiver && castReady(receiver)) open(receiver.id);
      },
    });
  }
  const { services = [], reason, report } = scan.data ?? {};
  return (
    <section className="stack" data-testid={selectors.pages.discovery}>
      {!scan.isSuccess && <ConnectionArt kind="tv" />}
      <p>{t(strings.connect.tvSteps)}</p>
      <button
        className="primary"
        onClick={() => {
          setPaired("");
          void scan.refetch();
        }}
        disabled={!!pairing || scan.isFetching || refresh.isPending}
      >
        {t(strings.connect.scan)}
      </button>
      {owner && (
        <label className="row">
          <input
            type="checkbox"
            disabled={!!pairing}
            checked={repeating}
            onChange={(event) => {
              setRepeat(event.target.checked);
              if (!event.target.checked) void query.cancelQueries({ queryKey: ["nearby", owner] });
            }}
          />
          {t(strings.connect.repeatSearch)}
        </label>
      )}
      {scan.isFetching && <Loading />}
      {paired && <p role="status">{t(strings.connect.paired)}</p>}
      <Failure error={scan.error ?? refresh.error ?? reason} />
      {scan.isSuccess && !services?.length && <p>{t(strings.connect.notFound)}</p>}
      <div data-testid={selectors.pages.discoveryList}>
        {(services ?? []).map((service) => {
          const known = discoveryTarget(data?.surfaces ?? [], service);
          const cast = service.transport_kind === "cast";
          const label =
            displayLabel(service.name) ||
            displayLabel(service.model) ||
            connectionName(service) ||
            t(strings.connect.tv);
          const info = [displayLabel(service.model), connectionName(service)]
            .filter((item) => !!item && item !== label)
            .join(" · ");
          return (
            <div
              className="item stack tight"
              key={JSON.stringify([service.id, service.strategy_id, service.endpoint])}
            >
              <strong>{label}</strong>
              {info && <small>{info}</small>}
              {cast && <small>{t(strings.connect.castHint)}</small>}
              {pairing && pairing !== service.id ? null : !cast &&
                service.pairing_available &&
                !service.paired &&
                paired !== service.id ? (
                <PairTV
                  device={service.id}
                  onPairing={setPairing}
                  done={() => {
                    setPaired(service.id);
                    refresh.mutate(service.id);
                  }}
                />
              ) : known && (!cast || (known.availability === "ready" && castReady(known.device))) ? (
                <button onClick={() => open(known.id)}>{t(strings.inventory.open)}</button>
              ) : (
                <button disabled={refresh.isPending} onClick={() => select(service.id, cast)}>
                  {t(known ? strings.common.reconnect : strings.connect.addDevice)}
                </button>
              )}
            </div>
          );
        })}
      </div>
      {report && !paired && <HostChecks report={report} collapsible />}
      {scan.isSuccess && <HostComponents compact />}
      <NetworkSetup open={open} />
    </section>
  );
}

function NetworkSetup({ open }: { open: Open }) {
  const { t } = useTranslation();
  const add = useMutation({
    mutationFn: onboardNetwork,
    onSuccess: ({ device }) => open(device.id),
  });
  return (
    <details>
      <summary>{t(strings.connect.wireless)}</summary>
      <form
        className="stack"
        onSubmit={(event) => {
          event.preventDefault();
          const value = new FormData(event.currentTarget).get("address");
          const address = typeof value === "string" ? value.trim() : "";
          if (address && !add.isPending) add.mutate(address);
        }}
      >
        <p>{t(strings.connect.endpointHint)}</p>
        <label className="field">
          {t(strings.connect.endpoint)}
          <input
            dir="ltr"
            name="address"
            maxLength={255}
            required
            autoComplete="off"
            placeholder="192.168.1.20:5555"
          />
        </label>
        <Failure error={add.error} />
        <button disabled={add.isPending}>{t(strings.common.connect)}</button>
      </form>
    </details>
  );
}

function DeviceSetup({
  choice,
  open,
  initialSimulator,
}: {
  choice: "android" | "ios";
  initialSimulator: boolean;
  open: Open;
}) {
  const { t } = useTranslation();
  const [simulator, setSimulator] = useState(initialSimulator);
  const query = useQueryClient();
  const probe = useMutation({
    mutationFn: async () => {
      const report = await connectDevice(choice === "ios" && simulator ? "ios-simulator" : choice);
      const { devices } =
        choice === "ios" ? await refreshDevices(simulator ? "ios-simulator" : "ios") : await listDevices();
      const matches = (device: Device) => device.onboarding_kind === report.kind;
      return { report, devices: (devices ?? []).filter(matches) };
    },
    onSettled: () => query.invalidateQueries({ queryKey: surfacesKey }),
  });
  const situation = choice === "android" ? situationFromReport(probe.data?.report) : null;
  return (
    <div className="stack">
      {choice === "ios" && (
        <div role="group" aria-label={t(strings.connect.ios)} className="connection-options">
          {[false, true].map((isSimulator) => (
            <button
              key={String(isSimulator)}
              type="button"
              aria-pressed={simulator === isSimulator}
              disabled={probe.isPending}
              onClick={() => {
                if (isSimulator === simulator) return;
                setSimulator(isSimulator);
                probe.reset();
              }}
            >
              {t(isSimulator ? strings.connect.iosSimulator : strings.connect.ios)}
            </button>
          ))}
        </div>
      )}
      {!probe.data && <ConnectionArt kind={choice} />}
      {choice === "android" ? (
        situation ? null : (
          <>
            <ol className="setup-steps">
              <li>{t(strings.connect.androidUSB)}</li>
              <li>{t(strings.connect.androidSteps)}</li>
              <li>{t(strings.connect.androidApprove)}</li>
            </ol>
            <details className="setup-hint">
              <summary>{t(strings.connect.developerHelp)}</summary>
              <p>{t(strings.connect.developerSteps)}</p>
            </details>
            <small>{t(strings.connect.androidScope)}</small>
          </>
        )
      ) : simulator ? (
        <p>{t(strings.connect.simulatorSteps)}</p>
      ) : (
        <>
          <ol className="setup-steps">
            <li>{t(strings.connect.appleCable)}</li>
            <li>{t(strings.connect.appleTrust)}</li>
          </ol>
          <details className="setup-hint">
            <summary>{t(strings.connect.appleTools)}</summary>
            <p>{t(strings.connect.iosSteps)}</p>
          </details>
        </>
      )}
      {choice === "android" && <NetworkSetup open={open} />}
      {choice === "android" && situation ? (
        <DeviceStatus
          situation={situation}
          subject={t(strings.connect.android)}
          defaultOpen
          onAction={() => probe.mutate()}
          onPaired={() => probe.mutate()}
        />
      ) : (
        <button
          className="primary"
          data-testid={selectors.pages.reprobe}
          disabled={probe.isPending}
          onClick={() => probe.mutate()}
        >
          {t(probe.isPending ? strings.common.loading : strings.connect.check)}
        </button>
      )}
      {/* Wireless debugging needs a one-time pairing regardless of which phone
          already satisfies the host-scoped ladder, so the step is always here. */}
      {choice === "android" && situation?.id !== "pair" && (
        <WirelessPairing onPaired={() => probe.mutate()} />
      )}
      <Failure error={probe.error} />
      {probe.data?.devices.map((device) => (
        <button key={device.id} onClick={() => open(device.id)}>
          {displayLabel(device.name) || displayLabel(device.model) || t(strings.connect[choice])} ·{" "}
          <HostStatus value={device.status} />
        </button>
      ))}
      {probe.data?.report && !situation && <HostChecks report={probe.data.report} />}
    </div>
  );
}

export function Connect({
  initial,
  close,
  initialSimulator = false,
  initialProvider = "managed",
  chrome = false,
}: {
  initial: ConnectionKind | "choose";
  close: () => void;
  initialSimulator?: boolean;
  initialProvider?: BrowserProvider;
  chrome?: boolean;
}) {
  const { t } = useTranslation();
  const [choice, setChoice] = useState<Step>(
    chrome ? "chrome" : initial === "browser" && initialProvider === "browserbase" ? "browser-cloud" : initial,
  );
  const owner = useOperatorScope();
  const query = useQueryClient();
  const navigate = useNavigate();
  const open: Open = (id) => {
    void query.invalidateQueries({ queryKey: surfacesKey });
    navigate(detailPath(id));
  };
  const browserBack = choice === "chrome" || choice === "browser-managed" || choice === "browser-cloud";
  const title =
    choice === "local"
      ? strings.computers.here
      : choice === "browser-managed"
        ? strings.connect.virtual
        : choice === "browser-cloud"
          ? strings.connect.cloud
          : strings.connect[choice];
  return (
    <Sheet
      title={t(title)}
      close={close}
      back={
        choice === "choose"
          ? undefined
          : browserBack
            ? () => setChoice("browser")
            : () => setChoice(choice === "local" ? "desktop" : "choose")
      }
    >
      {choice === "choose" ? (
        <div className="stack">
          <div className="connect-grid">
            {choices.map((id) => (
              <button
                key={id}
                type="button"
                className="choice"
                data-testid={
                  id === "android"
                    ? selectors.pages.chooseAndroid
                    : id === "browser"
                      ? selectors.pages.chooseBrowser
                      : id === "emulator"
                        ? selectors.pages.chooseEmulator
                        : id === "controller"
                          ? "connect-controller"
                          : id === "custom"
                            ? "connect-custom"
                            : undefined
                }
                onClick={() => setChoice(id)}
              >
                <ConnectionArt kind={id} compact />
                <span>
                  <strong>{t(strings.connect[id])}</strong>
                  <small>{t(strings.connect[`${id}Hint` as const])}</small>
                </span>
              </button>
            ))}
          </div>
          <CapacityOffers close={close} />
        </div>
      ) : choice === "browser" ? (
        <BrowserChooser
          onChrome={() => setChoice("chrome")}
          onManaged={() => setChoice("browser-managed")}
          onCloud={() => setChoice("browser-cloud")}
        />
      ) : choice === "browser-managed" ? (
        <BrowserSetup open={open} initialProvider={initialProvider} fixedProvider />
      ) : choice === "browser-cloud" ? (
        <BrowserSetup open={open} initialProvider="browserbase" fixedProvider />
      ) : choice === "chrome" ? (
        <ChromeSetup open={open} />
      ) : choice === "emulator" ? (
        <EmulatorSetup open={open} />
      ) : choice === "tv" ? (
        <Discovery key={owner} owner={owner} open={open} />
      ) : choice === "desktop" ? (
        <DesktopSetup key={owner} local={() => setChoice("local")} />
      ) : choice === "local" ? (
        <LocalDesktop open={open} />
      ) : choice === "controller" ? (
        <ControllerSetup
          close={close}
          onLive={() => {
            close();
            navigate("/live");
          }}
        />
      ) : choice === "custom" ? (
        <DeviceTypeSetup close={close} />
      ) : (
        <DeviceSetup key={choice} choice={choice} open={open} initialSimulator={initialSimulator} />
      )}
    </Sheet>
  );
}
