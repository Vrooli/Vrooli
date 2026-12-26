import { useEffect, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Pause, Play, SkipBack, SkipForward, Square } from "lucide-react";
import {
  readDeviceState,
  watchDeviceEvents,
  type DeviceState,
  type PropertyDescriptor,
} from "../api/deviceControl";
import { iosSimulator, temporaryAndroid, type Surface } from "../api/surfaces";
import { Failure, Loading } from "../components/Feedback";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { useTranslation } from "../i18n";
import { ConnectionDetails } from "../devices/DeviceDetails";
import { mediaOperations, propertyWritable } from "./transports";
import type { Control } from "./useControl";

function display(value: unknown) {
  if (value === undefined || value === null) return "—";
  if (typeof value === "string" || typeof value === "boolean" || typeof value === "number")
    return String(value);
  return JSON.stringify(value);
}

function useDeviceState(surface: Surface) {
  const { id } = surface;
  // Isolated guest controllers are scoped to /surfaces. The host state and
  // event endpoints serve only the operator's enrolled physical devices.
  const enabled = !temporaryAndroid(surface) && !iosSimulator(surface);
  const cache = useQueryClient();
  useEffect(() => {
    if (!enabled || typeof EventSource === "undefined") return;
    return watchDeviceEvents(id, (event) => {
      cache.setQueryData<DeviceState>(
        ["device-state", id],
        (previous) =>
          previous && {
            ...previous,
            properties: {
              ...previous.properties,
              [event.attribute]: {
                ...previous.properties?.[event.attribute],
                status: "available",
                value: event.new_value,
              },
            },
          },
      );
    });
  }, [id, cache, enabled]);
  return useQuery({
    enabled,
    queryKey: ["device-state", id],
    queryFn: () => readDeviceState(id),
    retry: false,
    refetchInterval: 15000,
    staleTime: 3000,
    gcTime: 0,
  });
}

function Property({
  field,
  value,
  enabled,
  control,
}: {
  field: PropertyDescriptor;
  value: unknown;
  enabled: boolean;
  control: Control;
}) {
  const title = [field.name, field.state_domain].filter(Boolean).join(" · ");
  const set = (next: string | boolean | number) => {
    if (value !== next) control.send({ type: "property", property: field.name, value: next });
  };
  if (!field.writable)
    return (
      <div className="row">
        <span className="grow">{title}</span>
        {display(value)}
      </div>
    );
  const text = value == null ? "" : display(value);
  if (field.enumeration?.length)
    return (
      <label className="field">
        {title}
        <select disabled={!enabled} value={text} onChange={(event) => set(event.target.value)}>
          {field.enumeration.map((entry) => (
            <option key={entry}>{entry}</option>
          ))}
        </select>
      </label>
    );
  if (field.value_type === "boolean")
    return (
      <label className="row">
        <input
          type="checkbox"
          disabled={!enabled}
          checked={value === true}
          onChange={(event) => set(event.target.checked)}
        />
        {title}
      </label>
    );
  const numeric = field.value_type === "number";
  return (
    <label className="field">
      {title}
      <input
        disabled={!enabled}
        type={numeric ? "number" : "text"}
        min={field.minimum}
        max={field.maximum}
        step="any"
        key={text}
        defaultValue={text}
        onKeyDown={(event) => {
          if (event.key === "Enter") event.currentTarget.blur();
        }}
        onBlur={(event) => {
          const input = event.currentTarget;
          if (!enabled || !input.checkValidity() || text === input.value) return;
          if (!numeric) set(input.value);
          else if (Number.isFinite(input.valueAsNumber)) set(input.valueAsNumber);
        }}
      />
    </label>
  );
}

