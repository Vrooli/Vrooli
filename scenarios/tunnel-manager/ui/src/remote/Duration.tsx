import { strings } from "../consts/strings";
import { i18n, useTranslation } from "../i18n";
import {
  timestampDate,
  timestampFromDate,
  type Timestamp,
} from "@bufbuild/protobuf/wkt";
import { useState } from "react";

import type { Lease } from "../api/exposure";
import { deadline } from "./accessActions";
import { Icon } from "./parts";
import { readDefaultHours } from "./preferences";

export type DurationRequest =
  { ttlSeconds: bigint } | { expiresAt: Timestamp } | { untilStopped: true };

const HOUR = 3600000;

function localTime(date: Date) {
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000)
    .toISOString()
    .slice(0, 16);
}

export function Duration({
  lease,
  submit,
}: {
  lease?: Lease;
  submit: (duration: DurationRequest) => void;
}) {
  const { t } = useTranslation();
  const [mode, setMode] = useState(
    lease
      ? lease.untilStopped
        ? "never"
        : "custom"
      : String(readDefaultHours()),
  );
  const [at, setAt] = useState(() =>
    localTime(
      lease?.expiresAt
        ? timestampDate(lease.expiresAt)
        : new Date(Date.now() + 2 * HOUR),
    ),
  );
  const [agree, setAgree] = useState(false);
  const [error, setError] = useState("");
  function apply() {
    if (mode === "never") {
      if (!agree)
        return setError(i18n.t(strings.remote.confirmThatYouWantAccessTo));
      return submit({ untilStopped: true });
    }
    if (mode === "custom") {
      const date = new Date(at);
      if (!(date.getTime() > Date.now() + 1500) || localTime(date) !== at) {
        return setError(i18n.t(strings.remote.chooseAValidFutureDateAnd));
      }
      return submit({ expiresAt: timestampFromDate(date) });
    }
    submit({ ttlSeconds: BigInt(Number(mode) * 3600) });
  }
  return (
    <>
      <div className="timing">
        <strong>{t(strings.remote.howLongShouldAccessLast)}</strong>
        <div
          className="times"
          role="group"
          aria-label={t(strings.remote.accessDuration)}
        >
          {["1", "8", "24", "custom", "never"].map((value, i) => (
            <button
              key={value}
              aria-pressed={mode === value}
              onClick={() => {
                setMode(value);
                setError("");
                setAgree(false);
              }}
            >
              {
                [
                  t(strings.remote.duration1Hour),
                  t(strings.remote.duration8Hours),
                  t(strings.remote.duration24Hours),
                  t(strings.remote.custom),
                  t(strings.remote.neverEnds),
                ][i]
              }
            </button>
          ))}
        </div>
        <div id="clockInfo">
          {mode === "never" ? (
            <div className="caution">
              {t(strings.remote.accessStaysOnUntilYouStop)}
              <label className="boot">
                <input
                  type="checkbox"
                  checked={agree}
                  onChange={(e) => {
                    setAgree(e.target.checked);
                    setError("");
                  }}
                />
                {t(strings.remote.iUnderstandAccessWonTExpire)}
              </label>
            </div>
          ) : mode === "custom" ? (
            <label className="field">
              {t(strings.remote.endOnThisComputer)}{" "}
              {Intl.DateTimeFormat().resolvedOptions().timeZone}
              <input
                type="datetime-local"
                required
                value={at}
                onChange={(e) => {
                  setAt(e.target.value);
                  setError("");
                }}
              />
            </label>
          ) : (
            <small>
              {deadline(new Date(Date.now() + Number(mode) * HOUR))}
            </small>
          )}
        </div>
      </div>
      {error && (
        <div id="timeError" role="alert">
          {error}
        </div>
      )}
      <button className="primary" onClick={apply}>
        <Icon name="shield-check" />
        {lease ? t(strings.remote.saveChanges) : t(strings.remote.allowAndTest)}
      </button>
    </>
  );
}
