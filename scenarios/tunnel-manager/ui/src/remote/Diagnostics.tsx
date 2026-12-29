import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";

import {
  SignInState,
  type AddressFinding,
} from "@vrooli/proto-types/tunnel-manager/v1/access/access_pb";
import { getStatus } from "../api/tunnel";

import { Dialog, Icon, Label, Square } from "./parts";
import { remaining } from "./library";
import type { OperationsProps, RemoteApp, SharedProps } from "./types";

import { host, useChecks } from "./useChecks";
// A shared scenario name alone does not establish ownership of a URL.
function managed(f: AddressFinding, apps: RemoteApp[]) {
  return f.inManifest
    ? apps.find((a) => a.active && host(a) === f.hostname)
    : undefined;
}
export function IncidentBanner(props: SharedProps) {
  const { t } = useTranslation();
  const { warning, title, detail, exposed } = useChecks(props);
  if (!warning) return null;
  return (
    <div
      role="status"
      className={"dx lead banner " + (exposed.length ? "risk" : "caution")}
    >
      <Square name="circle-alert" />
      <div>
        <h2>{title}</h2>
        <p>{detail}</p>
      </div>
      <button className="primary" onClick={() => props.go("Diagnostics")}>
        {t(strings.remote.reviewRisks)}
        <Icon name="arrow-right" />
      </button>
    </div>
  );
}
export function ChecksBox(props: SharedProps) {
  const { t } = useTranslation();
  const { title, time, run, error, published, warning } = useChecks(props);
  return (
    <div className="box pad stack">
      <div className="row">
        <Square name={warning ? "circle-alert" : "shield-check"} />
        <Label title={title} detail={time} />
      </div>
      {published.length > 0 && (
        <div className="row spread line">
          {t(strings.remote.publishedAddresses)}
          <b>{published.length}</b>
        </div>
      )}
      <div className="row wrap">
        {run}
        <button className="flat link" onClick={() => props.go("Diagnostics")}>
          {t(strings.remote.diagnostics)}
          <Icon name="arrow-right" />
        </button>
      </div>
      {error}
    </div>
  );
}
function Section({ children }: { children: ReactNode }) {
  return (
    <div className="section row spread">
      <h2>{children}</h2>
    </div>
  );
}
function Check({
  icon,
  title,
  result,
  children,
  caution = false,
}: {
  icon: string;
  title: string;
  result: string;
  children: ReactNode;
  caution?: boolean;
}) {
  return (
    <details className={"dx " + (caution ? "caution" : "")}>
      <summary>
        <Icon name={icon} />
        {title}
        <span>{result}</span>
        <Icon name="chevron-down" />
      </summary>
      <p>{children}</p>
    </details>
  );
}
export function Diagnostics(props: OperationsProps) {
  const { t } = useTranslation();
  const { apps, start, go, inventoryNotice } = props;
  const {
    title,
    detail,
    warning,
    time,
    pending,
    published,
    declared,
    exposed,
    run,
    error,
    closed,
    audit,
  } = useChecks(props);
  const tunnel = useQuery({ queryKey: ["tunnel-status"], queryFn: getStatus });
  const [selected, select] = useState("");
  const review = published.find((f) => f.hostname === selected);
  const active = apps.filter((a) => a.active);
  const ports = apps.flatMap((a) => (a.localPort ? [a.localPort] : []));
  const repeated = ports.length !== new Set(ports).size;
  const outside = published.filter(
    (f) => f.outside?.state === SignInState.ASKS,
  );
  const findings = [...pending, ...declared];
  const target = exposed[0] && managed(exposed[0], apps);
  const none = audit
    ? t(strings.remote.nonePublished)
    : t(strings.remote.unchecked);
  const summary = published.length
    ? warning
      ? t(strings.remote.review)
      : t(strings.remote.signInRequired)
    : none;
  return (
    <>
      <header>
        <div className="row spread">
          <h1>{t(strings.remote.diagnostics)}</h1>
          {warning && run}
        </div>
        <p>
          {t(strings.remote.thisHost)} {time}
        </p>
      </header>
      <div
        role="status"
        className={
          "dx lead " +
          (exposed.length ? "risk" : warning || !audit ? "caution" : "")
        }
      >
        <Square name={warning || !audit ? "circle-alert" : "shield-check"} />
        <div>
          <h2>{title}</h2>
          <p>{detail}</p>
        </div>
        {target && exposed.length === 1 ? (
          <button className="primary" onClick={() => start("end", target)}>
            <Icon name="ban" />
            {t(strings.remote.closeExposedLink)}
          </button>
        ) : findings[0] ? (
          <button
            className="primary"
            onClick={() => select(findings[0]?.hostname ?? "")}
          >
            {t(strings.remote.reviewAddress)}
          </button>
        ) : !warning ? (
          run
        ) : (
          <button onClick={() => go("Connections")}>
            {t(strings.remote.connections)}
          </button>
        )}
      </div>
      {error}
      {!!findings.length && (
        <>
          <Section>
            {t(strings.remote.needsAttentionLabel)} {findings.length}
          </Section>
          <div className="dx box">
            {findings.map((f) => {
              const app = managed(f, apps);
              const open = f.state === SignInState.OPEN && !f.declaredPublic;
              const state = f.declaredPublic
                ? t(strings.remote.declaredPublic)
                : open
                  ? t(strings.remote.exposed)
                  : f.state === SignInState.OPEN_TO_SOME
                    ? t(strings.remote.partialBypass)
                    : t(strings.remote.unverified);
              return (
                <div
                  className={"dx dxrow " + (open ? "risk" : "caution")}
                  key={f.hostname}
                >
                  <Square name={app?.icon || "globe"} />
                  <Label
                    title={
                      <>
                        {app?.name ||
                          f.scenario ||
                          t(strings.remote.outsideControl)}{" "}
                        · <b>{state}</b>
                      </>
                    }
                    detail={
                      <>
                        {f.hostname}
                        <br />
                        {f.detail}
                      </>
                    }
                  />
                  {app && open ? (
                    <button className="red" onClick={() => start("end", app)}>
                      {t(strings.remote.closeLink)}
                    </button>
                  ) : (
                    <button onClick={() => select(f.hostname)}>
                      {t(strings.remote.review)}
                    </button>
                  )}
                </div>
              );
            })}
          </div>
        </>
      )}
      {!!closed.length && (
        <>
          <Section>
            {t(strings.remote.removedFromTunnel)} {closed.length}
          </Section>
          <div className="dx box">
            {closed.map((c) => (
              <div className="dxrow" key={c.hostname}>
                <Square name="ban" />
                <Label
                  title={c.hostname}
                  detail={c.reason + " " + c.comesBack}
                />
              </div>
            ))}
          </div>
        </>
      )}
      <div className="dxroute">
        <div>
          <Section>{t(strings.remote.accessChecks)}</Section>
          <div className="box dx">
            <Check
              icon="monitor"
              title={t(strings.remote.hostTunnel)}
              caution={!["healthy", "off"].includes(tunnel.data?.status?.status ?? "")}
              result={
                tunnel.error
                  ? t(strings.remote.unavailable)
                  : tunnel.data?.status?.status === "off"
                    ? t(strings.remote.off)
                    : tunnel.data?.status?.status || t(strings.remote.unknown)
              }
            >
              {tunnel.data?.status?.message ||
                t(strings.remote.sleepOrLossOfConnectivityCan)}
            </Check>
            <Check
              icon="network"
              title={t(strings.remote.localPorts)}
              caution={!!inventoryNotice || repeated}
              result={
                inventoryNotice ||
                (repeated
                  ? t(strings.remote.sharedPorts)
                  : ports.length
                    ? t(strings.remote.noDuplicates)
                    : t(strings.remote.noneListed))
              }
            >
              {!inventoryNotice && (
                <>
                  {t(strings.remote.compared)} {ports.length}{" "}
                  {t(strings.remote.registeredPortsRouterForwardingRulesAre)}
                </>
              )}
            </Check>
            <Check
              icon="lock-keyhole"
              title={t(strings.remote.signInRules)}
              result={summary}
              caution={warning || !audit}
            >
              {t(strings.remote.theseChecksLookForSignIn)}
            </Check>
            <Check
              icon="globe"
              title={t(strings.remote.outsideRequest)}
              result={
                published.length
                  ? String(outside.length) +
                    t(strings.remote.of) +
                    String(published.length) +
                    t(strings.remote.prompted)
                  : none
              }
              caution={!audit || published.length !== outside.length}
            >
              {t(strings.remote.requestsCarryNoIdentityProofA)}
            </Check>
            <Check
              icon="clock"
              title={t(strings.remote.automaticShutoff)}
              result={
                inventoryNotice ||
                (!active.length
                  ? t(strings.remote.noActiveTimers)
                  : active.some((a) => !a.lease?.expiresAt)
                    ? t(strings.remote.someStayOn)
                    : t(strings.remote.scheduled))
              }
            >
              {active.length
                ? active.map((a) => (
                    <span key={a.route?.id || a.id}>
                      {a.name} · {remaining(a)}
                      <br />
                    </span>
                  ))
                : t(strings.remote.timersApplyOnlyToManagedSessions)}
            </Check>
          </div>
        </div>
        <div>
          <Section>{t(strings.remote.appAddresses)}</Section>
          <div className="box dx">
            {apps.slice(0, 6).map((a, i) => (
              <div className="dxrow" key={a.route?.id || a.id}>
                <Square name={a.icon} className={"s" + String(i % 5)} />
                <Label
                  title={a.name}
                  detail={
                    <>
                      {host(a) || t(strings.remote.localOnly)}
                      <br />
                      {a.active
                        ? t(strings.remote.cloudflareLabel) + remaining(a)
                        : t(strings.remote.disabled)}
                    </>
                  }
                />
              </div>
            ))}
            {!apps.length && (
              <div className="pad">
                {inventoryNotice || t(strings.remote.noAppsRegisteredYet)}
              </div>
            )}
          </div>
          {apps.length > 6 && (
            <button className="link flat" onClick={() => go("Your apps")}>
              <Icon name="layout-grid" />
              {t(strings.remote.seeAll)} {apps.length}
              {t(strings.remote.apps)}
            </button>
          )}
          <button className="link flat" onClick={() => go("Activity")}>
            <Icon name="arrow-right" />
            {t(strings.remote.viewActivity)}
          </button>
        </div>
      </div>
      <p className="dxmeta">
        {t(strings.remote.checksCoverRegisteredAppsAndKnown)}
      </p>
      <details>
        <summary>{t(strings.remote.advancedDiagnostics)}</summary>
        <div className="row wrap">
          <a className="link" href="/exposure">
            {t(strings.remote.signInRepairs)}
          </a>
          <a className="link" href="/drift">
            {t(strings.remote.routeOwnership)}
          </a>
          <a className="link" href="/recovery">
            {t(strings.remote.recovery)}
          </a>
          <a className="link" href="/metrics">
            {t(strings.remote.metrics)}
          </a>
        </div>
      </details>
      {review && (
        <Dialog
          title={t(strings.remote.checkTheAddress)}
          detail={review.hostname}
          close={() => select("")}
        >
          <p>{review.detail}</p>
          <p>{review.setup?.detail}</p>
          {review.declaredPublic ? (
            <p>
              {t(strings.remote.markedPublic)} {review.declaredPublic.reason}
            </p>
          ) : (
            !managed(review, apps) && (
              <p>{t(strings.remote.askTheAddressOwnerToDisable)}</p>
            )
          )}
          {review.outside?.checks.map((c, i) => (
            <Label
              key={i}
              title={t(strings.remote.outsideRequestLabel) + c.path}
              detail={c.detail}
            />
          ))}
          {run}
          {error}
          <a href="/exposure" className="link">
            {t(strings.remote.reviewPoliciesAndRepairs)}
          </a>
          <button className="flat" onClick={() => select("")}>
            {t(strings.remote.done)}
          </button>
        </Dialog>
      )}
    </>
  );
}
