import { ChangeKind, type GetChangeResponse, StepState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { wishAgain } from "../../api/wishes";
import { useChange } from "../../hooks/useChange";
import { useFirstWithJob } from "../../hooks/useJobs";
import { useRun } from "../../hooks/useLibrary";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { bySubject, type SubjectProgress } from "../../lib/plan";
import { useHere } from "../../lib/router";
import { and } from "../../lib/words";
import { Act, Go } from "../pieces/controls";
import { Loaded, Title } from "../pieces/words";
import { Steps } from "./Steps";

/** The first day hands over that apps are moving in, also when they were on the computer already. */
const isMoving = (data: unknown): boolean => typeof data === "object" && data !== null && "moving" in data;
const A_FEW = 6;

/** How any change is going, one row for each app. One that fails stays one that fails. */
export function ChangeScreen({ id }: { id: string }) {
  const query = useRun(id);
  const rows = query.data ? bySubject(query.data.steps) : [];
  const stuck = rows.filter((row) => row.state === StepState.FAILED);
  useScene({ spot: stuck.map((row) => row.id) });
  return <Loaded query={query}>{(run) => <Run run={run} rows={rows} stuck={stuck} />}</Loaded>;
}

function Run({ run, rows, stuck }: { run: GetChangeResponse; rows: SubjectProgress[]; stuck: SubjectProgress[] }) {
  const { ask } = useChange();
  const { finished, undo } = run;
  const { data } = useHere();
  const moving = isMoving(data) || rows.some((row) => row.kinds.includes(ChangeKind.ADD_APP));
  const added = finished && moving && !stuck.length ? rows.filter((row) => row.kinds.some((kind) => kind === ChangeKind.ADD_APP || kind === ChangeKind.SET_MODE)).slice(0, A_FEW) : [];
  const jobFor = useFirstWithJob(added.map((row) => row.id));
  const works = rows.some((row) => row.state === StepState.DONE);
  const title = stuck.length ? t("change.stuck", { count: stuck.length, names: and(stuck.map((row) => row.name)) }) : t(`change.${moving ? "moving" : "doing"}${finished ? "Done" : ""}`);
  const again = stuck.flatMap((row) => (row.failed?.change ? wishAgain(row.failed.change) ?? [] : []));
  return (
    <>
      <Title sub={stuck.length ? (works ? t("change.othersWork") : undefined) : finished ? t("change.allDone") : t("change.canClose")}>{title}</Title>
      <Steps rows={[...stuck, ...rows.filter((row) => !stuck.includes(row))]} />
      <div className="acts stick">
        {finished && again.length ? <Act look="main" onPress={() => { void ask(again, t("done.fixed")); }}>{t("act.tryAgain")}</Act> : null}
        {finished && stuck.length && undo.length ? <Act onPress={() => { void ask(undo, t("change.undone")); }}>{t("change.putBack")}</Act> : null}
        {jobFor ? <Go to={`/app/${encodeURIComponent(jobFor)}/job`} className="mainlink">{t("change.firstJob", { name: rows.find((row) => row.id === jobFor)?.name })}</Go> : null}
        {finished && !stuck.length && undo.length ? <Act look="quiet" onPress={() => { void ask(undo, t("change.undone")); }}>{t("act.undo")}</Act> : null}
        {finished ? <Go to="/" className="textbutton">{stuck.length ? t("change.goOn", { names: and(stuck.map((row) => row.name)) }) : t("change.openHouse")}</Go> : null}
      </div>
    </>
  );
}
