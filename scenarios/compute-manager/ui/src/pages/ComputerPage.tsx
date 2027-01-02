import {
  Button, ComputerProblems, DayTicks, DayTrack, HardwarePicture, Locked, Note, ReadingTile, Switch, TaskRow, TextButton, canTakeTasks, cx, dayItems, explain, isDown, isLocked, isMissing, isOver, isRented, looksOnly, partsOf, pill,
  seen, sliceItems, specs, trackStart, useCompute, useComputer, useOperations, useRefresh, useSay, useTasks, useProblem,
} from "@vrooli/compute-ui";
import type { Computer } from "@vrooli/proto-types/compute-manager/v1/computers/computers_pb";
import { ComputerState, Tenure } from "@vrooli/proto-types/compute-manager/v1/computers/computers_pb";
import { ArrowLeft, Activity, Bot, CalendarPlus, Download, ExternalLink, Lock, MonitorUp, Pencil, Power, ShieldCheck, Unplug } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";

import { paths } from "../app/paths";
import { StaleNote } from "../components/StaleNote";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { PageTitle } from "../layout/PageTitle";
import { PayBox } from "./computer/PayBox";

function Back() {
  const { t } = useTranslation();
  return <Link className="cm-back" to={paths.home}><ArrowLeft size={18} aria-hidden="true" />{t(strings.one.back)}</Link>;
}

export default function ComputerPage() {
  const { id = "" } = useParams();
  const { t } = useTranslation();
  const query = useComputer(id);
  const { open } = useCompute();
  const navigate = useNavigate();
  const known = query.data?.computer;
  const gone = isMissing(query.error) || known?.state === ComputerState.ENDED;
  const rentalId = known?.rental?.rentalId;
  // It was here until a moment ago. What proves it's gone takes its place.
  useEffect(() => {
    if (!gone || !rentalId) return;
    // Not a promise under BrowserRouter, though its type allows one.
    Promise.resolve(navigate(paths.home, { replace: true })).catch(() => undefined);
    open({ kind: "receipt", rentalId });
  }, [gone, rentalId, navigate, open]);
  const computer = gone ? undefined : known;
  if (!computer) {
    return (
      <>
        <Back />
        {gone ? (
          <div className="vc-none">
            <PageTitle className="cm-quiet">{t(strings.one.missing)}</PageTitle>
            <Link className="vc-link" to={`${paths.home}?show=ended`}>{t(strings.one.seeEnded)}</Link>
          </div>
        ) : query.isError ? <StaleNote query={query} /> : <div className="cm-hero cm-dull" aria-busy="true" />}
      </>
    );
  }
  return (
    <>
      <Back />
      <StaleNote query={query} />
      <Hero computer={computer} />
      <ComputerProblems computer={computer} data-testid={selectors.computer.problems} />
      {isRented(computer) && <RegistrationNotice computer={computer} />}
      <MayBe computer={computer} />
      <ul className="cm-tiles" aria-label={t(strings.one.readings)} data-testid={selectors.computer.readings}>
        {partsOf(computer.hardware).map((part) => <ReadingTile key={part} computer={computer} part={part} history={query.data?.history ?? []} />)}
      </ul>
      <div className="cm-cols">
        <Tasks computer={computer} />
        <aside className="cm-aside">
          {/* One that never started costs nothing, and the top of the page says so. */}
          {computer.state !== ComputerState.NEVER_STARTED && <PayBox computer={computer} />}
          <MoreDetail computer={computer} />
          <Manage computer={computer} />
        </aside>
      </div>
    </>
  );
}

function Hero({ computer }: { computer: Computer }) {
  const { t } = useTranslation();
  const say = useSay();
  const { open, go } = useCompute();
  const { text, tone } = pill(computer, say);
  const down = isDown(computer);
  return (
    <section className={cx("cm-hero", down && "cm-dull")}>
      <div>
        <em className={cx(tone === "hot" && "cm-hot")} data-testid={selectors.computer.state}>{text}</em>
        <PageTitle>{computer.name}</PageTitle>
        <p>{say.f.dots([specs(computer.hardware, say), computer.hardware?.os, seen(computer, say)])}</p>
        <div className="cm-acts">
          <Button look="mint" icon={CalendarPlus} disabled={!canTakeTasks(computer)} onClick={() => { open({ kind: "plan", computerId: computer.id }); }}>{t(strings.one.plan)}</Button>
          {computer.screenUrl && !down && <Button look="clear" icon={MonitorUp} onClick={() => { go({ to: "url", href: computer.screenUrl }); }}>{t(strings.one.screen)}</Button>}
        </div>
      </div>
      <HardwarePicture kind={computer.hardware?.picture} />
    </section>
  );
}

