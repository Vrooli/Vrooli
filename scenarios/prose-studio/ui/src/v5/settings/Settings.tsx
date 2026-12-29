import { selectors } from "../../consts/selectors";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { lazy, Suspense } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import {
  PenLine,
  Link2,
  Download,
  Monitor,
  CreditCard,
  UserRound,
  ShieldCheck,
  BookOpen,
} from "lucide-react";
import { Writing, Training } from "./Writing";
import { Integrations, Downloads, Account } from "./Owners";
import { Backup } from "./Backup";
import { Situations, Voices, Trial } from "./Tools";
import { Jump } from "./Shared";
import "./settings.css";

const Compute = lazy(() => import("./Compute"));
export function Settings() {
  const { t } = useTranslation();

  const pages = [
    {
      id: "writing",
      title: t(strings.studioSettings.writingSpace),
      icon: PenLine,
      view: Writing,
    },
    {
      id: "integrations",
      title: t(strings.studioSettings.integrations),
      icon: Link2,
      view: Integrations,
    },
    {
      id: "downloads",
      title: t(strings.studioSettings.downloads),
      icon: Download,
      view: Downloads,
    },
    {
      id: "compute",
      title: t(strings.studioSettings.compute),
      icon: Monitor,
      view: Compute,
    },
    {
      id: "credits",
      title: t(strings.studioSettings.credits),
      icon: CreditCard,
      view: Account,
    },
    {
      id: "account",
      title: t(strings.studioSettings.account),
      icon: UserRound,
      view: Account,
    },
    {
      id: "backup",
      title: t(strings.studioSettings.privacyBackup),
      icon: ShieldCheck,
      view: Backup,
    },
    {
      id: "training",
      title: t(strings.studioSettings.training),
      icon: BookOpen,
      view: Training,
    },
  ];
  const tools = [
    {
      id: "formats",
      title: t(strings.studioSettings.situations),
      view: Situations,
    },
    {
      id: "voices",
      title: t(strings.studioSettings.voiceReferences),
      view: Voices,
    },
    { id: "trial", title: t(strings.studioSettings.voiceTrials), view: Trial },
  ];

  const location = useLocation(),
    navigate = useNavigate();
  const slug = location.pathname.split("/")[2] || "writing";
  const active =
    slug === "computers" ? "compute" : slug === "privacy" ? "backup" : slug;
  const tool = tools.find((p) => p.id === active);
  const {
    id,
    title,
    view: Panel,
  } = tool ??
    pages.find((p) => p.id === active) ?? {
      id: "writing",
      title: t(strings.studioSettings.writingSpace),
      view: Writing,
    };
  const from: unknown = (location.state as { from?: unknown } | null)?.from;
  const back =
    typeof from === "string" && /^\/(?![/\\])/.test(from) ? from : undefined;
  return (
    <main className="st-page">
      <div className="st-menu">
        <h1 data-testid={selectors.studio.settings}>
          {t(strings.studioSettings.settings)}
        </h1>
        <nav aria-label={t(strings.studioSettings.settings)}>
          {pages.map(({ id: key, title: name, icon: Icon }) => (
            <Link
              key={key}
              to={"/settings/" + key}
              state={location.state as unknown}
              aria-current={
                key === (tool ? "writing" : id) ? "page" : undefined
              }
            >
              <Icon size={19} aria-hidden />
              {name}
            </Link>
          ))}
        </nav>
        <select
          id="st-switch"
          data-testid={selectors.studio.section}
          aria-label={t(strings.studioSettings.settingsSection)}
          value={id}
          onChange={(e) => {
            void navigate("/settings/" + e.target.value, {
              state: location.state as unknown,
            });
          }}
        >
          {[...pages, ...tools].map((p) => (
            <option key={p.id} value={p.id}>
              {p.title}
            </option>
          ))}
        </select>
      </div>
      <section
        className="st-panel"
        data-testid={selectors.studio.panel}
        aria-label={title}
        key={id}
      >
        {back && (
          <Link className="link" to={back}>
            {back.startsWith("/training")
              ? t(strings.studioSettings.backTraining)
              : t(strings.studioSettings.backWork)}
          </Link>
        )}
        {tool && (
          <Jump to="writing">{t(strings.studioSettings.writingSpace)}</Jump>
        )}
        <h2 tabIndex={-1}>{title}</h2>
        <Suspense
          fallback={
            <p role="status">
              {t(strings.studioSettings.opening)} {title}…
            </p>
          }
        >
          <Panel />
        </Suspense>
      </section>
    </main>
  );
}
