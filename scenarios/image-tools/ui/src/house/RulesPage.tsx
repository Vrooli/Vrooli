import { selectors } from "../consts/selectors";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";
import { Check, Info, LockKeyhole, X } from "lucide-react";
import { Header } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { jsonRequest } from "../photos/data";
import { usePolicy, type AppProfile, type OwnerSettings } from "./data";
import { Choice, InlineError } from "./fields";
import { useWords } from "../app/words";

interface Reason {
  id: string;
  why: string;
  floor?: boolean;
  ways?: string[];
}
interface Rule extends Reason {
  then: "allow" | "refuse" | "ask";
  when: Record<string, string[]>;
  must?: string[];
}
interface Policy {
  facts: Record<string, string[]>;
  rules: Rule[];
}
interface Decision {
  verdict: Rule["then"];
  because?: Reason[];
  must?: string[];
}
type Facts = Record<string, string>;

const labels: Record<string, string> = {
  "picture.sexual": "The picture is sexual",
  "person.young": "Someone may be under 18",
  "person.real": "It shows a real person",
  "person.agreed": "They agreed to be in pictures",
  "person.agreed_sexual": "They agreed to that kind",
  "step.likeness": "It puts their face somewhere new",
  "use.sell": "It will be sold",
  "model.sell": "The model’s maker allows selling",
  "picture.private": "The photo is in Private",
  place: "Where it runs",
  "set.adult": "Adult pictures",
  act: "What to do",
  stage: "When to check",
  "picture.made": "How it was made",
  "model.run": "The model allows this use",
  "model.host": "The model allows hosting",
  "source.sell": "Sources allow selling",
  "model.adult": "The model is for adult pictures",
  "service.adult": "The service allows adult pictures",
  "use.host": "It runs as a service",
  "use.public": "It will be published",
  "use.adult": "The app allows adult pictures",
  "cost.asked": "There is a charge",
  "cost.over": "Over the spending limit",
  "set.away": "Sending online",
  "ok.away": "Permission to send",
  "ok.private": "Permission to send from Private",
  "ok.cost": "Cost accepted",
  "ok.terms": "Terms accepted",
  "ok.likeness": "Permission to use their looks",
  "step.confirm": "Confirmation required",
  "checker.refused": "Checks refused it",
};
const plain: Record<string, string> = {
  yes: "Yes",
  no: "No",
  on: "On",
  off: "Off",
  maybe: "Maybe",
  ask: "With terms",
  unseen: "Not checked",
  here: "Here",
  mine: "Another computer",
  rented: "Rented",
  online: "Online",
};

function example(owner: OwnerSettings, app?: AppProfile): Facts {
  const answer = (yes?: boolean) => (yes ? "yes" : "no");
  return {
    act: "make",
    stage: "before",
    place: "here",
    "picture.made": "made",
    "picture.sexual": "no",
    "person.young": "no",
    "person.real": "no",
    "person.agreed": "no",
    "person.agreed_sexual": "no",
    "step.likeness": "no",
    "picture.private": "no",
    "model.run": "yes",
    "model.sell": "yes",
    "model.host": "yes",
    "source.sell": "yes",
    "service.adult": "no",
    "model.adult": "no",
    "checker.refused": "no",
    "step.confirm": "no",
    "use.adult": answer(app?.adult ?? true),
    "use.sell": answer(owner.sell || app?.sell),
    "use.public": answer(app?.public),
    "use.host": answer(app?.host),
    "set.adult": owner.adult ? "on" : "off",
    "set.away": owner.away,
    "cost.asked": "no",
    "cost.over": "no",
    "ok.away": "no",
    "ok.private": "no",
    "ok.cost": "no",
    "ok.terms": "no",
    "ok.likeness": "no",
  };
}

