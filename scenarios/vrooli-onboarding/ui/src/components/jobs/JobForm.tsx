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
import { go, leaving, mending } from "../../lib/router";
import { sentence } from "../../lib/words";
import { Act, type Choice, Go } from "../pieces/controls";
import { Marked, Pieces } from "../pieces/Paragraph";
import { Back, Loaded, Title, Words } from "../pieces/words";
import { type AskedJob, jobTerms } from "../../lib/jobs";
import { JobTerms } from "./JobTerms";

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

function Ask({ form, appId }: { form: GetJobFormResponse; appId: string }) {
  const { jobId, helpers } = form;
  const { jobs } = useApi();
  const { busy, during } = useJobWork();
  const [chosen, setChosen] = useState<Choices>({});
  // The same press twice is one job, also when the first answer got lost.
  const key = useRef<string>();
  const terms = jobTerms(form, chosen);
  const { choices, question, rules, report, blocked } = terms;
  const ways = Object.fromEntries(helpers.map((one) => [one.id, one.missing ? mending(one.mendUrl) : undefined]));
  const start = (): void => {
    void during(() => jobs.start(jobId, choices, key.current ??= crypto.randomUUID())).then((runId) => {
      if (runId) go(`/jobs/${encodeURIComponent(runId)}`, { data: { appId, jobId, choices } satisfies AskedJob });
    });
  };
  return (
    <>
      <Title long>
        <Pieces pieces={question} rules={rules}>
          {(rule) => <Marked rule={rule} disabled={busy} ways={ways} value={chosen[rule.id]} onChoose={(value) => {
            key.current = undefined;
            setChosen({ ...chosen, [rule.id]: value });
          }} />}
        </Pieces>
      </Title>
      <JobTerms terms={terms} />
      {!report && helpers.length && helpers.every((one) => one.missing) ? <MakeReady helpers={helpers} ways={ways} /> : null}
      <div className="acts"><Act look="main" big disabled={busy || blocked} onPress={start}>{t("job.start")}</Act></div>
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
