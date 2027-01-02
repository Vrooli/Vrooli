import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import { type ListPartsResponse, Mode, type Part, PartState, type Tool } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useMemo, useState } from "react";
import { wish } from "../../api/wishes";
import { selectors } from "../../consts/selectors";
import { useChange } from "../../hooks/useChange";
import { reason } from "../../lib/refusal";
import { useKept } from "../../hooks/useKept";
import { useAppsHere, useParts, usePlan } from "../../hooks/useLibrary";
import { useReading } from "../../hooks/useReading";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { DOZEN } from "../../lib/apps";
import { isInstalled } from "../../lib/house";
import { go } from "../../lib/router";
import { and, few, momentOf, sentence, size } from "../../lib/words";
import { ChangedMeanwhile, Yes } from "../change/Yes";
import { AppTabs, Gauge } from "../pieces/apps";
import { Act, Find, Press } from "../pieces/controls";
import { Dozen, Fold } from "../pieces/lists";
import { Loaded, Note, Title, Words } from "../pieces/words";

/** The cellar has this many places. More parts than that and the list folds by job. */
const PLACES = 7;

const isAwake = (part: Part): boolean => part.state === PartState.AWAKE || part.state === PartState.SLOW;
/** A state seen a while ago says so. A fresh one needs no date. */
const isOld = (seen: Timestamp): boolean => Date.now() - timestampDate(seen).getTime() > 10 * 60_000;
/** A missing part matters only to somebody who needs it. */
const isWanted = (part: Part): boolean => part.neededBy.length > 0;

function partStatus(part: Part): string {
  switch (part.state) {
    case PartState.AWAKE: return part.memoryBytes === undefined ? t("part.awake") : t("part.awakeWith", { size: size(part.memoryBytes) });
    case PartState.SLOW: return t("part.slow");
    case PartState.ASLEEP: return t("state.asleep");
    case PartState.OFF: return t("part.off");
    case PartState.TROUBLE: return t("state.trouble");
    case PartState.NOT_INSTALLED: return t("part.missing");
    default: return t("state.unknown");
  }
}

export function Parts({ open }: { open?: string }) {
  const query = useParts();
  const [cut, setCut] = useState(false);
  const known = query.data?.parts.some((part) => part.id === open) ?? false;
  useScene({ view: { at: "cellar", part: known ? open : undefined, cut: known && cut } });
  const toggle = (id: string): void => {
    setCut(false);
    go(id === open ? "/apps/parts" : `/apps/parts/${encodeURIComponent(id)}`, { replace: true, quiet: true });
  };
  return <Loaded query={query}>{(data) => <Cellar data={data} open={open} cut={cut} onCut={setCut} onToggle={toggle} />}</Loaded>;
}

interface CellarProps {
  data: ListPartsResponse;
  open?: string;
  cut: boolean;
  onCut: (cut: boolean) => void;
  onToggle: (id: string) => void;
}

function Cellar({ data: { parts, jobs, toolbox, toolboxCount, memory }, open, cut, onCut, onToggle }: CellarProps) {
  const shown = parts.filter((part) => isInstalled(part) || isWanted(part));
  const used = shown.filter(isWanted);
  const unused = shown.filter((part) => !isWanted(part));
  const row = (part: Part) => <PartRow key={part.id} part={part} open={part.id === open} cut={cut} onCut={onCut} onToggle={onToggle} />;
  const groups = useMemo(() => jobs.map((job) => ({ ...job, members: used.filter((part) => part.job === job.id) })).filter((job) => job.members.length), [jobs, used]);
  const stray = used.filter((part) => !jobs.some((job) => job.id === part.job));
  return (
    <>
      <Title sub={shown.length > PLACES ? t("parts.count", { count: shown.length, awake: shown.filter(isAwake).length }) : t("parts.byThemselves")}>{t("parts.title")}</Title>
      <AppTabs at="/apps/parts" />
      <Gauge memory={memory} />
      {!shown.length ? <p className="sub">{t("parts.none")}</p> : null}
      {used.length <= PLACES ? <ul className="rows">{used.map(row)}</ul> : (
        <>
          {groups.map(({ id, label, members }) => (
            <Fold key={id} name={`job ${id}`} title={label} note={t("parts.jobNote", { count: members.length, awake: members.filter(isAwake).length })} reveal={members.some((part) => part.id === open)}>
              {() => <Dozen name={`job ${id}`} items={members} render={row} />}
            </Fold>
          ))}
          {stray.length ? <ul className="rows">{stray.map(row)}</ul> : null}
        </>
      )}
      {unused.length ? (
        <Fold name="unused" title={t("parts.unused")} note={few(unused.map((part) => part.name), 2)} reveal={unused.some((part) => part.id === open)}>
          {() => <Dozen name="unused" items={unused} render={row} />}
        </Fold>
      ) : null}
      {toolbox.length ? (
        <Fold name="toolbox" title={t("parts.toolbox")} note={t("parts.toolsNote", { count: toolbox.length })}>
          {() => <Toolbox tools={toolbox} />}
        </Fold>
      ) : toolboxCount ? <p className="fine">{t("parts.tools", { count: toolboxCount })}</p> : null}
    </>
  );
}

