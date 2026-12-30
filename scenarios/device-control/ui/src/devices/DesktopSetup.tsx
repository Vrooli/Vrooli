import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useRef, useLayoutEffect, useState } from "react";
import { ChevronRight, Laptop, Monitor, Plus, RotateCw, X } from "lucide-react";
import { useLocation, useSearchParams, Link } from "react-router-dom";
import { ConnectionArt } from "./ConnectionArt";
import { Cover } from "./Cover";
import { computerInfo, computerName } from "./identity";
import { usePreferences } from "../app/preferences";
import {
  desktopURL,
  type LinkedComputer,
  windowsSharingIssue,
  setupDesktop,
  surfacesKey,
  useComputers,
} from "../api/surfaces";
import {
  computerAvailable,
  computerManagedInventoryOnly,
  computerState,
  computerStateLabel,
  type ComputerState,
} from "./computerState";
import "./desktop.css";
import { Failure } from "../components/Feedback";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

export function ComputerCard({
  computer,
  compact,
  variant,
  stale,
}: {
  computer: LinkedComputer;
  compact: boolean;
  variant: number;
  stale: boolean;
}) {
  const { t } = useTranslation();
  const { privateCovers } = usePreferences();
  const [params] = useSearchParams();
  const location = useLocation();
  const search = new URLSearchParams(params);
  search.set("computer", computer.id);
  const previous: unknown = location.state;
  const linkState = {
    ...(typeof previous === "object" && previous !== null ? previous : {}),
    computerSelection: computer.id,
  };
  const name = computerName(computer);
  const state = computerState(computer, stale);
  const sharingIssue = state === "setup" ? windowsSharingIssue(computer) : undefined;
  return (
    <article className="device computer-card" data-offline={!computerAvailable(state)}>
      {!compact && <Cover kind="desktop" hidden={privateCovers} id={computer.id} variant={variant} />}
      <div className="device-body row">
        <Monitor size={22} aria-hidden />
        <div className="grow">
          <h2 className="section-label">
            <Link
              to={{ search: search.toString(), hash: location.hash }}
              state={linkState}
              preventScrollReset
            >
              {name}
            </Link>
          </h2>
          <small>
            {computerInfo(computer)} · {t(strings.computers.remote)}
            {state === "setup" && computer.online && ` · ${t(strings.computers.online)}`}
          </small>
        </div>
        <div className="availability">
          <span />
          {t(computerStateLabel(state))}
        </div>
        <ChevronRight size={18} aria-hidden className="back-arrow" />
      </div>
      {sharingIssue && (
        <p className="sharing-check">{t(strings.computers[sharingIssue], { name })}</p>
      )}
    </article>
  );
}

function ManagedInventoryGuidance({
  computer,
  close,
}: {
  computer: LinkedComputer;
  close: () => void;
}) {
  const { t } = useTranslation();
  const titleId = useId();
  const dialog = useRef<HTMLDialogElement>(null);
  const closeButton = useRef<HTMLButtonElement>(null);
  const name = computerName(computer) || t(strings.kind.desktop);
  const copy = strings.computers.managedInventory;
  // Focus enters the guidance and returns to the opener when the native
  // dialog is still connected, even if the browser opened it from a deep link.
  useLayoutEffect(() => {
    const element = dialog.current;
    if (!element) return;
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    element.showModal();
    closeButton.current?.focus();
    return () => {
      element.close();
      if (opener?.isConnected) opener.focus();
    };
  }, []);
  return (
    <dialog
      aria-labelledby={titleId}
      className="sheet computer-guidance"
      ref={dialog}
      onCancel={(event) => {
        event.preventDefault();
        event.stopPropagation();
        close();
      }}
    >
      <div className="sheet-title row">
        <h2 className="grow guidance-heading" id={titleId}>
          <bdi>{name}</bdi>
          <span>{t(strings.computers.needsSetup)}</span>
        </h2>
        <button
          aria-label={t(strings.common.close)}
          className="ghost icon"
          onClick={close}
          ref={closeButton}
          type="button"
        >
          <X size={20} aria-hidden />
        </button>
      </div>
      <div className="stack computer-guidance-body">
        <p>{t(computer.os === "windows" ? copy.windows : copy.other, { name })}</p>
      </div>
    </dialog>
  );
}