export function MediaControls({ surface, control }: { surface: Surface; control: Control }) {
  const { t } = useTranslation();
  const { data, error, isLoading } = useDeviceState(surface);
  const props = data?.properties ?? {};
  const current = props.volume?.value;
  const receiver = props.volume?.state_domain === "receiver_volume";
  const [draft, setDraft] = useState<number>();
  const operations = mediaOperations(surface, control.routes.media);
  const playback = (
    [
      ["previous", SkipBack],
      ["play", Play],
      ["pause", Pause],
      ["stop", Square],
      ["next", SkipForward],
    ] as const
  ).filter(([action]) => operations.has(action));
  const writable = (name: string) =>
    control.enabled && propertyWritable(surface, name, control.routes.property, props[name]?.state_domain);
  const volume = draft ?? (typeof current === "number" ? current : 0);
  function commit(value: number) {
    setDraft(undefined);
    if (value !== current && writable("volume"))
      control.send({ type: "property", property: "volume", value });
  }
  return (
    <div className="stack" data-testid={selectors.pages.deviceMediaPanel}>
      {(props.application || props.player_state) && (
        <p data-testid={selectors.pages.deviceNowPlaying}>
          {display(props.application?.value)} · {display(props.player_state?.value)}
        </p>
      )}
      {playback.length > 0 ? (
        <div className="media-row">
          {playback.map(([media, Icon]) => (
            <button
              key={media}
              disabled={!control.enabled}
              aria-label={t(strings.remote[media])}
              onClick={() => control.send({ type: "media", media })}
            >
              <Icon aria-hidden size={18} />
            </button>
          ))}
        </div>
      ) : (
        <small>{t(strings.remote.noPlayback)}</small>
      )}
      {isLoading && <Loading />}
      <Failure error={error} />
      {typeof current === "number" && (
        <label className="field">
          {t(receiver ? strings.remote.receiver : strings.remote.volume)} · {Math.round(volume * 100)}%
          <input
            type="range"
            min={0}
            max={1}
            step={0.01}
            value={volume}
            disabled={!writable("volume")}
            onChange={(event) => setDraft(event.currentTarget.valueAsNumber)}
            onPointerCancel={() => setDraft(undefined)}
            onPointerUp={(event) => commit(event.currentTarget.valueAsNumber)}
            onKeyUp={(event) => commit(event.currentTarget.valueAsNumber)}
          />
        </label>
      )}
      {data?.conflicts?.volume && <p role="alert">{data.conflicts.volume}</p>}
      {typeof props.muted?.value === "boolean" && (
        <label className="row">
          <input
            type="checkbox"
            checked={props.muted.value}
            disabled={!writable("muted")}
            onChange={(event) =>
              control.send({ type: "property", property: "muted", value: event.target.checked })
            }
          />
          {t(strings.remote.muted)}
        </label>
      )}
    </div>
  );
}

function StateSummary({ state }: { state: DeviceState }) {
  const { t } = useTranslation();
  const labels = strings.diagnostics;
  const status = (value?: boolean) =>
    t(value === undefined ? labels.unknown : value ? labels.enabled : labels.disabled);
  const debugging = state.wireless_debugging;
  const keys = [
    "foreground_package",
    "screen_state",
    "lock_state",
    "dream_state",
    "dream_component",
  ] as const;
  const info = keys.filter((key) => !!state[key]);
  if (!info.length && !debugging && !state.unavailable?.wireless_debugging) return null;
  return (
    <dl className="facts" aria-label={t(labels.summary)}>
      {info.map((key) => (
        <div key={key}>
          <dt>{t(labels[key])}</dt>
          <dd>{state[key]}</dd>
        </div>
      ))}
      {(debugging || state.unavailable?.wireless_debugging) && (
        <>
          <div>
            <dt>{t(labels.paired)}</dt>
            <dd>
              {debugging?.native_supported === false
                ? t(labels.unsupported)
                : status(debugging?.native_enabled)}
            </dd>
          </div>
          <div>
            <dt>{t(labels.legacy)}</dt>
            <dd>
              {status(debugging?.legacy_tcp_enabled)}
              {debugging?.legacy_tcp_enabled && debugging.legacy_tcp_port
                ? " · " + t(labels.port, { port: debugging.legacy_tcp_port })
                : null}
            </dd>
          </div>
        </>
      )}
    </dl>
  );
}

export function Diagnostics({ surface, control }: { surface: Surface; control: Control }) {
  const { t } = useTranslation();
  const { data, error, isLoading, refetch } = useDeviceState(surface);
  const fields = surface.device?.properties ?? [];
  const available = data?.properties ?? {};
  const state = Object.entries(data ?? {}).filter(
    ([key]) =>
      ![
        "properties",
        "wireless_debugging",
        "foreground_package",
        "screen_state",
        "lock_state",
        "dream_state",
        "dream_component",
      ].includes(key),
  );
  return (
    <div className="stack">
      <div className="row">
        <h3 className="grow">{t(strings.remote.status)}</h3>
        <button onClick={() => void refetch()}>{t(strings.common.refresh)}</button>
      </div>
      <Failure error={error} />
      {isLoading && <Loading />}
      {data && <StateSummary state={data} />}
      {!!fields.length && (
        <div className="stack" data-testid={selectors.pages.devicePropertyPanel}>
          <h3>{t(strings.remote.properties)}</h3>
          {fields.map((field) => (
            <Property
              key={field.name}
              field={field}
              value={available[field.name]?.value}
              enabled={
                control.enabled &&
                propertyWritable(
                  surface,
                  field.name,
                  control.routes.property,
                  available[field.name]?.state_domain,
                )
              }
              control={control}
            />
          ))}
        </div>
      )}
      <details data-testid={selectors.pages.deviceSensorPanel}>
        <summary>{t(strings.remote.signals)}</summary>
        <dl className="facts" data-testid={selectors.pages.deviceLogPanel}>
          {state.map(([key, value]) => (
            <div key={key}>
              <dt>{key}</dt>
              <dd>{display(value)}</dd>
            </div>
          ))}
          {Object.entries(available).map(([key, prop]) => (
            <div key={key}>
              <dt>{key}</dt>
              <dd>
                {display(prop.value)} · {prop.status}
                <p>{prop.reason}</p>
              </dd>
            </div>
          ))}
        </dl>
      </details>
      <ConnectionDetails surface={surface} />
    </div>
  );
}
