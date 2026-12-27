import type { NoteSpec } from "@vrooli/house-world";
import type { Memory } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import type { Finding } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { useOverview } from "../../hooks/useLibrary";
import { useScene } from "../../hooks/usePicture";
import { useSetup } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { inOneLine, size } from "../../lib/words";
import { Go } from "../pieces/controls";
import { Badge } from "../pieces/icons";
import { Loaded, Title } from "../pieces/words";

/** Room for a few apps and a heavy part at the same time. */
const PLENTY = 16 * 1024 ** 3;

/** What is on this computer. What could not be seen is said, not guessed. */
export function LookAround() {
  const query = useSetup();
  const { data: overview } = useOverview();
  useScene({ annex: true, notes: notesOf(query.data?.findings ?? [], overview?.memory) });
  const next = <div className="acts"><Go to="/welcome/want" className={query.data ? "mainlink big" : "textbutton"}>{t(query.data ? "look.choose" : "look.skip")}</Go></div>;
  if (!query.data && !query.error) return <><Title>{t("look.busy")}</Title>{next}</>;
  return (
    <>
      <Loaded query={query}>
        {({ findings }) => (
          <>
            <Title>{t(Number(overview?.memory?.freeBytes ?? 0) >= PLENTY ? "look.plenty" : "look.found")}</Title>
            <ul className="found">{findings.map((one) => <FoundRow key={one.id} one={one} />)}</ul>
          </>
        )}
      </Loaded>
      {next}
    </>
  );
}

/** Three places of the house that something found belongs to. */
function notesOf(findings: Finding[], memory: Memory | undefined): NoteSpec[] {
  const found = (kind: string) => findings.find((one) => one.known && one.id.startsWith(`${kind}-`));
  const helper = found("helper");
  const notes: NoteSpec[] = helper ? [{ at: "hall", title: helper.label, line: helper.detail }] : [];
  if (memory?.yoursBytes) notes.push({ at: "own", title: t("look.own", { size: size(memory.yoursBytes) }), line: t("look.ownLine") });
  if (found("graphics")) notes.push({ at: "annex", title: t("look.graphics") });
  return notes;
}

const FoundRow = ({ one: { label, detail, known } }: { one: Finding }) => <li><Badge on={known} /><span>{inOneLine(label, detail)}</span></li>;
