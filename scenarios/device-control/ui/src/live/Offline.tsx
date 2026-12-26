import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Clock3, RotateCw } from "lucide-react";
import { reconnectDevice } from "../api/deviceControl";
import {
  iosSimulator,
  reopen,
  surfaceKey,
  surfacesKey,
  temporaryAndroid,
  type Surface,
} from "../api/surfaces";
import { hasTransportKind } from "../api/topology";
import { Failure } from "../components/Feedback";
import { strings } from "../consts/strings";
import { Connect } from "../devices/Connect";
import { ConnectionDetails } from "../devices/DeviceDetails";
import { GuestLifetime } from "../devices/Guest";
import { PairTV } from "../devices/PairTV";
import { DeviceStatus } from "../devices/status/DeviceStatus";
import { situationFromDevice } from "../devices/status/situation";
import { WirelessPairing } from "../devices/status/WirelessPairing";
import { requiresPairing } from "../devices/identity";
import { useTranslation } from "../i18n";

function setupKind(surface: Surface) {
  if (iosSimulator(surface) || surface.device?.onboarding_kind === "ios") return "ios";
  if (surface.kind === "speaker") return "tv";
  if (surface.kind === "device") return "android";
  return surface.kind;
}

export function Offline({ surface, history }: { surface: Surface; history: () => void }) {
  const { t } = useTranslation();
  const { live, connect, common } = strings;
  const { id, device } = surface;
  const browser = surface.kind === "browser";
  const cloud = surface.provider === "browserbase";
  const guest = temporaryAndroid(surface);
  const authorize = surface.connection_issue === "authorization_required";
  const pairing = requiresPairing(surface);
  const canReconnect = !cloud && (surface.capabilities.includes("open") || !!device);
  const situation = situationFromDevice(surface);
  const android =
    surface.kind === "device" && !!device && device.onboarding_kind !== "ios" && !iosSimulator(surface);
  const query = useQueryClient();
  const [guide, setGuide] = useState(false);
  const [paired, setPaired] = useState(false);
  const reconnect = useMutation({
    mutationFn: async () => {
      if (cloud) return;
      if (guest) await query.refetchQueries({ queryKey: surfaceKey(id) });
      else if (surface.capabilities.includes("open")) await reopen(id);
      else if (device) await reconnectDevice(id);
    },
    onSettled: async () => {
      if (guest) return;
      await Promise.all(
        [surfaceKey(id), surfacesKey].map((queryKey) => query.invalidateQueries({ queryKey })),
      );
    },
  });

  const check = (
    <button onClick={() => reconnect.mutate()} disabled={reconnect.isPending}>
      <RotateCw size={17} aria-hidden />
      {t(reconnect.isPending ? strings.access.checking : connect.check)}
    </button>
  );

  // A device we can name gets the same guided, illustrated card as the connect
  // flow — steps, an action, and (for phones) the wireless pairing step —
  // instead of a bare headline or a raw driver error.
  if (situation && !pairing && !guest) {
    return (
      <section className="panel stack offline">
        <DeviceStatus
          situation={situation}
          defaultOpen
          subject={surface.name}
          action="reconnect"
          onAction={canReconnect ? () => reconnect.mutate() : undefined}
          onPaired={() => reconnect.mutate()}
        />
        {android && <WirelessPairing onPaired={() => reconnect.mutate()} />}
        {reconnect.isError && (
          <p role="status" className="offline-note">
            {t(connect.stillOffline)}
          </p>
        )}
        <div className="row offline-actions">
          <button className="ghost" onClick={history}>
            <Clock3 size={17} aria-hidden />
            {t(strings.detail.history)}
          </button>
        </div>
        <details>
          <summary>{t(strings.inventory.details)}</summary>
          <ConnectionDetails surface={surface} />
        </details>
      </section>
    );
  }

  const title = pairing
    ? connect.pairTitle
    : authorize
      ? live.authorize
      : browser
        ? live.browserOffline
        : live.offline;
  const reason = cloud
    ? connect.cloudOffline
    : browser && canReconnect
      ? live.resumeBrowser
      : authorize
        ? live.authorizeHint
        : hasTransportKind(device, "cast")
          ? connect.castHint
          : undefined;
  return (
    <section className="panel stack offline">
      <h2>{t(title)}</h2>
      {pairing ? (
        paired ? (
          <>
            <p role="status">{t(reconnect.isPending ? connect.paired : live.pairSaved)}</p>
            {check}
          </>
        ) : (
          <>
            <p>{t(connect.tvSteps)}</p>
            <PairTV
              device={id}
              done={() => {
                setPaired(true);
                reconnect.mutate();
              }}
            />
          </>
        )
      ) : guest ? (
        <>
          <p role="status">{t(strings.guest.offline)}</p>
          {check}
          <GuestLifetime surface={surface} />
        </>
      ) : (
        <>
          {reason && <p>{t(reason)}</p>}
          <div className="row wrap">
            {canReconnect && (
              <button className="primary" onClick={() => reconnect.mutate()} disabled={reconnect.isPending}>
                <RotateCw size={17} aria-hidden />
                {t(reconnect.isPending ? strings.access.checking : common.reconnect)}
              </button>
            )}
            <button className={canReconnect ? undefined : "primary"} onClick={() => setGuide(true)}>
              {t(browser ? live.browserOptions : strings.welcome.connect)}
            </button>
          </div>
          {guide && (
            <Connect
              initialSimulator={iosSimulator(surface)}
              initial={setupKind(surface)}
              close={() => setGuide(false)}
            />
          )}
        </>
      )}
      <Failure error={reconnect.error} />
      <div className="row offline-actions">
        <button className="ghost" onClick={history}>
          <Clock3 size={17} aria-hidden />
          {t(strings.detail.history)}
        </button>
      </div>
      <details>
        <summary>{t(strings.inventory.details)}</summary>
        <ConnectionDetails surface={surface} />
      </details>
    </section>
  );
}
