import { strings } from "../consts/strings";
import { i18n, useTranslation } from "../i18n";
import { useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { getStatus } from "../api/tunnel";
import { Dialog, Icon, Label, Square, Vista } from "./parts";
import type { OperationsProps, SharedProps } from "./types";
import { CloudflareSetup } from "./CloudflareSetup";
import { useConnection } from "./useConnection";
import { TailscaleSetup } from "./TailscaleSetup";
import { Diagnostics, ChecksBox } from "./Diagnostics";
import {
  phoneConfirmed,
  readDefaultHours,
  setDefaultHours,
  remindersEnabled,
  enableReminders,
  readActivityDays,
  setActivityDays,
} from "./preferences";
export { IncidentBanner } from "./Diagnostics";

function Header({
  title,
  detail,
  children,
}: {
  title: string;
  detail: string;
  children?: ReactNode;
}) {
  return (
    <header>
      <div className="row spread">
        <h1>{title}</h1>
        {children}
      </div>
      <p>{detail}</p>
    </header>
  );
}
function Section({ children }: { children: ReactNode }) {
  return (
    <div className="section row spread">
      <h2>{children}</h2>
    </div>
  );
}
function Row({
  icon,
  title,
  detail,
  children,
}: {
  icon: string;
  title: string;
  detail: string;
  children?: ReactNode;
}) {
  return (
    <div className="row item pref">
      <Square name={icon} />
      <Label title={title} detail={detail} />
      {children}
    </div>
  );
}
function Choice({
  icon,
  title,
  detail,
  choose,
}: {
  icon: string;
  title: string;
  detail: string;
  choose: () => void;
}) {
  return (
    <button className="choice" onClick={choose}>
      <Square name={icon} />
      <Label title={title} detail={detail} />
      <Icon name="chevron-right" />
    </button>
  );
}

function Devices({ apps, go, start, inventoryNotice }: OperationsProps) {
  const { t } = useTranslation();
  const host = useQuery({ queryKey: ["tunnel-status"], queryFn: getStatus });
  const live = apps.filter((a) => a.active);
  const confirmed = live.filter((a) => a.lease && phoneConfirmed(a.lease.id));
  return (
    <>
      <Header
        title={t(strings.remote.devices)}
        detail={t(strings.remote.phoneTestsYouConfirmedHereDuring)}
      />
      <div className="box">
        <Vista on={confirmed.length > 0} />
        <Row
          icon="monitor"
          title={t(strings.remote.thisHostLabel)}
          detail={
            host.error
              ? t(strings.remote.hostStatusUnavailable)
              : host.data
                ? t(strings.remote.tunnel) +
                  (host.data.status?.status === "off" ? t(strings.remote.off) : host.data.status?.status || t(strings.remote.unknown))
                : t(strings.remote.checkingConnectionLabel)
          }
        >
          <button onClick={() => go("Diagnostics")}>
            {t(strings.remote.checkConnection)}
          </button>
        </Row>
        <Row
          icon="smartphone"
          title={t(strings.remote.yourPhone)}
          detail={
            inventoryNotice ||
            confirmed.map((a) => a.name).join(" · ") ||
            t(strings.remote.noConfirmedSessions)
          }
        />
      </div>
      <Section>{t(strings.remote.availableRemotely)}</Section>
      <p>{t(strings.remote.accessFollowsEachAppSRules)}</p>
      <br />
      <div className="box">
        {live.map((app) => (
          <Row
            key={app.id}
            icon={app.icon}
            title={app.name}
            detail={
              app.exposure?.publicUrl ||
              app.route?.publicUrl ||
              t(strings.remote.checkAddress)
            }
          >
            <button onClick={() => start("handoff", app)}>
              {t(strings.remote.openLabel)}
            </button>
            <button onClick={() => start("manage", app)}>
              {t(strings.remote.manageLabel)}
            </button>
          </Row>
        ))}
        {inventoryNotice ? (
          <p className="pad">{inventoryNotice}</p>
        ) : (
          !live.length && (
            <Row
              icon="lock-keyhole"
              title={t(strings.remote.noActiveSessions)}
              detail={t(strings.remote.chooseAnAppToSetUp)}
            >
              <button onClick={() => go("Your apps")}>
                {t(strings.remote.yourApps)}
              </button>
            </Row>
          )
        )}
      </div>
    </>
  );
}
function Connections(props: SharedProps) {
  const { t } = useTranslation();
  const config = useConnection();
  const [step, move] = useState<
    "where" | "away" | "local" | "cloud" | "private" | null
  >(null);
  const close = () => move(null);
  function cloud() {
    if (config.data?.readiness?.remoteAvailable) {
      close();
      props.add();
    } else move("cloud");
  }
  return (
    <>
      <Header
        title={t(strings.remote.connections)}
        detail={t(strings.remote.chooseHowToReachAnApp)}
      >
        <button className="link" onClick={() => move("where")}>
          <Icon name="circle-help" />
          {t(strings.remote.helpMeChoose)}
        </button>
      </Header>
      <div className="stack">
        <Choice
          icon="globe"
          title={t(strings.remote.cloudflare)}
          detail={
            config.data?.readiness?.remoteAvailable
              ? t(strings.remote.browserSignInChooseAnApp)
              : t(strings.remote.browserSignInRequiresADomain)
          }
          choose={cloud}
        />
        <Choice
          icon="network"
          title={t(strings.remote.tailscale)}
          detail={t(strings.remote.noDomainInstallOnBothDevices)}
          choose={() => move("private")}
        />
        <Choice
          icon="wifi"
          title={t(strings.remote.homeNetwork)}
          detail={t(strings.remote.stayOnTheSameWiFi)}
          choose={() => move("local")}
        />
      </div>
      <Section>{t(strings.remote.accessChecks)}</Section>
      <ChecksBox {...props} />
      {step === "where" && (
        <Dialog
          title={t(strings.remote.whereWillYouUseYourApps)}
          detail={t(strings.remote.pickTheClosestMatchYouCan)}
          close={close}
        >
          <Choice
            icon="wifi"
            title={t(strings.remote.onlyAtHome)}
            detail={t(strings.remote.bothDevicesUseTheSameWi)}
            choose={() => move("local")}
          />
          <Choice
            icon="globe"
            title={t(strings.remote.awayFromHomeLabel)}
            detail={t(strings.remote.onMobileDataOrAnotherNetwork)}
            choose={() => move("away")}
          />
        </Dialog>
      )}
      {step === "local" && (
        <Dialog
          title={t(strings.remote.stayOnHomeWiFi)}
          detail={t(strings.remote.joinTheSameTrustedWiFi)}
          close={close}
        >
          <button className="primary" onClick={close}>
            {t(strings.remote.done)}
          </button>
          <button onClick={() => move("away")}>
            {t(strings.remote.iNeedAccessAwayFromHome)}
          </button>
        </Dialog>
      )}
      {step === "away" && (
        <Dialog
          title={t(strings.remote.canYouInstallAnAppOn)}
          detail={t(strings.remote.aPrivateConnectionWorksWithoutA)}
          close={close}
          back={() => move("where")}
        >
          <Choice
            icon="smartphone"
            title={t(strings.remote.yesIOwnBothDevices)}
            detail={t(strings.remote.useTailscaleOnBoth)}
            choose={() => move("private")}
          />
          <Choice
            icon="globe"
            title={t(strings.remote.iNeedABrowserLink)}
            detail={t(strings.remote.useCloudflareWithADomainYou)}
            choose={cloud}
          />
        </Dialog>
      )}
      {step === "private" && <TailscaleSetup close={close} />}
      {step === "cloud" && (
        <CloudflareSetup
          close={close}
          ready={() => {
            close();
            props.add();
          }}
        />
      )}
    </>
  );
}
function Settings({ apps, go, start, inventoryNotice }: OperationsProps) {
  const { t } = useTranslation();
  const config = useConnection();
  const [hours, hoursChanged] = useState(readDefaultHours);
  const [days, daysChanged] = useState(readActivityDays);
  const [notify, setNotify] = useState(remindersEnabled);
  const [message, setMessage] = useState("");
  const [setup, setSetup] = useState(false);
  const live = apps.filter((a) => a.active);
  function persist(ok: boolean) {
    setMessage(ok ? "" : i18n.t(strings.remote.enableBrowserStorageToSaveThis));
    return ok;
  }
  async function toggle(on: boolean) {
    try {
      if (await enableReminders(on)) {
        setNotify(on);
        setMessage("");
        return;
      }
    } catch {
      /* Browser blocked permission requests. */
    }
    setMessage(i18n.t(strings.remote.allowNotificationsAndStorageInThis));
  }
  return (
    <>
      <Header
        title={t(strings.remote.settings)}
        detail={t(strings.remote.preferencesForThisBrowserEachApp)}
      />
      {message && <p role="alert">{message}</p>}
      <Section>{t(strings.remote.accessDefaults)}</Section>
      <div className="box">
        <Row
          icon="clock"
          title={t(strings.remote.endAccessAfter)}
          detail={t(strings.remote.appliesToNewSessionsOnly)}
        >
          <select
            aria-label={t(strings.remote.defaultDuration)}
            value={hours}
            onChange={(e) => {
              const n = Number(e.target.value);
              if (persist(setDefaultHours(n))) hoursChanged(n);
            }}
          >
            {[1, 8, 24].map((n) => (
              <option key={n} value={n}>
                {n === 1
                  ? t(strings.remote.duration1Hour)
                  : n === 8
                    ? t(strings.remote.duration8Hours)
                    : t(strings.remote.duration24Hours)}
              </option>
            ))}
          </select>
        </Row>
        <Row
          icon="shield-check"
          title={t(strings.remote.requireVerifiedSignIn)}
          detail={t(strings.remote.checkSignInRulesBeforeSharing)}
        >
          <button className="link" onClick={() => go("Diagnostics")}>
            {t(strings.remote.checkNow)}
          </button>
        </Row>
      </div>
      <Section>{t(strings.remote.notifications)}</Section>
      <div className="box">
        <Row
          icon="clock"
          title={t(strings.remote.endingSoon)}
          detail={t(strings.remote.remindMeFiveMinutesBeforeAccess)}
        >
          <input
            aria-label={t(strings.remote.endingSoon)}
            role="switch"
            type="checkbox"
            checked={notify}
            onChange={(e) => void toggle(e.target.checked)}
          />
        </Row>
        <div className="notice">
          {t(strings.remote.securityWarningsAlwaysAppearInTunnel)}
        </div>
      </div>
      <Section>{t(strings.remote.privacyAmpConnections)}</Section>
      <div className="box">
        <Row
          icon="key-round"
          title={t(strings.remote.connectedServices)}
          detail={
            config.error
              ? t(strings.remote.couldnTLoadConnectionStatus)
              : config.data?.readiness?.remoteAvailable
                ? t(strings.remote.cloudflareConfiguredReviewCredentials)
                : t(strings.remote.chooseAConnectionMethod)
          }
        >
          <button onClick={() => go("Connections")}>
            {t(strings.remote.manageLabel)}
          </button>
        </Row>
        <Row
          icon="sparkles"
          title={t(strings.remote.cloudflareSetup)}
          detail={t(strings.remote.previewYourTunnelAndVerifyCredentials)}
        >
          <button onClick={() => setSetup(true)}>
            {t(strings.remote.review)}
          </button>
        </Row>
        <Row
          icon="history"
          title={t(strings.remote.activityHistory)}
          detail={t(strings.remote.showRecentActivityHereStoredLogs)}
        >
          <select
            aria-label={t(strings.remote.showActivity)}
            value={days}
            onChange={(e) => {
              const n = Number(e.target.value);
              if (persist(setActivityDays(n))) daysChanged(n);
            }}
          >
            {[7, 30, 90].map((n) => (
              <option key={n} value={n}>
                {n} {t(strings.remote.days)}
              </option>
            ))}
          </select>
        </Row>
      </div>
      <Section>{t(strings.remote.emergencyStop)}</Section>
      <div className="box">
        <Row
          icon="ban"
          title={t(strings.remote.endAllManagedSessions)}
          detail={
            inventoryNotice ||
            String(live.length) +
              t(strings.remote.activeLocalAppsWillKeepRunning)
          }
        >
          {live.length ? (
            <button className="red" onClick={() => start("endAll")}>
              {t(strings.remote.endAllAccess)}
            </button>
          ) : inventoryNotice ? null : (
            t(strings.remote.off)
          )}
        </Row>
      </div>
      <Section>{t(strings.remote.advanced)}</Section>
      <a className="link" href="/admin/settings">
        {t(strings.remote.credentialsTunnelConfigurationAndOperatorPreferences)}
      </a>
      {setup && (
        <CloudflareSetup
          close={() => setSetup(false)}
          ready={() => setSetup(false)}
        />
      )}
    </>
  );
}
export default function Operations(props: OperationsProps) {
  switch (props.page) {
    case "Connections":
      return <Connections {...props} />;
    case "Devices":
      return <Devices {...props} />;
    case "Settings":
      return <Settings {...props} />;
    case "Diagnostics":
      return <Diagnostics {...props} />;
    default:
      return null;
  }
}
