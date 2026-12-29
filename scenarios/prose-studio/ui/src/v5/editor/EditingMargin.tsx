import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { path } from "./data";
import { Link, useNavigate } from "react-router-dom";
import { useDeferredValue, useMemo } from "react";
import type { Project } from "../desk";
import type { Workspace } from "./useDraft";
import { reading, readingTime } from "./reading";
import { Margin } from "./Margin";
export function EditingMargin({
  project,
  w,
  drawer,
  setDrawer,
  selection,
  tab,
}: {
  project: Project;
  w: Workspace;
  drawer: string;
  setDrawer: (name: string) => void;
  selection: string;
  tab: string;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const p = w.piece;
  const deferred = useDeferredValue(p.text);
  const stats = useMemo(() => reading(deferred), [deferred]);
  return (
    <aside
      id="aside"
      className={"aside edAside" + (drawer === "margin" ? " open" : "")}
    >
      <nav className="edTabs">
        {Object.entries({
          Checks: strings.studioEditor.checks,
          Notes: strings.studioEditor.notes,
          Voice: strings.studioEditor.voice,
          Sources: strings.studioEditor.sources,
          Edit: strings.studioEditor.edit,
        }).map(([name, label]) => (
          <Link
            key={name}
            preventScrollReset
            to={"?tab=" + name}

            className={tab === name ? "active" : ""}
          >
            {t(label)}
          </Link>
        ))}
        <button
          className="edDismiss"
          aria-label={t(strings.studioEditor.closeMargin)}
          onClick={() => setDrawer("")}
        >
          ×
        </button>
      </nav>
      <div id="edSummary">
        <Link className="edLevel" to={path(p.id, "proof?mode=Rhythm")}>
          <span>
            <small>{t(strings.studioEditor.readingLevel)}</small>
            <strong>
              {t(strings.studioEditor.grade)} {stats.grade}
            </strong>
          </span>
          <span>
            <small>{t(strings.studioEditor.wordsSentence)}</small>
            <span className="edBars">
              {stats.lines.slice(0, 38).map((l) => (
                <i
                  key={l.start}
                  style={{
                    height: String(Math.min(29, l.words * 2.5)) + "px",
                  }}
                  className={l.words >= 28 ? "isLong" : ""}
                />
              ))}
            </span>
          </span>
          <span>
            <small>{t(strings.studioEditor.toRead2)}</small>
            <strong>{readingTime(stats.seconds, t)}</strong>
          </span>
        </Link>
        <div className="edProof">
          {[
            t(strings.studioEditor.spelling),
            t(strings.studioEditor.grammar),
            t(strings.studioEditor.aiDetection),
          ].map((label, i) => (
            <button
              key={label}
              onClick={() => {
                void navigate(
                  path(p.id, "proof?mode=" + (i === 2 ? "AI" : "Language")),
                );
              }}
            >
              {label}
              <b>{i === 2 ? t(strings.studioEditor.inspect) : "→"}</b>
            </button>
          ))}
        </div>
      </div>
      <Margin tab={tab} w={w} project={project} selection={selection} />
    </aside>
  );
}
