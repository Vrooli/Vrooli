import type { NoteSpec } from "@vrooli/house-world";
import type { Finding } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { useScene } from "../../hooks/usePicture";
import { useSetup, useWants } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { hasList, offlineTask } from "../../lib/catalog";
import { missingCatalog } from "../../lib/refusal";
import { inOneLine } from "../../lib/words";
import { CatalogCheck, CatalogExit } from "../pieces/Catalog";
import { Go } from "../pieces/controls";
import { Badge } from "../pieces/icons";
import { Loaded, Title } from "../pieces/words";

/** What is on this computer. What could not be seen is said, not guessed. */
export function LookAround() {
  const query = useSetup();
  const notes = query.data?.site?.desktop ? [] : notesOf(query.data?.findings ?? []);
  useScene({ ...(query.data?.site?.desktop ? { closed: true, stars: true } : {}), annex: notes.some((note) => note.at === "annex"), notes });
  if (query.data?.site?.desktop && !missingCatalog(query.error)) return <OnDesktop findings={query.data.findings} />;
  const next = <div className="acts"><Go to="/welcome/want" className={query.data ? "mainlink big" : "textbutton"}>{t(query.data ? "look.choose" : "look.skip")}</Go></div>;
  if (!query.data && !query.error) return <><Title>{t("look.busy")}</Title>{next}</>;
  return (
    <>
      <Loaded query={query}>
        {({ findings }) => (
          <>
            <Title>{t("look.found")}</Title>
            <ul className="found">{findings.map((one) => <FoundRow key={one.id} one={one} />)}</ul>
          </>
        )}
      </Loaded>
      {missingCatalog(query.error) ? null : next}
    </>
  );
}

/** Name a task only after checking both the app and the work it requires.
 * Measured hardware is supporting detail, never proof that an app will fit. */
function OnDesktop({ findings }: { findings: Finding[] }) {
  const query = useWants();
  const hardware = findings.filter(({ id }) => id === "system" || id === "memory" || id === "disk" || id.startsWith("graphics-"));
  return (
    <Loaded query={query}>
      {(wants) => {
        const local = offlineTask(wants);
        const canChoose = wants.some((one) => one.available);
        const known = hasList(query.site);
        const preview = known && query.site?.viewOnly;
        const action = canChoose ? "look.task" : "want.all";
        return (
          <>
            {local ? (
              <Title sub={t("look.example", { task: local.sentence, name: local.appName })}>{t("look.local")}</Title>
            ) : (
              <Title sub={canChoose ? t("look.checkSpace") : known && !preview ? t("want.emptyHint") : undefined}>
                {t(canChoose ? "look.found" : preview ? "want.preview" : known ? "want.empty" : "catalog.unconfirmed")}
              </Title>
            )}
            {local ? <p className="fine">{t("look.checkSpace")}</p> : <CatalogCheck site={query.site} />}
            <div className="acts">
              <Go to={canChoose ? "/welcome/want" : "/apps/more"} className="mainlink big">{t(action)}</Go>
              {!canChoose ? <CatalogExit /> : null}
            </div>
            {hardware.length > 0 ? (
              <details className="more">
                <summary>{t("look.hardware")}</summary>
                <ul className="found">{hardware.map((one) => <FoundRow key={one.id} one={one} />)}</ul>
              </details>
            ) : null}
          </>
        );
      }}
    </Loaded>
  );
}

/** Three places of the house that something found belongs to. */
function notesOf(findings: Finding[]): NoteSpec[] {
  const found = (kind: string) => findings.find((one) => one.known && one.id.startsWith(`${kind}-`));
  const helper = found("helper");
  const notes: NoteSpec[] = helper ? [{ at: "hall", title: helper.label, line: helper.detail }] : [];
  const memory = findings.find((one) => one.known && one.id === "memory");
  if (memory) notes.push({ at: "own", title: memory.detail || memory.label });
  if (found("graphics")) notes.push({ at: "annex", title: t("look.graphics") });
  return notes;
}

const FoundRow = ({ one: { id, label, detail, known } }: { one: Finding }) => (
  <li><Badge on={known} /><span>{id === "watching" && detail ? detail : inOneLine(label, detail)}</span></li>
);