/** It says it's one that was here before. Only the person can know, so nothing happens by itself. */
function RegistrationNotice({ computer }: { computer: Computer }) {
  const { data } = useOperations();
  const step = data?.operations
    .filter((operation) => operation.computerId === computer.id)
    .flatMap((operation) => operation.steps)
    .find((item) => item.kind === "join" && item.state === "working" && item.detail);
  return step ? <Note>{step.detail}</Note> : null;
}

function MayBe({ computer }: { computer: Computer }) {
  const { t } = useTranslation();
  const { f, open } = useCompute();
  const old = computer.looksLike;
  if (!old) return null;
  return (
    <Note>
      {t(strings.one.mayBe, { name: old.name, when: old.lastSeenAt ? f.when(old.lastSeenAt) : "–" })}{" "}
      <TextButton onClick={() => { open({ kind: "end", computerId: old.computerId }); }}>{t(strings.one.mayBeDo, { name: old.name })}</TextButton>
    </Note>
  );
}

/** Installs something on it, and says how that goes. */
function useSetUp(computer: Computer, what: "tasks" | "system_monitor") {
  const { t } = useTranslation();
  const { clients, w } = useCompute();
  const refresh = useRefresh();
  const [asking, setAsking] = useState(false);
  const [problem, setProblem] = useProblem();
  const setup = computer.setup?.what === what ? computer.setup : undefined;
  return {
    working: asking || setup?.state === "working",
    /** Set when a person has to finish it somewhere else. */
    waiting: setup?.state === "needs_you" ? { why: setup.reason || t(strings.one.needsYou), url: setup.openUrl } : undefined,
    problem: problem || (setup?.state === "failed" ? t(strings.one.setUpFailed, { reason: setup.reason }) : ""),
    start: () => {
      setAsking(true);
      setProblem("");
      clients.computers.setUpComputer({ id: computer.id, what })
        .then(refresh)
        .catch((error: unknown) => { setProblem(explain(error, w)); })
        .finally(() => { setAsking(false); });
    },
  };
}

/** Starts setting it up, or sends the person to where they finish it. */
function SetUpButton({ setUp, label, busy, allows }: { setUp: ReturnType<typeof useSetUp>; label: string; busy: string; allows?: string }) {
  const { t } = useTranslation();
  const { go } = useCompute();
  const { waiting, problem, working, start } = setUp;
  return (
    <>
      {problem && <div role="alert"><Note hot>{problem}</Note></div>}
      {waiting ? <Note hot>{waiting.why}</Note> : allows && !working && <Note icon={ShieldCheck}>{allows}</Note>}
      {waiting?.url
        ? <Button icon={ExternalLink} onClick={() => { go({ to: "url", href: waiting.url }); }}>{t(strings.one.finishSetUp)}</Button>
        : <Button icon={Download} busy={working} onClick={start}>{working ? busy : label}</Button>}
    </>
  );
}

/** Who keeps this computer from doing everything there, and where that is lifted. Joining alone sets no limit. */
function limitOf({ thisComputer, nodeId, ownLimit, grantLevel }: Computer) {
  if (thisComputer || nodeId === "") return undefined;
  if (grantLevel === "operate") return ownLimit ? strings.one.operateThere : strings.one.operateHere;
  if (grantLevel === "read" || grantLevel === "none") return ownLimit ? strings.one.lookThere : strings.one.lookHere;
  return undefined;
}

function Tasks({ computer }: { computer: Computer }) {
  const { t } = useTranslation();
  const { f, now } = useSay();
  const query = useTasks(computer.id);
  const setUp = useSetUp(computer, "tasks");
  const tasks = query.data?.tasks.filter((task) => !isOver(task));
  // System Monitor may be away. What Compute Manager last heard still says what is on.
  const items = tasks ? dayItems(tasks, now) : sliceItems(computer.tasks);
  const from = trackStart(now);
  const joined = computer.nodeId !== "" || computer.state === ComputerState.PLANNED || computer.state === ComputerState.STARTING;
  // Scenario names are the only names it gives them.
  const limit = joined ? limitOf(computer) : undefined;
  const unread = (query.data?.unreadApps ?? []).map((app) => app.split("-").join(" "));
  const empty = tasks ? tasks.length === 0 : computer.tasks.length === 0;
  return (
    <section className="cm-box" data-testid={selectors.computer.tasks}>
      <h2>{t(strings.one.tasks)}</h2>
      {limit && <Note icon={Lock}>{t(limit, { name: computer.name })}</Note>}
      {joined && looksOnly(computer) ? null : !joined ? (
        <>
          <p className="vc-none">{t(strings.one.bare)}</p>
          <SetUpButton setUp={setUp} label={t(strings.one.setUp)} busy={t(strings.one.settingUp)} allows={t(strings.one.setUpJoins)} />
        </>
      ) : empty ? (
        !tasks && isLocked(query.error) ? <Locked /> : query.isError || (!computer.tasksKnown && !tasks) ? <p className="vc-none">{t(strings.one.tasksOld)}</p> : <p className="vc-none">{t(strings.one.noTasks)}</p>
      ) : (
        <>
          <div className="cm-day"><DayTicks from={from} /><DayTrack items={items} computer={computer} from={from} /></div>
          {tasks
            ? <ul className="vc-tasks">{tasks.map((task) => <li key={task.id}><TaskRow task={task} computer={computer} /></li>)}</ul>
            : isLocked(query.error) ? <Locked /> : query.isError && <p>{t(strings.one.tasksOld)}</p>}
        </>
      )}
      {joined && unread.length > 0 && <p className="cm-fine">{t(strings.one.unread, { apps: f.list(unread) })}</p>}
    </section>
  );
}

