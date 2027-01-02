import { useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Select } from "@vrooli/react-component-library/Select/2";
import {
  jobsApi,
  type CoverLetter,
  type MaterialReview,
  type PacketReview,
  type ResumeVariant,
} from "../../api/jobs";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

const copy = strings.jobsDesk;
const priority = { fail: 0, warn: 1, skipped: 2, pass: 3 };
const verdicts = {
  pass: copy.pairPass,
  review: copy.pairReview,
  fail: copy.pairFail,
};

function Findings({
  title,
  report,
}: {
  title: string;
  report: MaterialReview;
}) {
  const { t } = useTranslation();
  return (
    <details
      open={report.verdict !== "pass"}
      className="rounded-control border border-app-border p-3"
    >
      <summary className="cursor-pointer font-medium">
        {title} · {t(verdicts[report.verdict])}
      </summary>
      <ul className="mt-3 space-y-3">
        {[...report.checks]
          .sort((a, b) => priority[a.status] - priority[b.status])
          .map((check) => (
            <li
              key={check.id}
              className={
                check.status === "fail"
                  ? "border-s-2 border-current ps-3"
                  : undefined
              }
            >
              <strong>
                {t(copy[check.status])} · {check.label}
              </strong>
              <p>{check.detail}</p>
              {check.id === "used-facts" &&
                report.claimSources?.map((item, i) => (
                  <p key={i} className="mt-1 break-words">
                    {!item.supported && (
                      <strong>{t(copy.unsupported)} · </strong>
                    )}
                    {item.claim}
                    {item.supported && (
                      <span className="block text-app-muted-foreground">
                        {item.sources?.length
                          ? item.sources.join(" · ")
                          : t(copy.noRecordedSource)}
                      </span>
                    )}
                  </p>
                ))}
              {check.evidence?.length ? (
                <details
                  open={check.id === "stale-posting"}
                  className="mt-1 text-app-muted-foreground"
                >
                  <summary className="cursor-pointer">
                    {t(copy.checkEvidence)}
                  </summary>
                  {check.evidence.map((item, i) => (
                    <p key={i}>{item}</p>
                  ))}
                </details>
              ) : null}
            </li>
          ))}
      </ul>
      {report.limitations?.map((item, i) => (
        <p className="mt-2 text-app-muted-foreground" key={i}>
          {item}
        </p>
      ))}
    </details>
  );
}

export function PacketCheck({
  letter,
  resumes,
}: {
  letter: CoverLetter;
  resumes: ResumeVariant[];
}) {
  const { t } = useTranslation();
  const [choice, choose] = useState("");
  const [result, setResult] = useState<PacketReview | null>(null);
  const [pending, setPending] = useState(false);
  const [failed, setFailed] = useState(false);
  const options = resumes.filter(
    (row) => !row.opening_id || row.opening_id === letter.opening_id,
  );
  if (!letter.opening_id) return null;
  if (!options.length) return <p className="mt-3 text-sm">{t(copy.noPair)}</p>;
  const selected = options.find((row) => row.id === choice);
  async function check() {
    if (!selected || !letter.opening_id || pending) return;
    setPending(true);
    setFailed(false);
    setResult(null);
    try {
      setResult(
        await jobsApi.reviewPacket(letter.opening_id, selected.id, letter.id),
      );
    } catch {
      setFailed(true);
    } finally {
      setPending(false);
    }
  }
  return (
    <div className="mt-4 grid gap-2 border-t border-app-border pt-3 text-sm [overflow-wrap:anywhere]">
      <label htmlFor={`pair-${letter.id}`} className="font-medium">
        {t(copy.pairChoice)}
      </label>
      <Select
        id={`pair-${letter.id}`}
        disabled={pending}
        value={selected?.id ?? ""}
        options={[
          { value: "", label: t(copy.pairChoice) },
          ...options.map((row) => ({
            value: row.id,
            label: row.opening_id
              ? row.title
              : row.title + " · " + t(copy.currentResumeBaselineLabel),
          })),
        ]}
        onValueChange={(value) => {
          choose(value);
          setResult(null);
          setFailed(false);
        }}
      />
      <p className="text-app-muted-foreground">{t(copy.pairHint)}</p>
      <Button disabled={!selected || pending} onClick={() => void check()}>
        {t(pending ? copy.checkingPair : copy.checkPair)}
      </Button>
      {failed && <p role="alert">{t(copy.pairError)}</p>}
      {selected && result && (
        <>
          <p role="status" className="font-semibold">
            {t(verdicts[result.verdict])}
          </p>
          <Findings title={selected.title} report={result.resume} />
          <Findings title={letter.title} report={result.coverLetter} />
        </>
      )}
    </div>
  );
}
