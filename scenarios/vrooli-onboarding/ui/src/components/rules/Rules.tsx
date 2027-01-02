import type { GetSetupResponse, Rule } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { UpdateState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import type { ReactNode } from "react";
import { wish } from "../../api/wishes";
import { selectors } from "../../consts/selectors";
import { useChange } from "../../hooks/useChange";
import { useKept } from "../../hooks/useKept";
import { useAppsHere, useOverview } from "../../hooks/useLibrary";
import { useGuards, useSetup } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { guardLine, guardName, settingsOf } from "../../lib/guards";
import { few } from "../../lib/words";
import { Gauge } from "../pieces/apps";
import { Find, Go } from "../pieces/controls";
import { Dozen, Fold } from "../pieces/lists";
import { canChange } from "../../lib/paragraph";
import { Marked, Pieces } from "../pieces/Paragraph";
import { Loaded, Title, Words } from "../pieces/words";

/** The pages behind the paragraph. Also found by the search, under the same names. */
const PAGES = [
  ["/updates", "title.updates"],
  ["/rules/computer", "title.guards"],
  ["/rules/ways", "title.ways"],
  ["/rules/platform", "title.managed"],
  ["/rules/advanced", "title.advancedSetup"],
  ["/changes", "title.past"],
  ["/rules/recovery", "title.recovery"],
  ["/rules/terminal", "title.terminal"],
  ["/rules/copy", "title.copy"],
  ["/account", "title.account"],
  ["/rules/leaving", "title.leaving"],
] as const;
const MORE_PAGES = [["/world", "title.world"], ["/support", "title.support"], ["/keys", "title.keys"], ["/keys/who", "title.who"], ["/apps/parts", "title.parts"]] as const;

/** All of this computer's settings, as one paragraph. */
export function Rules() {
  return <Loaded query={useSetup()}>{(setup) => <House setup={setup} />}</Loaded>;
}

function House({ setup }: { setup: GetSetupResponse }) {
  const [find, setFind] = useKept("find setting", "");
  const { data: overview } = useOverview();
  const { data: here } = useAppsHere();
  const waiting = here?.apps.filter((app) => app.update === UpdateState.AVAILABLE).length ?? 0;
  const needle = find.trim().toLowerCase();
  return (
    <>
      <Title>{t("rules.title")}</Title>
      <div className="standing" data-finding={needle !== "" || undefined}>
        <p className="ask small"><Pieces pieces={setup.paragraph} rules={setup.rules}>{(rule) => <RuleSlot rule={rule} />}</Pieces></p>
        <Gauge memory={overview?.memory} />
      </div>
      <Find testId={selectors.rules.find} label={t("rules.find")} value={find} onChange={setFind} />
      {needle ? <Found needle={needle} setup={setup} /> : (
        <>
          {setup.moreRules.length ? (
            <Fold name="more rules" title={t("rules.more")} note={few(setup.moreRules.map((rule) => rule.question), 1)}>
              {() => <Dozen name="more rules" items={setup.moreRules} render={(rule) => <RuleRow key={rule.id} rule={rule} />} />}
            </Fold>
          ) : null}
          <div className="acts">
            {PAGES.map(([path, title]) => <Go key={path} to={path} className={path === "/rules/leaving" ? "textbutton" : "chiplink"}>{path === "/updates" && waiting ? t("rules.waiting", { count: waiting }) : t(title)}</Go>)}
          </div>
        </>
      )}
    </>
  );
}

/** One answer of the paragraph. A new one is kept at once. */
function RuleSlot({ rule, row }: { rule: Rule; row?: boolean }) {
  const { ask, mayChange, working } = useChange();
  return <Marked rule={rule} row={row} disabled={!mayChange || working(rule.id)} onChoose={(chosen) => { void ask([wish.rule(rule.id, chosen)], t("done.rule")); }} />;
}

const RuleRow = ({ rule }: { rule: Rule }) => {
  const changes = canChange(rule);
  return <li className="arow"><Words name={rule.question} note={changes ? undefined : rule.label} />{changes ? <RuleSlot rule={rule} row /> : null}</li>;
};

/** Everything that can be set, found by a word of it. */
function Found({ needle, setup }: { needle: string; setup: GetSetupResponse }) {
  const { data: guards } = useGuards();
  const fits = (...words: string[]): boolean => words.join(" ").toLowerCase().includes(needle);
  const rows: ReactNode[] = [
    ...[...setup.rules, ...setup.moreRules].filter((rule) => fits(rule.question, rule.label)).map((rule) => <RuleRow key={`rule ${rule.id}`} rule={rule} />),
    ...[...PAGES, ...MORE_PAGES].filter(([, title]) => fits(t(title))).map(([path, title]) => <li key={path}><Go to={path} className="row"><Words name={t(title)} /><span className="side">{t("act.see")}</span></Go></li>),
    ...(guards ?? []).filter((guard) => fits(guardName(guard), guardLine(guard), ...settingsOf(guard).settings.map((setting) => setting.name))).map((guard) => (
      <li key={`guard ${guard.name}`}><Go to={`/rules/computer/${encodeURIComponent(guard.name)}`} className="row"><Words name={guardName(guard)} note={t("title.guards")} /><span className="side">{t("act.see")}</span></Go></li>
    )),
  ];
  return rows.length ? <Dozen name={`found ${needle}`} className="list tight" items={rows} render={(one) => one} /> : <p className="sub">{t("rules.noSetting")}</p>;
}
