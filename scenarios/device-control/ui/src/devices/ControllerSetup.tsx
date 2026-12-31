import { useCallback, useEffect, useRef, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Gamepad2 } from "lucide-react";

import {
  bluetoothDevices,
  bluetoothKeys,
  bluetoothStatus,
  pairBluetoothDevice,
  startBluetoothDiscovery,
  stopBluetoothDiscovery,
  type BluetoothDevice,
} from "../api/bluetooth";
import { saveDevice, updatePreferences, usePreferences } from "../app/preferences";
import { Failure, Loading } from "../components/Feedback";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { StatusGlyph } from "./status/StatusGlyph";
import { ConnectionArt } from "./ConnectionArt";
import { ControllerArt } from "./ControllerArt";

type Family = "xbox" | "playstation" | "switch" | "other";

// A closed sheet stops discovery promptly; a StrictMode remount reuses the
// same short grace window instead of stopping the fresh scan.
let openSheets = 0;
let stopTimer: ReturnType<typeof setTimeout> | undefined;

const families: Family[] = ["xbox", "playstation", "switch", "other"];

function deviceName(device: BluetoothDevice, unnamed: string) {
  return device.name || device.alias || (device.controller ? unnamed : device.address);
}

function signalKey(rssi?: number) {
  if (rssi === undefined) return strings.controller.nearby;
  if (rssi > -60) return strings.controller.signalStrong;
  if (rssi > -75) return strings.controller.signalMedium;
  return strings.controller.signalWeak;
}

function stepsFor(family: Family) {
  switch (family) {
    case "xbox":
      return [strings.controller.steps.xbox1, strings.controller.steps.xbox2, strings.controller.steps.xbox3];
    case "playstation":
      return [
        strings.controller.steps.playstation1,
        strings.controller.steps.playstation2,
        strings.controller.steps.playstation3,
      ];
    case "switch":
      return [strings.controller.steps.switch1, strings.controller.steps.switch2, strings.controller.steps.switch3];
    default:
      return [strings.controller.steps.other1, strings.controller.steps.other2, strings.controller.steps.other3];
  }
}