/** Small programs. They do nothing until an app calls them, so there is nothing to turn off. */
function Toolbox({ tools }: { tools: Tool[] }) {
  const [find, setFind] = useKept("find tool", "");
  const needle = find.trim().toLowerCase();
  const shown = tools.filter((tool) => `${tool.name} ${tool.line} ${tool.neededBy.map((link) => link.name).join(" ")}`.toLowerCase().includes(needle));
  return (
    <>
      {tools.length > DOZEN ? <Find testId={selectors.parts.find} label={t("apps.find", { count: tools.length })} value={find} onChange={setFind} /> : null}
      {shown.length ? (
        <Dozen name="tools" items={shown} render={(tool) => (
          <li key={tool.id} className="arow">
            <Words name={tool.name} note={[sentence(tool.line), tool.neededBy.length ? t("parts.toolFor", { names: few(tool.neededBy.map((link) => link.name), 2) }) : ""].filter(Boolean).join(" ")} />
            {tool.installed ? null : <span className="side">{t("part.missing")}</span>}
          </li>
        )} />
      ) : <p className="sub">{t("apps.noMatch")}</p>}
    </>
  );
}

function PartRow({ part, open, cut, onCut, onToggle }: { part: Part; open: boolean } & Pick<CellarProps, "cut" | "onCut" | "onToggle">) {
  const { working } = useChange();
  return (
    <li className="part" data-open={open || undefined}>
      <button type="button" className="row" aria-expanded={open} onClick={() => { onToggle(part.id); }}>
        <Words name={part.name} note={working(part.id) ? t("state.working") : partStatus(part)} />
        <span className="side">{part.neededBy.length ? t("apps.count", { count: part.neededBy.length }) : ""}</span>
      </button>
      {open ? <PartInside part={part} cut={cut} onCut={onCut} /> : null}
    </li>
  );
}

function PartInside({ part, cut, onCut }: { part: Part } & Pick<CellarProps, "cut" | "onCut">) {
  const { ask, working } = useChange();
  const { data: here } = useAppsHere();
  const needs = part.neededBy.filter((link) => link.required);
  const likes = part.neededBy.filter((link) => !link.required);
  const keeper = here?.apps.find((app) => app.lock && needs.some((link) => link.id === app.id));
  const { name, product } = part;
  // Nobody misses it, so it may leave altogether.
  const leave = part.neededBy.length || !isInstalled(part) ? null : <Act small look="quiet" disabled={working(part.id)} onPress={() => { void ask([wish.removePart(part.id)], t("done.partGone", { name })); }}>{t("act.remove")}</Act>;
  const stopped = part.state === PartState.OFF || part.state === PartState.TROUBLE || part.state === PartState.NOT_INSTALLED;
  return (
    <div className="pin">
      {needs.length ? <p><b>{t("part.cannotWithout")}</b> {few(needs.map((link) => link.name))}</p> : null}
      {likes.length ? <p><b>{t("part.betterWith")}</b> {few(likes.map((link) => link.name))}</p> : null}
      {part.trouble ? <p>{sentence(part.trouble)}</p> : null}
      <p>
        {[
          product && product !== name ? t("part.product", { product }) : "",
          part.memoryLimitBytes === undefined ? "" : t("part.upTo", { size: size(part.memoryLimitBytes) }),
          part.observedAt && isOld(part.observedAt) ? t("part.seen", { moment: momentOf(part.observedAt) }) : "",
        ].filter(Boolean).join(" ")}
      </p>
      {stopped ? (
        <div className="acts"><Act look="main" disabled={working(part.id)} onPress={() => { void ask([wish.part(part.id, true)], t("done.partOn", { name })); }}>{t(part.state === PartState.TROUBLE ? "act.startAgain" : part.state === PartState.OFF ? "act.turnOn" : "act.add")}</Act>{leave}</div>
      ) : keeper ? <Note icon="lock">{[t("part.keptBy", { name: keeper.name }), sentence(keeper.lock?.reason ?? "")].filter(Boolean).join(" ")}</Note>
        : cut ? <TurnOff part={part} onKeep={() => { onCut(false); }} />
          : <div className="acts"><Act small disabled={working(part.id)} onPress={() => { onCut(true); }}>{t("act.turnOff")}</Act>{leave}</div>}
    </div>
  );
}

/**
 * Who loses it, before the yes. The house shows the same: its pipes go dark. Apps that cannot work without it
 * go to the attic in the same plan, because turning it off alone would leave them broken.
 */
function TurnOff({ part, onKeep }: { part: Part; onKeep: () => void }) {
  const { approve, busy } = useChange();
  const needs = part.neededBy.filter((link) => link.required);
  const ids = needs.map((link) => link.id).join(" ");
  const wishes = useMemo(() => [...ids.split(" ").filter(Boolean).map((id) => wish.mode(id, Mode.PUT_AWAY)), wish.part(part.id, false)], [ids, part.id]);
  const { data: plan, error } = usePlan(wishes);
  const reading = useReading(plan);
  const blocked = (plan?.blockers.length ?? 0) > 0;
  const said = plan ? [...plan.blockers, ...plan.warnings] : [];
  return (
    <div role="group" aria-label={t("act.turnOff")}>
      {said.map((line) => <Note key={line} icon="mind">{sentence(line)}</Note>)}
      {needs.length ? <Note icon="mind">{t("part.goAway", { count: needs.length, names: and(needs.map((link) => link.name)) })}</Note> : null}
      <ChangedMeanwhile reading={reading} />
      {plan && !said.length && !needs.length ? <Note>{t("part.nobodyLoses")}</Note> : null}
      {error ? <Note tone="bad" icon="mind">{sentence(reason(error))}</Note> : null}
      <div className="acts">
        {blocked ? null : (
          <Yes reading={reading} small disabled={busy} onPress={() => { if (plan) void approve(plan, wishes, t("done.partOff", { name: part.name })).then(onKeep); }}>
            {needs.length ? t("part.bothOff", { count: needs.length, app: needs[0]?.name, name: part.name }) : t(said.length ? "act.turnOffAnyway" : "act.turnOff")}
          </Yes>
        )}
        <Press small look="main" onClick={onKeep}>{t("act.keepIt")}</Press>
      </div>
    </div>
  );
}