export function ComputerViewer({
  origin,
  node,
  link,
  computer,
  state,
  close,
}: {
  origin?: string;
  node?: string;
  link?: boolean;
  computer?: LinkedComputer;
  state?: ComputerState;
  close: () => void;
}) {
  const { t } = useTranslation();
  const currentState = state ?? (computer ? computerState(computer) : undefined);
  const managedComputer =
    computer && currentState === "setup" && computerManagedInventoryOnly(computer) ? computer : undefined;
  const managed = !!managedComputer;
  const wasManaged = useRef(managed);
  useLayoutEffect(() => {
    if (managed) wasManaged.current = true;
  }, [managed]);
  // A guidance dialog never becoming a live viewer is a state transition the
  // owner did not choose. Close it and let them choose again; never auto-open.
  const withdrewManaged = wasManaged.current && !managed;
  const dismissed = useRef(false);
  useEffect(() => {
    if (!withdrewManaged || dismissed.current) return;
    dismissed.current = true;
    close();
  }, [close, withdrewManaged]);
  if (managedComputer) {
    return <ManagedInventoryGuidance computer={managedComputer} close={close} />;
  }
  if (withdrewManaged) return null;
  let url;
  try {
    if (origin) url = desktopURL(origin, node ? { node } : link ? { link: true } : undefined);
  } catch {
    /* Only a validated sibling may receive the handshake. */
  }
  const heading = computer ? computerName(computer) : undefined;
  const context = currentState ? t(computerStateLabel(currentState)) : undefined;
  return url ? (
    <RemoteViewer src={url} close={close} heading={heading} context={context} />
  ) : (
    <div className="item row">
      <p role="alert" className="grow">
        {t(strings.computers.missing)}
      </p>
      <button onClick={close}>{t(strings.common.close)}</button>
    </div>
  );
}

type ComputerChoice = { kind: "add" } | { kind: "manage" } | { kind: "computer"; id: string };

export function DesktopSetup({ local }: { local: () => void }) {
  const { t } = useTranslation();
  const copy = strings.computers;
  const [choice, setChoice] = useState<ComputerChoice>();
  const roster = useComputers();
  const machines = roster.data?.computers ?? [];
  const failed = roster.isError || roster.data?.unavailable;
  const selected = choice?.kind === "computer" ? machines.find((machine) => machine.id === choice.id) : undefined;
  const selectedState = selected ? computerState(selected, failed) : undefined;
  const selectionLost = choice?.kind === "computer" && (!selected || selectedState === "unknown");
  useEffect(() => {
    if (selectionLost) setChoice(undefined);
  }, [selectionLost]);
  return (
    <div className="stack computer-picker">
      <p>{t(copy.subtitle)}</p>
      {roster.isLoading && (
        <div className="muted" role="status">
          {t(strings.inventory.discovering)}
        </div>
      )}
      <div className="computer-list">
        {machines.map((machine) => {
          const state = computerState(machine, failed);
          return (
            <button key={machine.id} className="menurow" onClick={() => setChoice({ kind: "computer", id: machine.id })}>
              <span className="computer-icon">
                <Monitor size={22} aria-hidden />
              </span>
              <span className="grow">
                <strong>{computerName(machine)}</strong>
                <small>
                  {computerInfo(machine)} · {t(computerStateLabel(state))}
                </small>
              </span>
              <ChevronRight size={18} aria-hidden className="back-arrow" />
            </button>
          );
        })}
        <button className="menurow" onClick={local}>
          <span className="computer-icon">
            <Laptop size={22} aria-hidden />
          </span>
          <span className="grow">
            <strong>{t(copy.here)}</strong>
            <small>{t(copy.setup)}</small>
          </span>
          <ChevronRight size={18} aria-hidden className="back-arrow" />
        </button>
        <button className="menurow" onClick={() => setChoice({ kind: "add" })} disabled={roster.isLoading}>
          <span className="computer-icon">
            <Plus size={22} aria-hidden />
          </span>
          <span className="grow">
            <strong>{t(copy.another)}</strong>
            <small>{t(copy.add)}</small>
          </span>
          <ChevronRight size={18} aria-hidden className="back-arrow" />
        </button>
      </div>
      {failed && (
        <div className="row">
          <small role="status" className="grow">
            {t(copy.rosterError)}
          </small>
          <button disabled={roster.isFetching} onClick={() => void roster.refetch()}>
            <RotateCw size={16} aria-hidden />
            {t(strings.common.refresh)}
          </button>
        </div>
      )}
      <button className="ghost" disabled={roster.isLoading} onClick={() => setChoice({ kind: "manage" })}>
        {t(copy.manage)}
      </button>
      {choice && !selectionLost && (
        <ComputerViewer
          key={choice.kind === "computer" ? selected?.id : choice.kind}
          origin={roster.data?.origin}
          link={choice.kind === "add"}
          node={choice.kind === "computer" ? selected?.id : undefined}
          computer={selected}
          state={selectedState}
          close={() => {
            setChoice(undefined);
            void roster.refetch();
          }}
        />
      )}
    </div>
  );
}