export function ControllerSetup({
  close,
  onLive,
}: {
  close: () => void;
  onLive: () => void;
}) {
  const { t } = useTranslation();
  const unnamed = t(strings.controller.unnamed);
  const status = useQuery({
    queryKey: bluetoothKeys.status,
    queryFn: ({ signal }) => bluetoothStatus(signal),
    retry: false,
  });
  const powered = status.data?.adapter.powered !== false;
  const available = status.isSuccess && powered;
  const [showAll, setShowAll] = useState(false);
  const [family, setFamily] = useState<Family>("xbox");
  const [discovering, setDiscovering] = useState(false);
  const [pairedDevice, setPairedDevice] = useState<BluetoothDevice>();
  const [step, setStep] = useState<"pair" | "identify">("pair");
  const [discoveryError, setDiscoveryError] = useState<unknown>();
  const [discoveryPending, setDiscoveryPending] = useState(false);
  const [scanRound, setScanRound] = useState(0);
  const starting = useRef(false);

  const stop = useCallback(() => {
    setDiscovering(false);
    void stopBluetoothDiscovery().catch(() => undefined);
  }, []);

  useEffect(() => {
    if (!available || step !== "pair") return;
    let active = true;
    openSheets += 1;
    if (stopTimer) {
      clearTimeout(stopTimer);
      stopTimer = undefined;
    }
    const ensure = () => {
      if (!active || starting.current) return;
      starting.current = true;
      setDiscoveryPending(true);
      setDiscoveryError(undefined);
      void startBluetoothDiscovery()
        .then(() => {
          if (active) setDiscovering(true);
        })
        .catch((error) => {
          if (active) {
            setDiscoveryError(error);
            setDiscovering(false);
          }
        })
        .finally(() => {
          starting.current = false;
          if (active) setDiscoveryPending(false);
        });
    };
    const startedAt = Date.now();
    ensure();
    // Keep refreshing the bounded scan window while the sheet is open; it is
    // still capped and stops immediately when the operator closes or hides it.
    const interval = window.setInterval(() => {
      if (Date.now() - startedAt > 3 * 60_000) {
        if (active) {
          active = false;
          setDiscovering(false);
          void stopBluetoothDiscovery().catch(() => undefined);
        }
        return;
      }
      ensure();
    }, 20_000);
    const hidden = () => {
      if (!document.hidden) return;
      active = false;
      setDiscovering(false);
      void stopBluetoothDiscovery().catch(() => undefined);
    };
    document.addEventListener("visibilitychange", hidden);
    window.addEventListener("pagehide", hidden);
    return () => {
      active = false;
      window.clearInterval(interval);
      document.removeEventListener("visibilitychange", hidden);
      window.removeEventListener("pagehide", hidden);
      openSheets = Math.max(0, openSheets - 1);
      if (openSheets === 0) {
        stopTimer = setTimeout(() => {
          stopTimer = undefined;
          if (openSheets === 0) void stopBluetoothDiscovery().catch(() => undefined);
        }, 120);
      }
    };
  }, [available, step, scanRound]);

  const devices = useQuery({
    queryKey: bluetoothKeys.devices(showAll),
    queryFn: ({ signal }) => bluetoothDevices(showAll, signal),
    enabled: available,
    refetchInterval: discovering ? 1500 : false,
    refetchOnWindowFocus: false,
    retry: false,
  });
  const pairing = useMutation({
    mutationFn: (address: string) => pairBluetoothDevice(address),
    onSuccess: ({ device }) => {
      setPairedDevice(device);
      stop();
      setStep("identify");
      void devices.refetch();
    },
  });

  const rows = devices.data?.devices ?? [];
  const adapter = status.data?.adapter;

  if (step === "identify" && pairedDevice) {
    return (
      <Identify
        device={pairedDevice}
        close={close}
        onLive={onLive}
        onBack={() => {
          setStep("pair");
          setPairedDevice(undefined);
        }}
      />
    );
  }

  return (
    <div className="stack controller-setup">
      <ConnectionArt kind="controller" />
      <p className="muted">{t(strings.controller.pairingLead)}</p>
      <div className="segments" role="group" aria-label={t(strings.controller.familyLabel)}>
        {families.map((id) => (
          <button
            key={id}
            type="button"
            aria-pressed={family === id}
            onClick={() => setFamily(id)}
          >
            {t(strings.controller.families[id])}
          </button>
        ))}
      </div>
      <ol className="setup-steps">
        {stepsFor(family).map((key) => (
          <li key={key}>{t(key)}</li>
        ))}
      </ol>

      {status.isLoading && <Loading />}
      {status.error && (
        <div className="status-panel" data-tone="attention">
          <StatusGlyph tone="attention" />
          <strong>{t(strings.controller.bluetoothUnavailableTitle)}</strong>
          <p>{t(strings.controller.bluetoothUnavailableLead)}</p>
          <button type="button" onClick={() => void status.refetch()}>
            {t(strings.common.retry)}
          </button>
        </div>
      )}
      {status.isSuccess && !powered && (
        <div className="status-panel" data-tone="attention">
          <StatusGlyph tone="attention" />
          <strong>{t(strings.controller.bluetoothOffTitle)}</strong>
          <p>{t(strings.controller.bluetoothOffLead)}</p>
        </div>
      )}
      {available && (
        <>
          {discovering && (
            <div className="row controller-scanning" role="status">
              <Loading>{t(strings.controller.searching)}</Loading>
            </div>
          )}
          <Failure error={discoveryError ?? pairing.error ?? devices.error} />
          {rows.length === 0 && devices.isSuccess && (
            <p className="muted">{t(discovering ? strings.controller.searching : strings.controller.notFound)}</p>
          )}
          <div className="controller-device-list" data-testid="controller-devices">
            {rows.map((device) => (
              <div className="item controller-device row" key={device.address}>
                <Gamepad2 size={20} aria-hidden />
                <div className="grow">
                  <strong>{deviceName(device, unnamed)}</strong>
                  <small>
                    {device.paired
                      ? t(device.connected ? strings.controller.connected : strings.controller.paired)
                      : t(signalKey(device.rssi))}
                    {" · "}
                    {device.address}
                  </small>
                </div>
                {device.paired ? (
                  <button type="button" onClick={onLive}>
                    {t(strings.controller.useInLive)}
                  </button>
                ) : (
                  <button
                    type="button"
                    className="primary"
                    disabled={pairing.isPending}
                    onClick={() => pairing.mutate(device.address)}
                  >
                    {t(pairing.isPending ? strings.controller.pairing : strings.controller.pair)}
                  </button>
                )}
              </div>
            ))}
          </div>
          <label className="row">
            <input
              type="checkbox"
              checked={showAll}
              onChange={(event) => setShowAll(event.target.checked)}
            />
            {t(strings.controller.showAll)}
          </label>
          {!discovering && (
            <button
              type="button"
              onClick={() => setScanRound((round) => round + 1)}
              disabled={discoveryPending}
            >
              {t(strings.controller.searchAgain)}
            </button>
          )}
          <details className="setup-hint">
            <summary>{t(strings.controller.notSeeing)}</summary>
            <p>{t(strings.controller.notSeeingHelp)}</p>
          </details>
          <small>
            {t(strings.controller.bluetoothOn, {
              name: adapter?.alias || adapter?.name || adapter?.address || t(strings.controller.adapter),
            })}
          </small>
        </>
      )}
    </div>
  );
}

