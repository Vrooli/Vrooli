import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useId } from "react";
import { ExternalLink } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Card, CardContent } from "@vrooli/react-component-library/Card/1";
import {
  type Fact,
  type Opening,
  type ResumeVariant,
  type SearchResult,
} from "../../api/jobs";
import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";

export function Summary({ value, label }: { value: number; label: string }) {
  return (
    <div className="rounded-xl bg-app-muted/50 px-2 py-3">
      <p className="text-xl font-semibold">{value}</p>
      <p className="text-xs text-app-muted-foreground">{label}</p>
    </div>
  );
}
export function Field({
  label,
  value,
  onChange,
  placeholder,
  type = "text",
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  type?: string;
}) {
  const fieldId = useId();
  return (
    <label htmlFor={fieldId} className="flex flex-col gap-1 text-sm">
      {label}
      <Input
        id={fieldId}
        type={type}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        placeholder={placeholder}
      />
    </label>
  );
}
export function FactPicker({
  facts,
  selected,
  onToggle,
}: {
  facts: Fact[];
  selected: string[];
  onToggle: (id: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <fieldset className="rounded-xl border border-app-border p-3">
      <legend className="px-1 text-sm font-medium">
        {t(strings.jobsDesk.supportingFacts)}
      </legend>
      {facts.length ? (
        <div className="flex max-h-40 flex-col gap-2 overflow-y-auto">
          {facts.map((fact) => (
            <RclCheckbox
              key={fact.id}
              className="flex min-h-11 cursor-pointer items-start gap-3 rounded-lg p-2 text-sm hover:bg-app-muted/50"
              label={
                <>
                  <span>
                    <strong>{fact.label}</strong>
                    {fact.source && (
                      <span className="block text-xs [overflow-wrap:anywhere]">
                        {fact.source}
                      </span>
                    )}
                    <span className="block text-xs text-app-muted-foreground">
                      {fact.content.slice(0, 115)}
                      {fact.content.length > 115 ? "…" : ""}
                    </span>
                  </span>
                </>
              }
              checked={selected.includes(fact.id)}
              onChange={() => onToggle(fact.id)}
            />
          ))}
        </div>
      ) : (
        <p className="text-sm text-app-muted-foreground">
          {t(strings.jobsDesk.saveFactsInEvidenceBankToLinkThemHere)}
        </p>
      )}
    </fieldset>
  );
}
export function FindingList({
  findings,
}: {
  findings: ResumeVariant["review_findings"];
}) {
  const { t } = useTranslation();
  if (!findings?.length)
    return (
      <p className="mt-4 rounded-lg bg-app-muted/50 p-3 text-sm text-app-muted-foreground">
        {t(strings.jobsDesk.noHostileReviewYetRunReviewBeforeUsingThisVersion)}
      </p>
    );
  return (
    <section
      className="mt-4 rounded-xl border border-app-warning p-4"
      aria-label={t(strings.jobsDesk.hostileReviewFindings)}
    >
      <h4 className="font-semibold">{t(strings.jobsDesk.reviewFindings)}</h4>
      <ul className="mt-2 list-disc space-y-2 pl-5 text-sm">
        {findings.map((finding, index) => (
          <li key={index}>
            {typeof finding === "string" ? (
              finding
            ) : (
              <>
                <strong>{finding.severity || "Check"}</strong>
                {finding.claim ? ` · ${finding.claim}` : ""}
                {finding.reason ? `: ${finding.reason}` : ""}
                {finding.evidence ? ` — ${finding.evidence}` : ""}
              </>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}
export function SearchOutcome({
  result,
  onSave,
  working,
}: {
  result: SearchResult;
  onSave: (opening: Opening) => void;
  working: boolean;
}) {
  const { t } = useTranslation();
  return (
    <Card>
      <CardContent className="flex flex-col gap-3 p-4">
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <p className="font-medium">{result.source}</p>
            <p className="text-sm text-app-muted-foreground">
              {result.error || `${result.status}: ${result.query}`}
            </p>
          </div>
          {result.url && (
            <a
              className="inline-flex min-h-11 items-center gap-2 text-sm font-medium text-app-primary underline"
              target="_blank"
              rel="noreferrer"
              href={result.url}
            >
              {t(strings.jobsDesk.openSearch)}{" "}
              <ExternalLink className="h-4 w-4" />
            </a>
          )}
        </div>
        {result.openings?.map((opening, index) => (
          <div
            key={opening.id || `${opening.company}-${opening.title}-${index}`}
            className="flex flex-col gap-2 rounded-xl border border-app-border p-3 sm:flex-row sm:items-center sm:justify-between"
          >
            <div>
              <p className="font-medium">{opening.title}</p>
              <p className="text-sm text-app-muted-foreground">
                {opening.company}
                {opening.location ? ` · ${opening.location}` : ""}
              </p>
              {opening.url && (
                <a
                  href={opening.url}
                  target="_blank"
                  rel="noreferrer"
                  className="text-xs text-app-primary underline"
                >
                  {t(strings.jobsDesk.viewRole)}
                </a>
              )}
            </div>
            <Button
              variant="outline"
              disabled={working}
              onClick={() => onSave(opening)}
            >
              {t(strings.jobsDesk.saveRole)}
            </Button>
          </div>
        ))}
      </CardContent>
    </Card>
  );
}
