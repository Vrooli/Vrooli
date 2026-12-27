import type { GetJobFormResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/firstjob/firstjob_pb";
import type { Helper } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import type { App } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useRef, useState } from "react";
import { useApi } from "../../api/context";
import type { Choices } from "../../api/jobs";
import { useJobForm, useJobWork } from "../../hooks/useJobs";
import { useApp } from "../../hooks/useLibrary";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { pathOf } from "../../lib/apps";
import { go, mending } from "../../lib/router";
import { sentence } from "../../lib/words";
import { Act, type Choice, Go, leaving } from "../pieces/controls";
import { Marked, Pieces } from "../pieces/Paragraph";
import { Back, Loaded, Note, Title, Words } from "../pieces/words";

/** What the page of a running job needs to offer the same again. */
export interface AskedJob {
  appId: string;
  jobId: string;
  choices: Choices;
}

/** One paragraph, one Start. Only a few apps have such a job. The rest simply open. */
export function JobForm({ appId }: { appId: string }) {
  const { data } = useApp(appId);
  const app = data?.detail?.app;
  useScene({ spot: [appId] });
  return (
    <>
      <Back to={pathOf(appId)}>{app?.name ?? t("act.back")}</Back>
      <Loaded query={useJobForm(appId)}>{(form) => (form.jobId ? <Ask form={form} appId={appId} /> : <NoJob app={app} />)}</Loaded>
    </>
  );
}

const NoJob = ({ app }: { app?: App }) => (
  <>
    <Title sub={t("job.noneHint")}>{t("job.none")}</Title>
    {app ? <div className="acts"><Go to={pathOf(app.id)} className="mainlink">{t("job.toApp", { name: app.name })}</Go></div> : null}
  </>
);

function Ask({ form: { jobId, paragraph, rules, helpers, blockers }, appId }: { form: GetJobFormResponse; appId: string }) {
  const { jobs } = useApi();
  const { busy, during } = useJobWork();
  const [chosen, setChosen] = useState<Choices>({});
  // The same press twice is one job, also when the first answer got lost.
  const key = useRef(crypto.randomUUID());
  const choices = { ...Object.fromEntries(rules.map((rule) => [rule.id, rule.value])), ...chosen };
  // What is in the way was worked out for the first answers. After another answer, starting says it anew.
  const inTheWay = Object.keys(chosen).length ? [] : blockers;
  const ways = Object.fromEntries(helpers.map((one) => [one.id, one.missing ? mending(one.mendUrl) : undefined]));
  const start = (): void => {
    void during(() => jobs.start(jobId, choices, key.current)).then((runId) => {
      key.current = crypto.randomUUID();
      if (runId) go(`/jobs/${encodeURIComponent(runId)}`, { data: { appId, jobId, choices } satisfies AskedJob });
    });
  };
  return (
    <>
      <Title long>
        <Pieces pieces={paragraph} rules={rules}>
          {(rule) => <Marked rule={rule} ways={ways} value={chosen[rule.id]} onChoose={(value) => { setChosen({ ...chosen, [rule.id]: value }); }} />}
        </Pieces>
      </Title>
      {inTheWay.length ? inTheWay.map((line) => <Note key={line} tone="bad" icon="mind">{sentence(line)}</Note>) : <Note>{t("job.onACopy")}</Note>}
      {inTheWay.length && helpers.every((one) => one.missing) ? <MakeReady helpers={helpers} ways={ways} /> : null}
      <div className="acts"><Act look="main" big disabled={busy || inTheWay.length > 0} onPress={start}>{t("job.start")}</Act></div>
    </>
  );
}

/** Nobody can do the work yet: what each of them needs, and the way there. What you pay for already comes first, as the API sorts them. */
function MakeReady({ helpers, ways }: { helpers: Helper[]; ways: Record<string, Choice["way"]> }) {
  return (
    <div className="list">
      {helpers.map(({ id, name, missing }) => {
        const way = ways[id];
        const words = <Words name={name} note={sentence(missing)} />;
        return way ? <a key={id} className="row" {...leaving(way)}>{words}<span className="side">{t("act.open")}</span></a> : <div key={id} className="row">{words}</div>;
      })}
    </div>
  );
}
