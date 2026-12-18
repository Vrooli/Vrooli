import { Link } from "react-router-dom";
import { Radio } from "lucide-react";
import { GuestLifetime } from "./Guest";
import { type Surface, detailPath, temporaryAndroid } from "../api/surfaces";
import { forgetPreview, usePreview } from "../app/previews";
import { saveDevice, usePreferences } from "../app/preferences";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { Sheet } from "../components/Feedback";
import { nameOf, requiresPairing } from "./identity";
import { DeviceStatus } from "./status/DeviceStatus";
import { situationFromDevice } from "./status/situation";

export function ConnectionDetails({ surface }: { surface: Surface }) {
  const { t } = useTranslation();
  const device = surface.device;
  const items = [
    [t(strings.detail.deviceId), surface.id],
    [t(strings.detail.model), device?.model],
    [t(strings.detail.host), device?.host_node_id],
    [t(strings.detail.strategy), device?.strategy_id],
    [t(strings.detail.identity), device?.identity_reason],
    [t(strings.detail.availableActions), surface.capabilities.join(" · ")],
  ];
  return (
    <div className="stack">
      <dl className="facts">
        {items.map(
          ([label, value]) =>
            value && (
              <div key={label}>
                <dt>{label}</dt>
                <dd>{value}</dd>
              </div>
            ),
        )}
      </dl>
      {device?.health_reason && !requiresPairing(surface) && <p>{device.health_reason}</p>}
      {device?.claims?.length ? (
        <details data-testid={selectors.pages.deviceIdentityClaims}>
          <summary>{t(strings.detail.identity)}</summary>
          {device.claims.map((claim, i) => (
            <div className="item" key={i}>
              <strong>{claim.kind}</strong>
              <p>{claim.value}</p>
              <small>
                {claim.strategy_id} · {claim.evidence}
              </small>
            </div>
          ))}
        </details>
      ) : null}
      {!!device?.transports?.length && (
        <details data-testid={selectors.pages.deviceTransport}>
          <summary>{t(strings.detail.transports)}</summary>
          {device.transports.map((transport) => (
            <div className="item" key={transport.strategy_id + transport.name + (transport.endpoint ?? "")}>
              <strong>{transport.name}</strong> · {transport.health}
              <p>{transport.endpoint}</p>
              <small>
                {transport.health_reason === "pairing_required"
                  ? t(strings.connect.pairTV)
                  : transport.health_reason}
              </small>
              {Object.values(transport.capabilities ?? {}).map((item) => (
                <p key={item.name}>
                  {item.name} · {item.status} {item.reason ?? item.next_action}
                </p>
              ))}
            </div>
          ))}
        </details>
      )}
      {!!device?.capabilities?.length && (
        <details data-testid={selectors.pages.deviceCapabilityMatrix}>
          <summary>{t(strings.detail.capabilities)}</summary>
          {device.capabilities.map((item) => (
            <div className="item" key={item.name}>
              <div className="row">
                <strong className="grow">{item.name}</strong>
                {item.status}
              </div>
              {(item.reason || item.prerequisite) && <p>{item.reason ?? item.prerequisite}</p>}
              {item.next_action && <small>{item.next_action}</small>}
            </div>
          ))}
        </details>
      )}
    </div>
  );
}

export function DeviceDetails({ surface, close }: { surface: Surface; close: () => void }) {
  const { t } = useTranslation();
  const prefs = usePreferences();
  const saved = prefs.devices[surface.id];
  const preview = usePreview(surface.id);
  const situation = situationFromDevice(surface);
  return (
    <Sheet close={close} title={nameOf(surface, prefs)}>
      <div className="stack">
        {situation && <DeviceStatus situation={situation} subject={nameOf(surface, prefs)} />}
        <Link className="button primary" to={detailPath(surface.id)}>
          <Radio size={17} aria-hidden />
          {t(requiresPairing(surface) ? strings.connect.pairTV : strings.inventory.open)}
        </Link>
        {temporaryAndroid(surface) ? (
          <GuestLifetime surface={surface} done={close} />
        ) : (
          <form
            className="stack"
            onSubmit={(event) => {
              event.preventDefault();
              const data = new FormData(event.currentTarget);
              const input = data.get("name");
              const name = typeof input === "string" ? input.trim() : "";
              saveDevice(surface.id, {
                name,
                cover: prefs.privateCovers
                  ? saved?.cover
                  : data.get("cover") === "private"
                    ? "private"
                    : "art",
              });
              close();
            }}
          >
            <label className="field">
              {t(strings.inventory.alias)}
              <input
                name="name"
                maxLength={90}
                autoComplete="off"
                defaultValue={saved?.name ?? ""}
                placeholder={surface.name}
              />
            </label>
            <label className="field">
              {t(strings.inventory.cover)}
              <select
                name="cover"
                disabled={prefs.privateCovers}
                defaultValue={prefs.privateCovers ? "private" : (saved?.cover ?? "art")}
              >
                <option value="art">{t(strings.inventory.art)}</option>
                <option value="private">{t(strings.inventory.private)}</option>
              </select>
            </label>
            <div className="row">
              <small className="grow">{t(strings.inventory.local)}</small>
              <button type="submit">{t(strings.common.save)}</button>
            </div>
          </form>
        )}
        {preview && <button onClick={() => forgetPreview(surface.id)}>{t(strings.preview.remove)}</button>}
        <h3>{t(strings.detail.connected)}</h3>
        <ConnectionDetails surface={surface} />
      </div>
    </Sheet>
  );
}