/** What System Monitor adds, for the person who wants to know everything. */
function MoreDetail({ computer }: { computer: Computer }) {
  const { t } = useTranslation();
  const { go } = useCompute();
  const setUp = useSetUp(computer, "system_monitor");
  const url = computer.systemMonitorUrl;
  if (!url && (isDown(computer) || computer.nodeId === "")) return null;
  return (
    <section className="cm-vega">
      <svg viewBox="0 0 320 70" preserveAspectRatio="none" aria-hidden="true">
        <path d="M0 52C18 50 24 30 40 34s18 22 36 18 20-38 38-34 16 30 34 28 20-20 36-16 20 24 38 18 18-34 36-30 22 24 62 12" fill="none" stroke="#5CE9D3" strokeWidth="2" vectorEffect="non-scaling-stroke" />
      </svg>
      <h2>{t(url ? strings.one.monitorHas : strings.one.monitorGet)}</h2>
      <p>{t(strings.one.monitorText)}</p>
      {url
        ? <Button icon={Activity} onClick={() => { go({ to: "url", href: url }); }}>{t(strings.one.monitorOpen)}</Button>
        : <SetUpButton setUp={setUp} label={t(strings.one.monitorInstall)} busy={t(strings.one.monitorInstalling)} />}
    </section>
  );
}

const CAN_END = [ComputerState.ON, ComputerState.NOT_ANSWERING, ComputerState.STARTING, ComputerState.PARKED, ComputerState.PLANNED];

function Manage({ computer }: { computer: Computer }) {
  const { t } = useTranslation();
  const { clients, go, open, say, w } = useCompute();
  const refresh = useRefresh();
  // What was just chosen, until the server says the same.
  const [chosen, setChosen] = useState<{ agentsAllowed?: boolean; neverSuggest?: boolean; neverRunTasks?: boolean }>({});
  const is = { agentsAllowed: true, neverSuggest: false, neverRunTasks: false, ...computer.preferences, ...chosen };
  const save = (change: typeof chosen) => {
    setChosen({ ...chosen, ...change });
    clients.computers.updateComputer({ id: computer.id, ...change })
      .then(refresh)
      .catch((error: unknown) => { say(explain(error, w)); })
      .finally(() => { setChosen({}); });
  };
  const rented = isRented(computer);
  const monthly = computer.tenure === Tenure.KEPT || computer.tenure === Tenure.FOUND;
  const ending = !rented ? t(strings.one.removeIt)
    : computer.state === ComputerState.PLANNED ? t(strings.one.cancelIt)
      : computer.state === ComputerState.PARKED ? t(strings.one.endIt)
        : monthly ? t(strings.one.endOrPark) : t(strings.one.endNow);
  return (
    <section className="cm-box cm-manage">
      <h2>{t(strings.one.manage)}</h2>
      <TextButton icon={Pencil} onClick={() => { open({ kind: "app", name: "rename", id: computer.id }); }}>{t(strings.one.rename)}</TextButton>
      {!rented && !computer.thisComputer && <Switch label={t(strings.one.runTasks)} on={!is.neverRunTasks} onChange={(on) => { save({ neverRunTasks: !on }); }} />}
      {/* On this computer System Monitor's own setting decides, so there is no second one here. */}
      {!computer.thisComputer
        ? <Switch label={t(strings.one.agents)} on={is.agentsAllowed} onChange={(on) => { save({ agentsAllowed: on }); }} />
        : computer.systemMonitorUrl && <TextButton icon={Bot} onClick={() => { go({ to: "url", href: computer.systemMonitorUrl }); }}>{t(strings.one.agentsHere)}</TextButton>}
      {monthly && <Switch label={t(strings.one.neverSuggest)} on={is.neverSuggest} onChange={(on) => { save({ neverSuggest: on }); }} />}
      {!computer.thisComputer && CAN_END.includes(computer.state) && (
        <TextButton icon={rented ? Power : Unplug} data-testid={selectors.computer.end} onClick={() => { open({ kind: "end", computerId: computer.id }); }}>{ending}</TextButton>
      )}
    </section>
  );
}
