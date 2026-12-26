import { Link } from "react-router-dom";
import {
  ArrowRight,
  AudioLines,
  CheckCircle2,
  FileAudio,
  Fingerprint,
  MessagesSquare,
  Mic,
  SlidersHorizontal,
  Volume2,
} from "lucide-react";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { BatchDrop } from "./BatchDrop";
import { USE_CASE_LABEL_KEYS, useStudioConfig } from "./studioState";

const JOBS = [
  {
    id: "dictate",
    nameKey: strings.studio.jobs.dictate.name,
    descKey: strings.studio.jobs.dictate.desc,
    icon: Mic,
  },
  {
    id: "transcribe",
    nameKey: strings.studio.jobs.transcribe.name,
    descKey: strings.studio.jobs.transcribe.desc,
    icon: FileAudio,
  },
  {
    id: "speak",
    nameKey: strings.studio.jobs.speak.name,
    descKey: strings.studio.jobs.speak.desc,
    icon: Volume2,
  },
  {
    id: "direct",
    nameKey: strings.studio.jobs.direct.name,
    descKey: strings.studio.jobs.direct.desc,
    icon: SlidersHorizontal,
  },
  {
    id: "clone",
    nameKey: strings.studio.jobs.clone.name,
    descKey: strings.studio.jobs.clone.desc,
    icon: Fingerprint,
  },
  {
    id: "converse",
    nameKey: strings.studio.jobs.converse.name,
    descKey: strings.studio.jobs.converse.desc,
    icon: MessagesSquare,
  },
] as const;

export function StudioHome() {
  const { t } = useTranslation();
  const { config } = useStudioConfig();
  const useCaseLabel = t(USE_CASE_LABEL_KEYS[config.useCase]);

  return (
    <>
      <section className="st-stack" aria-labelledby="studio-title">
        <div>
          <p className="st-eyebrow">{t(strings.studio.home.eyebrow)}</p>
          <h1 id="studio-title" className="st-title">{t(strings.studio.home.title)}</h1>
          <p className="st-subtitle">{t(strings.studio.home.subtitle)}</p>
        </div>

        {config.completed ? (
          <div className="st-setup-done" data-testid="setup-complete-chip">
            <CheckCircle2 size={16} aria-hidden="true" />
            <span>
              <strong>{t(strings.studio.home.setupDoneStrong)}</strong>{" · "}
              {useCaseLabel}
            </span>
            <Link to="/setup" className="st-link">{t(strings.studio.home.adjust)}</Link>
          </div>
        ) : (
          <div className="st-setup-banner" data-testid="setup-banner">
            <div>
              <h2>{t(strings.studio.home.bannerTitle)}</h2>
              <p>{t(strings.studio.home.bannerBody)}</p>
            </div>
            <div className="st-row">
              <Link to="/setup" className="st-btn">
                {t(strings.studio.home.bannerCta)}
              </Link>
            </div>
          </div>
        )}
      </section>

      <section className="st-stack" aria-labelledby="jobs-title">
        <h2 id="jobs-title" className="st-section-title">{t(strings.studio.home.chooseJob)}</h2>
        <ul className="st-job-grid">
          {JOBS.map((job) => {
            const Icon = job.icon;
            const name = t(job.nameKey);
            const desc = t(job.descKey);
            return (
              <li key={job.id}>
                <Link
                  to={`/studio/${job.id}`}
                  className="st-job-card"
                  data-testid={`job-card-${job.id}`}
                  data-job={job.id}
                  aria-label={`${name}: ${desc}`}
                >
                  <span className="st-job-icon"><Icon size={20} aria-hidden="true" /></span>
                  <span className="st-job-name">{name}</span>
                  <span className="st-job-desc">{desc}</span>
                  <span className="st-job-go">
                    {t(strings.studio.common.open)} <ArrowRight size={14} aria-hidden="true" />
                  </span>
                </Link>
              </li>
            );
          })}
        </ul>
      </section>

      <BatchDrop />

      <footer className="st-foot">
        <span className="st-trust-line">
          <AudioLines size={14} aria-hidden="true" />
          {t(strings.studio.home.routeFooter)}
        </span>
        <span className="st-row">
          <a href="/diagnostics" className="st-link">{t(strings.studio.shell.diagnostics)}</a>
          <a href="/configuration" className="st-link">{t(strings.studio.shell.routingKeys)}</a>
          <a href="/docs" className="st-link">{t(strings.studio.shell.docs)}</a>
        </span>
      </footer>
    </>
  );
}
