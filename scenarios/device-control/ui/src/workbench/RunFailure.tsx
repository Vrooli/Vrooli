import { Link } from "react-router-dom";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Clipboard, CircleAlert, Check } from "lucide-react";
import { useTranslation } from "@/i18n";
import Analysis from "@/components/Analysis";
import { Failure } from "@/components/Feedback";
import type { TimelineEntry } from "@vrooli/proto-types/browser-automation-studio/v1/timeline/entry_pb";
import type { WorkflowSummary } from "@vrooli/proto-types/browser-automation-studio/v1/api/service_pb";
import { getProgram, workflows, type Origin } from "./api";
import { failureSummary, stepTarget } from "./failure";
import { Evidence } from "./Evidence";

export function RunID({ id }: { id: string }) {
  const { t } = useTranslation("workbench");
  const copy = useMutation({mutationFn: () => navigator.clipboard.writeText(id)});
  return <div>
    <div className="row wrap">
      <div className="grow wb-report-step"><small>{t("executionId")}</small><code dir="ltr">{id}</code></div>
      <button className="ghost icon" aria-label={t(copy.isSuccess ? "commandCopied" : "copyId")}
        onClick={() => copy.mutate()}>{copy.isSuccess ? <Check size={17} /> : <Clipboard size={17}/>}</button>
    </div>
    <Failure error={copy.error}/>
  </div>;
}

export function RunFailure({ failed, error, origin, workflow, version, executionId, offline }: {
  offline?: boolean;
  failed?: {entry: TimelineEntry; number: number; screenshot?: { url: string }};
  error: string; executionId: string; origin?: Origin; workflow?: WorkflowSummary; version: number;
}) {
  const { t, i18n } = useTranslation("workbench");
  const id = failed?.entry.nodeId;
  const source = useQuery({
    queryKey:["workbench","failure-source",origin?.program_id,origin?.version,workflow?.id,version,id],
    enabled: !!id && (!!origin || !!workflow), retry:false, gcTime:0, refetchOnWindowFocus:false,
    queryFn: async ({ signal }) => {
      if (workflow) {
        if (workflow.version === version) return workflow.flowDefinition ?? null;
        if (version <= 0) return null;
        const response = await workflows.getWorkflowVersion({workflowId:workflow.id,version},{signal});
        return response.flowDefinition ?? null;
      }
      if (!origin) return null;
      const {program} = await getProgram(origin.program_id,origin.version,signal);
      return program.kind === "browser" ? program.definition : null;
    },
  });
  const latest = useQuery({
    queryKey:["workbench","failure-latest",origin?.program_id,origin?.latest_version],
    enabled: !!origin && origin.version !== origin.latest_version && !!id, retry:false,gcTime:0,
    queryFn: async ({signal}) => {
      if (!origin) return null;
      const {program} = await getProgram(origin.program_id,origin.latest_version,signal);
      return program.kind === "browser" ? program.definition : null;
    },
  });
  const node = source.data?.nodes.find(n => n.id === id);
  const current = stepTarget((workflow?.flowDefinition ?? latest.data)?.nodes.find(n => n.id === id));
  const {title,hint,target,expected,issue} = failureSummary(error,i18n.language,failed,node,offline);
  return <>
  <section className="wb-failed-step">
    <div className="stack">
      <div className="row"><CircleAlert size={23} aria-hidden/><h2>{title}</h2></div>
      <p>{hint}</p>
      {!!target && <div className="wb-target"><span>{t("runTarget")}</span><code dir="auto">{target}</code></div>}
      {!!current && current !== target && <div className="wb-target">
        <span>{t("targetChanged")}</span><code dir="auto">{current}</code>
        {id && origin && origin.latest_version > origin.version &&
          <Link to={"/library?program=" + encodeURIComponent(origin.program_id) + "&revision=" + String(origin.latest_version) + "&step=" + encodeURIComponent(id)}>
            {t("openCurrent")} · {t("version",{value:origin.latest_version})}
          </Link>}
      </div>}
      {!!expected && <div className="wb-target"><span>{t("expectedValue")}</span><strong>{expected}</strong></div>}
    </div>
    {failed?.screenshot && <Evidence key={failed.screenshot.url} src={failed.screenshot.url} title={t("failureCapture",{step:failed.number})} preview />}
  </section>
  {origin && <Analysis executionId={executionId} issue={issue}/>}
  </>;
}
