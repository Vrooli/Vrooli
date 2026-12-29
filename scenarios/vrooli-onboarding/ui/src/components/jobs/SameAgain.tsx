import { useApi } from "../../api/context";
import type { GetJobFormResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/firstjob/firstjob_pb";
import { useState } from "react";
import { useJobForm, useJobWork } from "../../hooks/useJobs";
import { useNotice } from "../../hooks/useNotice";
import { t } from "../../i18n";
import { type AskedJob, jobFromHistory, jobTerms, whenOf, WORKDAYS } from "../../lib/jobs";
import { go, useHere } from "../../lib/router";
import { capital } from "../../lib/words";
import { Act, Go, Slot } from "../pieces/controls";
import { Pieces, Told } from "../pieces/Paragraph";
import { Loaded, Title } from "../pieces/words";
import { JobTerms } from "./JobTerms";

const TIMES = [{ at: "02:00", days: [] }, { at: "22:00", days: [] }, { at: "06:00", days: [] }, { at: "02:00", days: WORKDAYS }];

/** The lasting change is asked for after the first job worked, and not before. */
export function SameAgain() {
  const asked = jobFromHistory(useHere().data);
  if (!asked) return <><Title>{t("again.lost")}</Title><div className="acts"><Go to="/" className="mainlink">{t("needs.home")}</Go></div></>;
  return <Every asked={asked} />;
}

function Every({ asked }: { asked: AskedJob }) {
  return <Loaded query={useJobForm(asked.appId)}>{(form) => <Offer form={form} asked={asked} />}</Loaded>;
}

function Offer({ form, asked }: { form: GetJobFormResponse; asked: AskedJob }) {
  const { jobs } = useApi();
  const say = useNotice();
  const { busy, during } = useJobWork();
  const [at, setAt] = useState("0");
  const { jobId, appId } = asked;
  const terms = jobTerms(form, asked.choices);
  const { choices, question, blocked } = terms;
  if (form.jobId !== jobId) return <Title>{t("again.lost")}</Title>;
  const schedule = TIMES[Number(at)] ?? { at: "02:00", days: [] };
  const save = (): void => {
    void during(() => jobs.repeat(jobId, choices, schedule)).then((repeat) => {
      if (!repeat) return;
      say({ text: t("again.saved", { when: whenOf(repeat) }), undo: () => { void during(() => jobs.forget(repeat.id)).then(() => { say({ text: t("change.undone") }); }); } });
      go("/");
    });
  };
  return (
    <>
      <Title>{t(blocked ? "again.blocked" : "again.title")}</Title>
      <p className="ask small">
        <Slot question={t("again.when")} value={at} shown={capital(whenOf(schedule))} options={TIMES.map((one, i) => ({ id: String(i), name: capital(whenOf(one)) }))} onChoose={setAt} />{": "}
        <Pieces pieces={question} rules={terms.rules}>{(rule) => <Told>{rule.choices.find((one) => one.value === choices[rule.id])?.label ?? choices[rule.id] ?? rule.label}</Told>}</Pieces>
      </p>
      <p className="fine">{t("again.awake")}</p>
      <JobTerms terms={terms} repeat />
      <div className="acts">
        {blocked ? <Go to={`/app/${encodeURIComponent(appId)}/job`} className="mainlink">{t("act.tryAgain")}</Go> : <Act look="main" big disabled={busy} onPress={save}>{t("again.yes")}</Act>}
        <Go to="/" className="textbutton">{t("act.notNow")}</Go>
      </div>
    </>
  );
}
