import {
  Button, Note, Pick, Slider, TextButton, amountOf, cx, explain, hereName, useAccounts, useCompute, useComputers, useLimit, useRefresh, useSay, useSession, useWatcher, toDate,
} from "@vrooli/compute-ui";
import type { Account, SpendingLimit } from "@vrooli/proto-types/compute-manager/v1/accounts/accounts_pb";
import { Permission } from "@vrooli/proto-types/compute-manager/v1/accounts/accounts_pb";
import type { Money } from "@vrooli/proto-types/compute-manager/v1/shared/money_pb";
import { WatchState } from "@vrooli/proto-types/compute-manager/v1/watch/watch_pb";
import { CircleHelp, KeyRound, Plus } from "lucide-react";
import { useRef, useState } from "react";

import { isConnected } from "../account/connected";
import { StaleNote } from "../components/StaleNote";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { LOCALE_CODES, getCurrentLocale, getLocaleConfig, setLocale, useTranslation } from "../i18n";
import { PageTitle } from "../layout/PageTitle";
import { AgentAllowances } from "./AgentAllowances";

/** The server calls it quiet after this long. A shorter silence means it is there and won't take the list. */
const SILENT_AFTER_MS = 5 * 60_000;

type Amount = Pick<Money, "currency" | "micros">;
const whole = (currency: string, amount: number): Amount => ({ currency, micros: BigInt(Math.round(amount * 1_000_000)) });

export default function AccountsPage() {
  const { t } = useTranslation();
  const { open } = useCompute();
  const accounts = useAccounts();
  // Reached in a way that already proves the owner, so a forgotten password can be replaced here.
  const canSetPassword = useSession(true).data?.newPassword === true;
  return (
    <>
      <header className="cm-h">
        <div><PageTitle>{t(strings.accounts.title)}</PageTitle><p>{t(strings.accounts.subtitle)}</p></div>
        <div className="cm-acts">
          <Button look="go" icon={Plus} onClick={() => { open({ kind: "app", name: "account" }); }}>{t(strings.common.connectAccount)}</Button>
        </div>
      </header>
      <StaleNote query={accounts} />
      <div className="cm-cols cm-even">
        <div className="cm-stack">
          <section className="cm-box" aria-busy={accounts.isPending} data-testid={selectors.accounts.providers}>
            <h2>{t(strings.accounts.providers)}</h2>
            <Providers accounts={accounts.data?.accounts.filter(isConnected)} />
          </section>
          <Watch />
        </div>
        <div className="cm-stack">
          <section className="cm-box"><Limit /><AgentAllowances /></section>
          {canSetPassword && <TextButton icon={KeyRound} onClick={() => { open({ kind: "sign-in" }); }}>{t(strings.accounts.newPassword)}</TextButton>}
          <Language />
        </div>
      </div>
    </>
  );
}

function Providers({ accounts }: { accounts: readonly Account[] | undefined }) {
  const { t } = useTranslation();
  const { f, w, open } = useCompute();
  if (!accounts) return <div className="cm-room" />;
  if (!accounts.length) return <p className="vc-none">{t(strings.accounts.none)}</p>;
  const state = (account: Account): string => {
    if (account.keyState === "refused") return t(strings.accounts.locked);
    if (account.keyState === "unreachable") return t(strings.accounts.unreachable);
    return t(account.permission === Permission.RENT ? strings.accounts.rent : strings.accounts.look);
  };
  return (
    <ul className="cm-places">
      {accounts.map((account) => {
        const refused = account.keyState === "refused";
        const change = () => { open({ kind: "app", name: "account", id: account.providerId }); };
        return (
          <li key={account.providerId}>
            <b className="cm-mark" aria-hidden="true">{account.providerName.slice(0, 1)}</b>
            <span>
              <b>{account.providerName}</b>
              <small className={cx(refused && "cm-hot")}>{state(account)}</small>
            </span>
            {account.monthSoFar && (
              <strong>
                {f.money(account.monthSoFar)}
                {/* Without its bill, only our own count is left. */}
                {account.keyState !== "ok" && <small>{t(strings.accounts.ourCount)}</small>}
              </strong>
            )}
            {refused
              ? <Button look="go" onClick={change}>{w.alert.keyDo}</Button>
              : <Button aria-label={t(strings.accounts.changeAt, { provider: account.providerName })} onClick={change}>{t(strings.accounts.change)}</Button>}
          </li>
        );
      })}
    </ul>
  );
}

