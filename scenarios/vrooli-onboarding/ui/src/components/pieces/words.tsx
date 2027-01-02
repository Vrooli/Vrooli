import { ConnectError } from "@connectrpc/connect";
import { type ReactNode, useEffect, useRef } from "react";
import { WrongComputerError } from "../../api/answer";
import { AppListChanged } from "../../api/appPages";
import { t } from "../../i18n";
import { addressOf, goUp, takeFocus } from "../../lib/router";
import { missingCatalog } from "../../lib/refusal";
import { sentence } from "../../lib/words";
import { Mind, Padlock, Tick } from "./icons";

/** The title of a screen. After a move it takes the focus, so everyone knows where they are. */
export function Title({ children, sub, long }: { children: ReactNode; sub?: ReactNode; long?: boolean }) {
  const title = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (takeFocus()) title.current?.focus({ preventScroll: true });
  }, []);
  return (
    <>
      <h1 ref={title} tabIndex={-1} className={long ? "sentence" : undefined}>{children}</h1>
      {sub ? <p className="sub">{sub}</p> : null}
    </>
  );
}

export const Back = ({ to, children }: { to: string; children: ReactNode }) => (
  <a className="back" href={addressOf(to)} onClick={(event) => { event.preventDefault(); goUp(to); }}>‹ {children}</a>
);

/** Two lines: what it is, and one thing about it. */
export const Words = ({ name, note }: { name: ReactNode; note?: ReactNode }) => (
  <span className="words">
    <b>{name}</b>
    {note ? <span>{note}</span> : null}
  </span>
);

export type Fact = [label: string, value: ReactNode] | false | undefined | "";

export const Facts = ({ facts }: { facts: Fact[] }) => (
  <ul className="facts">
    {facts.filter((fact): fact is [string, ReactNode] => Boolean(fact)).map(([label, value]) => <li key={label}><b>{label}</b><span>{value}</span></li>)}
  </ul>
);

const ICONS = { tick: Tick, lock: Padlock, mind: Mind };

export function Note({ children, icon = "tick", tone }: { children: ReactNode; icon?: keyof typeof ICONS; tone?: "bad" }) {
  const Icon = ICONS[icon];
  return (
    <div className="need" data-tone={tone} role={tone ? "alert" : undefined}>
      <Icon />
      <span>{children}</span>
    </div>
  );
}

interface Answer<T> {
  data?: T;
  error: Error | null;
  refetch: () => unknown;
}

/** What to show for a question: the answer, that it is on its way, or that nobody answered. */
export function Loaded<T>({ query, inside, children }: { query: Answer<T>; /** The screen has its title already. */ inside?: boolean; children: (data: T) => ReactNode }) {
  if (query.data !== undefined && !missingCatalog(query.error) && !(query.error instanceof WrongComputerError || query.error instanceof AppListChanged)) return <>{children(query.data)}</>;
  return <Awaiting query={query} inside={inside} />;
}

/** Keep retry on the same query when routing depends on the answer. */
export function Awaiting({ query, inside }: { query: Pick<Answer<unknown>, "error" | "refetch">; inside?: boolean }) {
  if (!query.error) return <Waiting />;
  const section = missingCatalog(query.error);
  if (section) {
    const title = t(`catalog.${section}`);
    const action = t("catalog.repair");
    return (
      <>
        {inside ? <Note tone="bad" icon="mind">{title} {action}</Note> : <Title sub={action}>{title}</Title>}
        <div className="acts"><button type="button" className="mainlink" onClick={() => { void query.refetch(); }}>{t("catalog.check")}</button></div>
      </>
    );
  }
  const wrong = query.error instanceof WrongComputerError;
  const changed = query.error instanceof AppListChanged;
  const title = t(changed ? "wait.listChanged" : wrong ? "wait.wrong" : "wait.failed");
  const hint = t(changed ? "wait.listAgain" : wrong ? "wait.wrongHint" : "wait.failedHint");
  const message = wrong || changed ? undefined : sentence(ConnectError.from(query.error).rawMessage);
  if (inside) {
    return (
      <>
        <Note tone="bad" icon="mind">{title} {message ?? hint}</Note>
        <div className="acts"><button type="button" className="textbutton" onClick={() => { void query.refetch(); }}>{t("act.tryAgain")}</button></div>
      </>
    );
  }
  return (
    <>
      <Title sub={hint}>{title}</Title>
      {message && <p className="fine">{message}</p>}
      <div className="acts"><button type="button" className="textbutton" onClick={() => { void query.refetch(); }}>{t("act.tryAgain")}</button></div>
    </>
  );
}

/** While an answer is on its way. Quick answers never show it. */
export const Waiting = () => <p className="sub" role="status">{t("wait.looking")}</p>;
