import { openBrowserHistory, startHistoryPress } from "@vrooli/surface-presentation";
import { ArrowLeft, ArrowRight, Globe, CloudOff, RotateCw, SlidersHorizontal } from "lucide-react";
import { useEffect, useId, useRef, useState, type FocusEvent } from "react";
import type { Size, Surface } from "../api/surfaces";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { Sheet } from "../components/Feedback";
import type { Control } from "./useControl";
import { ExtensionMenu } from "./ExtensionMenu";

type BrowserControl = Pick<Control, "enabled" | "mine" | "busy" | "navigate" | "history" | "resize" | "openPopup">;

function Resize({ control, close, size }: { control: BrowserControl; close: () => void; size?: Size }) {
  const { t } = useTranslation();
  const presets = [
    [390, 844],
    [768, 1024],
    [1280, 720],
    [1440, 900],
    [1920, 1080],
  ] as const;
  return (
    <Sheet title={t(strings.live.viewport)} close={close}>
      <div className="stack">
        <div className="segments">
          {presets.map(([width, height]) => (
            <button
              key={width}
              disabled={!control.enabled}
              aria-pressed={size?.width === width && size.height === height}
              onClick={() => {
                control.resize({ width, height });
                close();
              }}
            >
              {width} × {height}
            </button>
          ))}
        </div>
        <form
          className="stack"
          onSubmit={(event) => {
            event.preventDefault();
            const form = new FormData(event.currentTarget);
            const width = Number(form.get("width")),
              height = Number(form.get("height"));
            control.resize({ width, height });
            close();
          }}
        >
          <div className="row">
            {(["width", "height"] as const).map((key) => (
              <label key={key} className="field grow">
                {t(strings.live[key])}
                <input type="number" name={key} defaultValue={size?.[key]} min={1} max={4096} required />
              </label>
            ))}
          </div>
          <button className="primary" disabled={!control.enabled}>
            {t(strings.live.resize)}
          </button>
        </form>
      </div>
    </Sheet>
  );
}

export function BrowserBar({
  control,
  surface,
  size,
}: {
  control: BrowserControl;
  surface: Surface;
  size?: Size;
}) {
  const { t } = useTranslation();
  const field = useRef<HTMLInputElement>(null);
  const message = useId();
  const [address, setAddress] = useState<string>();
  const [invalid, setInvalid] = useState(false);
  const [resize, setResize] = useState(false);
  const closeHistory = useRef<() => void>();
  const disabled = !control.enabled;
  useEffect(() => () => closeHistory.current?.(), [surface.id]);
  useEffect(() => {
    // An idle tab may become ours while the menu loads. Retire the menu
    // when that turn ends, even if the tab immediately becomes idle again.
    if (control.mine) return () => closeHistory.current?.();
  }, [control.mine]);
  // Cache updates can publish "human" before or after the claim renders.
  // Neither ordering should dismiss the menu that initiated the claim.
  useEffect(() => {
    if (!control.mine && !control.busy && surface.driver !== "idle") closeHistory.current?.();
  }, [control.mine, control.busy, surface.driver]);
  const observing = !control.mine && (surface.driver === "agent" || surface.driver === "human");
  const display = surface.url ?? "";
  function discardAddress() {
    setAddress(undefined);
    setInvalid(false);
  }
  function leaveAddress(event: FocusEvent<HTMLInputElement | HTMLButtonElement>) {
    if (!event.currentTarget.parentElement?.contains(event.relatedTarget)) discardAddress();
  }
  useEffect(() => {
    if (!control.mine) {
      discardAddress();
      setResize(false);
    }
  }, [control.mine]);
  return (
    <div className="address">
      <form
        dir="ltr"
        className="row"
        onSubmit={(event) => {
          event.preventDefault();
          // The display is only the origin. Enter on an untouched field must
          // never replace the current page with the site's root.
          const value = address?.trim();
          if (disabled || !value) return;
          try {
            const parsed = new URL(value.includes("://") ? value : "https://" + value);
            if (!["http:", "https:"].includes(parsed.protocol) || parsed.username || parsed.password)
              throw new Error();
            control.navigate({ url: parsed.href });
            discardAddress();
          } catch {
            setInvalid(true);
          }
        }}
      >
        {!observing && surface.kind === "browser" &&
          (
            [
              ["go-back", strings.common.back, ArrowLeft],
              ["go-forward", strings.live.forward, ArrowRight],
              ["reload", strings.live.reload, RotateCw],
            ] as const
          ).map(([operation, label, Icon]) => (
            <button
              type="button"
              className="ghost icon"
              key={operation}
              aria-label={t(label)}
              title={t(label)}
              disabled={disabled}
              aria-haspopup={operation !== "reload" ? "menu" : undefined}
              onPointerDown={operation !== "reload" ? event => startHistoryPress(event.nativeEvent) : undefined}
              onContextMenu={operation !== "reload" ? event => {
                if (disabled) return;
                event.preventDefault();
                closeHistory.current?.();
                discardAddress();
                closeHistory.current = openBrowserHistory(
                  event.currentTarget, operation, control.history,
                  entryId => control.navigate({ operation: "traverse", entryId }),
                  { loading: t(strings.common.loading), error: t(strings.live.historyError), empty: t(strings.live.historyEmpty) },
                );
              } : undefined}
              onClick={() => {
                discardAddress();
                control.navigate({ operation });
              }}
            >
              <Icon size={17} aria-hidden />
            </button>
          ))}
        <div className="address-field row grow">
          <Globe size={16} aria-hidden />
          <input
            ref={field}
            onBlur={leaveAddress}
            aria-describedby={invalid || surface.restore_failed ? message : undefined}
            inputMode="url"
            value={address ?? display}
            readOnly={disabled}
            spellCheck={false}
            autoComplete="off"
            aria-label={t(strings.live.address)}
            placeholder={t(strings.live.address)}
            aria-invalid={invalid}
            onFocus={(event) => event.currentTarget.select()}
            onKeyDown={(event) => {
              if (event.key === "Escape") discardAddress();
            }}
            onChange={(event) => {
              setAddress(event.target.value);
              setInvalid(false);
            }}
          />
          {address && (
            <button
              type="submit"
              disabled={disabled}
              onBlur={leaveAddress}
              onMouseDown={(event) => event.preventDefault()}
            >
              {t(strings.live.navigate)}
            </button>
          )}
        </div>
        {!observing && surface.capabilities.includes("viewport") && (
          <button
            type="button"
            className="icon ghost"
            disabled={disabled}
            aria-label={t(strings.live.viewport)}
            title={t(strings.live.viewport)}
            onClick={() => setResize(true)}
          >
            <SlidersHorizontal size={17} aria-hidden />
          </button>
        )}
        {surface.kind === "browser" && <ExtensionMenu key={surface.id} context={{ ...surface, openPopup: control.enabled ? control.openPopup : undefined }} />}
      </form>
      {invalid ? (
        <p className="address-notice" role="alert" id={message}>
          {t(strings.live.invalidAddress)}
        </p>
      ) : surface.restore_failed ? (
        <div className="address-notice row">
          <CloudOff size={18} aria-hidden />
          <p className="grow" role="status" id={message}>
            <strong>{t(strings.live.restoreFailed)}</strong>
            {!control.mine && surface.driver === "idle" && " " + t(strings.live.restoreTake)}
          </p>
          {control.mine && (
            <button type="button" disabled={disabled} onClick={() => field.current?.focus()}>
              {t(strings.live.restoreAddress)}
            </button>
          )}
        </div>
      ) : null}
      {resize && <Resize control={control} size={size} close={() => setResize(false)} />}
    </div>
  );
}