export function LocalDesktop({ open }: { open: (id: string) => void }) {
  const { t } = useTranslation();
  const copy = strings.connect.desktopSetup;
  const query = useQueryClient();
  const active = useRef<AbortController | null>(null);

  const check = useMutation({
    mutationFn: (confirm: boolean) => {
      active.current?.abort();
      active.current = new AbortController();
      return setupDesktop(confirm, active.current.signal);
    },
    retry: false,
    onSuccess(result) {
      if (result.state === "ready") void query.invalidateQueries({ queryKey: surfacesKey });
    },
  });
  const { mutate } = check;
  useEffect(() => {
    mutate(false);
    return () => active.current?.abort();
  }, [mutate]);
  const status = check.data;
  const eligible = status?.state === "eligible" || status?.state === "configured";
  return (
    <div className="stack">
      <ConnectionArt kind="desktop" />
      <p>{t(copy.intro)}</p>
      {eligible && (
        <div className="stack tight">
          <strong>{t(copy[status.desktop])}</strong>
          <p>{t(status.desktop === "x11" ? copy.x11View : copy.waylandView)}</p>
          <small>{t(copy.consent)}</small>
        </div>
      )}
      {check.isPending && check.variables && <p role="status">{t(copy.waiting)}</p>}
      {status?.state === "unavailable" && <p role="status">{t(copy.reasons[status.reason])}</p>}
      <Failure error={check.error} />
      {status?.state === "ready" ? (
        <>
          <p role="status">{t(copy.ready)}</p>
          <button className="primary" onClick={() => open(status.surface_id)}>
            {t(copy.open)}
          </button>
        </>
      ) : (
        <button
          className="primary"
          data-testid={selectors.pages.reprobe}
          disabled={check.isPending}
          onClick={() => check.mutate(eligible)}
        >
          {t(
            check.isPending
              ? strings.common.loading
              : eligible
                ? status.state === "configured"
                  ? copy.resume
                  : copy.connect
                : copy.check,
          )}
        </button>
      )}
    </div>
  );
}

function RemoteViewer({
  src,
  close,
  heading,
  context,
}: {
  src: string;
  close: () => void;
  heading?: string;
  context?: string;
}) {
  const { t } = useTranslation();
  const dialog = useRef<HTMLDialogElement>(null);
  const frame = useRef<HTMLIFrameElement>(null);
  const [ready, setReady] = useState(false);
  const [slow, setSlow] = useState(false);
  const copy = strings.connect.desktopSetup;
  const title = heading ?? t(copy.remote);
  const label = context ? `${title} · ${context}` : title;
  useLayoutEffect(() => {
    const element = dialog.current;
    if (!element) return;
    element.showModal();
    const timer = setTimeout(() => setSlow(true), 8000);
    const receive = (event: MessageEvent) => {
      if (
        !event.source ||
        event.source !== frame.current?.contentWindow ||
        event.origin !== new URL(src).origin ||
        event.data !== "vrooli.desktop.ready"
      )
        return;
      setReady(true);
      frame.current.contentWindow.postMessage("vrooli.desktop.show", event.origin);
    };
    window.addEventListener("message", receive);
    return () => {
      clearTimeout(timer);
      window.removeEventListener("message", receive);
      element.close();
    };
  }, [src]);
  return (
    <dialog
      aria-label={label}
      className="remote-desktop"
      ref={dialog}
      onCancel={(event) => {
        event.preventDefault();
        event.stopPropagation();
        close();
      }}
    >
      <header className="row">
        <div className="grow stack tight">
          <strong>{title}</strong>
          {context && <small>{context}</small>}
        </div>
        <button type="button" onClick={close}>
          {t(strings.common.close)}
        </button>
      </header>
      {!ready && <p role="status">{t(slow ? copy.noConsole : strings.common.loading)}</p>}
      <iframe
        title={label}
        hidden={!ready}
        ref={frame}
        sandbox="allow-scripts allow-same-origin allow-forms"
        src={src}
      />
    </dialog>
  );
}