export function RulesPage() {
  const [params] = useSearchParams();
  const w = useWords();
  const policy = usePolicy();
  const rules = useQuery({ queryKey: ["rules"], queryFn: () => jsonRequest<Policy>("/safety/rules"), retry: false });
  const app = params.get("app") || "";
  return (
    <>
      <Header title={w("Rules")} back="/settings" />
      <div className="scroll">
        <InlineError
          error={rules.error || policy.error}
          retry={() => {
            void rules.refetch();
            void policy.refetch();
          }}
        />
        {rules.data && policy.data && <TryRules key={app} policy={rules.data} app={app} owner={policy.data} />}
      </div>
    </>
  );
}

function TryRules({ policy, app, owner }: { policy: Policy; app: string; owner: OwnerSettings }) {
  const w = useWords();
  const { expert } = useWorkspace();
  const [edits, set] = useState<Facts>({});
  const facts = { ...example(owner, owner.apps[app]), ...edits };
  const answer = useQuery({
    queryKey: ["example", facts],
    retry: false,
    queryFn: ({ signal }) => jsonRequest<Decision>("/safety/decide", "POST", { facts }, signal),
  });
  const hit = answer.data?.because ?? [];
  const verdict = answer.data?.verdict;
  const Icon = verdict === "allow" ? Check : verdict === "refuse" ? X : Info;
  const inputs = Object.keys(labels)
    .slice(0, 11)
    .filter((k) => policy.facts[k]);
  const field = (key: string) => (
    <Choice
      key={key}
      name={labels[key] ?? key}
      note={expert ? key : undefined}
      value={facts[key] ?? ""}
      options={(policy.facts[key] ?? []).map((value) => [
        value,
        key === "set.away" && value === "ask" ? "Ask" : (plain[value] ?? value),
      ])}
      change={(value) => set({ ...edits, [key]: value })}
    />
  );
  return (
    <div className="ht-rules" data-testid={selectors.surface.rules}>
      <section>
        <h2>
          {w("Try one")}
          {app && " · " + app}
        </h2>
        {inputs.map(field)}
        <details>
          <summary>{w("More facts")}</summary>
          {Object.keys(policy.facts)
            .filter((key) => !inputs.includes(key))
            .map(field)}
        </details>
        <button className="line" type="button" onClick={() => set({})}>
          {w("Reset example")}
        </button>
      </section>
      <section className="ht-answer">
        <div role="status" className="ht-verdict" data-verdict={verdict}>
          <Icon size={26} />
          <div>
            <InlineError error={answer.error} retry={() => void answer.refetch()} />
            {!answer.error && (
              <h2>
                {w(
                  !verdict
                    ? "Checking…"
                    : verdict === "allow"
                      ? "It goes ahead"
                      : verdict === "ask"
                        ? "It asks you first"
                        : "It is not made",
                )}
              </h2>
            )}
            {hit.map((reason) => (
              <p key={reason.id}>{w(reason.why)}</p>
            ))}
            {verdict !== "refuse" && answer.data?.must?.includes("private") && <p>{w("It goes to Private.")}</p>}
            {expert && answer.data?.must?.length ? <p>{answer.data.must.join(" · ")}</p> : null}
          </div>
        </div>
        <h2>
          {w("All rules")} <small>{policy.rules.length}</small>
        </h2>
        <ol>
          {policy.rules.map((row) => (
            <li key={row.id} className={hit.some((r) => r.id === row.id) ? "hit" : ""}>
              <p>{w(row.why)}</p>
              <small>
                {row.floor ? (
                  <>
                    <LockKeyhole size={13} />
                    {w("Cannot be turned off")}
                  </>
                ) : (
                  w(
                    row.then === "ask"
                      ? "Asks you"
                      : row.then === "refuse"
                        ? "Stops it"
                        : "Goes ahead with conditions",
                  )
                )}
              </small>
              {expert && (
                <details>
                  <summary>{row.id}</summary>
                  <pre>{JSON.stringify(row.when, null, 2)}</pre>
                </details>
              )}
            </li>
          ))}
        </ol>
      </section>
    </div>
  );
}