function Watch() {
  const { t } = useTranslation();
  const { f, w, open } = useCompute();
  const { now } = useSay();
  const here = hereName(useComputers().data?.computers, w);
  const query = useWatcher();
  const watcher = query.data?.watcher;
  const name = watcher?.computerName ?? "";
  const heard = watcher?.lastHeardAt;
  const text = (): string => {
    switch (watcher?.state) {
      case WatchState.WATCHING: return [t(strings.accounts.watching, { name, here }), heard && t(strings.accounts.lastCheck, { when: f.when(heard) })].filter(Boolean).join(" ");
      case WatchState.INSTALLING: return t(strings.accounts.watchInstalling, { name });
      case WatchState.QUIET: return heard && now.getTime() - toDate(heard).getTime() < SILENT_AFTER_MS ? t(strings.accounts.watchNotTaking, { name, here }) : t(strings.accounts.watchQuiet, { name, here, when: heard ? f.when(heard) : "–" });
      case WatchState.CLOCK_WRONG: return t(strings.accounts.watchClock, { name, here });
      case WatchState.KEY_REFUSED: return t(strings.accounts.watchKey, { name });
      default: return t(strings.accounts.notWatching, { here });
    }
  };
  const chosen = watcher !== undefined && watcher.state !== WatchState.NONE && watcher.state !== WatchState.UNSPECIFIED;
  const broken = chosen && watcher.state !== WatchState.WATCHING && watcher.state !== WatchState.INSTALLING;
  return (
    <section className="cm-box" aria-busy={query.isPending} data-testid={selectors.accounts.watcher}>
      <h2>{t(strings.accounts.watchTitle)}</h2>
      {watcher ? (
        <>
          {broken ? <Note hot>{text()}{watcher.reason && ` ${watcher.reason}`}</Note> : <p>{text()}</p>}
          {/* The old one keeps the promise until the new one holds the list. */}
          {watcher.next?.computerName && <p>{t(strings.accounts.watchNext, { name: watcher.next.computerName })}</p>}
          {watcher.leaving.length > 0 && <p>{t(strings.accounts.watchLeaving, { names: f.list(watcher.leaving.map((one) => one.computerName)) })}</p>}
          <TextButton onClick={() => { open({ kind: "app", name: "watcher" }); }}>{t(chosen ? strings.accounts.watchChange : strings.accounts.watchChoose)}</TextButton>
        </>
      ) : <div className="cm-room" />}
    </section>
  );
}

const STEP = 10;
const LEAST = 50;
const USUAL_MOST = 500;

function Limit() {
  const query = useLimit();
  const { t } = useTranslation();
  const limit = query.data?.limit;
  return (
    <>
      <h2>{t(strings.accounts.limit)}</h2>
      {limit ? <LimitSlider limit={limit} /> : <div className="cm-room" aria-busy={query.isPending} />}
    </>
  );
}

function LimitSlider({ limit }: { limit: SpendingLimit }) {
  const { t } = useTranslation();
  const { clients, f, w, say, now } = useCompute();
  const refresh = useRefresh();
  // What the person pulled it to, until the server says the same.
  const [pulled, setPulled] = useState<number>();
  const sent = useRef<number>(undefined);
  const currency = limit.monthly?.currency ?? limit.due?.currency ?? limit.suggested?.currency ?? "USD";
  const set = limit.monthly && amountOf(limit.monthly);
  const value = pulled ?? set ?? (limit.suggested ? amountOf(limit.suggested) : LEAST);
  const due = limit.due ? amountOf(limit.due) : 0;
  const money = (amount: number) => f.money(whole(currency, amount) as Money);
  const save = (amount: number) => {
    if (amount === (sent.current ?? set)) return;
    sent.current = amount;
    clients.accounts.setLimit({ monthly: whole(currency, amount) })
      .then(refresh)
      .catch((error: unknown) => { say(explain(error, w)); })
      .finally(() => {
        if (sent.current !== amount) return;
        sent.current = undefined;
        setPulled(undefined);
      });
  };
  // A limit set elsewhere may be past the usual ends, and is still shown where it is.
  const least = Math.min(LEAST, set === undefined ? LEAST : Math.max(STEP, Math.floor(set / STEP) * STEP));
  const most = Math.max(USUAL_MOST, Math.ceil(Math.max(set ?? 0, due) / 100) * 100);
  const over = set !== undefined && due > value ? due - value : 0;
  const last = limit.monthEndsAt ? new Date(Number(limit.monthEndsAt.seconds) * 1000 - 1) : now;
  return (
    <div data-testid={selectors.accounts.limit}>
      <div className="cm-slide">
        <span>{t(strings.accounts.due, { money: f.money(limit.due ?? whole(currency, 0) as Money), day: f.day(last) })}</span>
        <output>{money(value)}</output>
        <Slider label={t(strings.accounts.limit)} value={value} min={least} max={most} step={STEP} text={money(value)} onChange={setPulled} {...(set === undefined ? {} : { onSettle: save })} />
      </div>
      <p role="status">
        {set === undefined ? t(strings.accounts.limitNone)
          : over > 0 ? <><b>{t(strings.accounts.over, { money: money(over) })}</b> {t(strings.accounts.overText)}</>
            : t(strings.accounts.limitText)}
      </p>
      {limit.withoutPrice.length > 0 && <Note icon={CircleHelp}>{t(limit.withoutPrice.length > 1 ? strings.accounts.uncountedMany : strings.accounts.uncounted, { names: f.list(limit.withoutPrice) })}</Note>}
      {set === undefined && <Button look="go" className="cm-set" onClick={() => { save(value); }}>{t(strings.accounts.limitSet, { money: money(value) })}</Button>}
    </div>
  );
}

function Language() {
  const { t } = useTranslation();
  return (
    <section className="cm-box cm-language" data-testid={selectors.accounts.language}>
      <Pick
        label={t(strings.accounts.language)}
        value={getCurrentLocale()}
        options={LOCALE_CODES.map((code) => ({ value: code, label: getLocaleConfig(code).nativeLabel }))}
        onChange={(value) => {
          const code = LOCALE_CODES.find((one) => one === value);
          if (code) void setLocale(code);
        }}
      />
    </section>
  );
}