function Identify({
  device,
  close,
  onLive,
  onBack,
}: {
  device: BluetoothDevice;
  close: () => void;
  onLive: () => void;
  onBack: () => void;
}) {
  const { t } = useTranslation();
  const prefs = usePreferences();
  const [name, setName] = useState(() => prefs.devices[device.address]?.name || deviceName(device, t(strings.controller.unnamed)));
  const [padId, setPadId] = useState<string>();
  const [pressed, setPressed] = useState(false);
  const [unsupported, setUnsupported] = useState(false);
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    if (typeof navigator.getGamepads !== "function") {
      setUnsupported(true);
      return;
    }
    let frame = 0;
    const poll = () => {
      try {
        const pads = Array.from(navigator.getGamepads()).flatMap((pad) => (pad?.connected ? [pad] : []));
        const active = pads[0];
        if (active) {
          setPadId(active.id);
          if (active.buttons.some((button) => button.pressed)) setPressed(true);
        }
      } catch {
        setUnsupported(true);
      }
      frame = window.setTimeout(poll, 300);
    };
    poll();
    return () => window.clearTimeout(frame);
  }, []);

  const save = useCallback(() => {
    const trimmed = name.trim().slice(0, 90);
    if (trimmed) {
      saveDevice(device.address, { ...prefs.devices[device.address], name: trimmed });
      if (padId) saveDevice(padId, { ...prefs.devices[padId], name: trimmed });
    }
    setSaved(true);
  }, [device.address, name, padId, prefs.devices]);
  const title = t(strings.controller.identifyTitle);

  return (
    <div className="stack controller-setup">
      <div className="row">
        <h2 className="grow">{title}</h2>
        <button type="button" className="ghost" onClick={onBack}>
          {t(strings.common.back)}
        </button>
      </div>
      <div className="status-panel" data-tone={pressed || unsupported ? "ready" : "attention"}>
        <span className="status-state">
          {t(pressed || unsupported ? strings.controller.pairedState : strings.controller.pairedState)}
        </span>
        <strong>{t(strings.controller.pairedTitle)}</strong>
        <p>
          {unsupported
            ? t(strings.controller.unsupported)
            : pressed
              ? t(strings.controller.detectedLead)
              : t(strings.controller.identifyLead)}
        </p>
      </div>
      <label className="field">
        {t(strings.remote.controllerStyle)}
        <select
          value={prefs.gamepadLayout}
          onChange={(event) =>
            updatePreferences({
              gamepadLayout: event.target.value as typeof prefs.gamepadLayout,
            })
          }
        >
          {(["xbox", "switch", "wii"] as const).map((style) => (
            <option key={style} value={style}>
              {t(strings.remote.styles[style])}
            </option>
          ))}
        </select>
      </label>
      <div className="controller-preview">
        <ControllerArt layout={prefs.gamepadLayout} />
      </div>
      <label className="field">
        {t(strings.controller.name)}
        <input
          value={name}
          maxLength={90}
          autoComplete="off"
          onChange={(event) => {
            setName(event.target.value);
            setSaved(false);
          }}
        />
      </label>
      <dl className="facts">
        <div>
          <dt>{t(strings.controller.layout)}</dt>
          <dd>{t(strings.remote.styles[prefs.gamepadLayout])}</dd>
        </div>
        <div>
          <dt>{t(strings.controller.connection)}</dt>
          <dd>{t(strings.controller.bluetoothThisComputer)}</dd>
        </div>
        {padId && (
          <div>
            <dt>{t(strings.controller.pad)}</dt>
            <dd>{padId}</dd>
          </div>
        )}
      </dl>
      {saved && <p role="status">{t(strings.controller.saved)}</p>}
      <div className="row wrap">
        <button
          type="button"
          className="primary grow"
          onClick={() => {
            save();
          }}
        >
          {t(strings.controller.save)}
        </button>
        <button
          type="button"
          onClick={() => {
            save();
            close();
            onLive();
          }}
        >
          {t(strings.controller.useInLive)}
        </button>
      </div>
    </div>
  );
}
