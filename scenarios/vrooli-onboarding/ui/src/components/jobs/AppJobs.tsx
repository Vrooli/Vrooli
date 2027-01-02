import type { App } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useApi } from "../../api/context";
import { useJobForm, useJobWork, useRepeats } from "../../hooks/useJobs";
import { useNotice } from "../../hooks/useNotice";
import { t } from "../../i18n";
import { whenOf } from "../../lib/jobs";
import { atMoment, capital, sentence } from "../../lib/words";
import { Act, Go } from "../pieces/controls";
import { Words } from "../pieces/words";

/** The ready-made job of an app, and what it does by itself. Nothing for the apps without one. */
export function AppJobs({ app }: { app: App }) {
  const { jobs } = useApi();
  const { data: form } = useJobForm(app.id);
  const { data: repeats = [] } = useRepeats(app.id);
  const { busy, during } = useJobWork();
  const say = useNotice();
  if (!form?.jobId) return null;
  return (
    <ul className="list">
      {repeats.map((one) => (
        <li key={one.id} className="row">
          <Words name={sentence(one.title)} note={[one.on ? sentence(capital(whenOf(one))) : t("repeat.off"), one.lastAt && one.lastResult ? t("repeat.last", { moment: atMoment(one.lastAt), result: sentence(one.lastResult) }) : ""].filter(Boolean).join(" ")} />
          <Act small disabled={busy} aria-label={t("repeat.stopNamed", { title: one.title })} onPress={() => { void during(async () => { await jobs.forget(one.id); say({ text: t("repeat.stopped") }); }); }}>{t("repeat.stop")}</Act>
        </li>
      ))}
      <li><Go to={`/app/${encodeURIComponent(app.id)}/job`} className="row"><Words name={t(repeats.length ? "job.another" : "job.give", { name: app.name })} note={t("job.onACopy")} /><span className="side">{t("act.look")}</span></Go></li>
    </ul>
  );
}
