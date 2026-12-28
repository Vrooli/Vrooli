import { AlsoKnow, Button, Locked, Note, Panel, PanelLoading, Spinner, TextButton, explain, isLocked, useAccounts, useCompute, useRefresh, useProblem } from "@vrooli/compute-ui";
import type { Account, FoundComputer } from "@vrooli/proto-types/compute-manager/v1/accounts/accounts_pb";
import { Permission } from "@vrooli/proto-types/compute-manager/v1/accounts/accounts_pb";
import { useQuery } from "@tanstack/react-query";
import { Check, ExternalLink, KeyRound, Search, Unplug } from "lucide-react";
import { useEffect, useState } from "react";

import { isConnected } from "../account/connected";
import { keyPage, type Level } from "../account/keyPage";
import { basename } from "../app/basename";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

/**
 * Connects a provider, changes what may be done there, or lets go of it. The
 * key itself is typed on the credential authority's own page, never here.
 */
export default function AccountPanel({ startAt, asked }: { startAt: string; asked: string | undefined }) {
  const { t } = useTranslation();
  const { w } = useCompute();
  const [providerId, setProviderId] = useState(startAt);
  const query = useAccounts();
  const title = t(strings.common.connectAccount);
  if (query.isPending) return <PanelLoading title={title} />;
  if (!query.data) return <Panel title={title}><div role="alert"><Note hot>{explain(query.error, w)}</Note></div></Panel>;
  const account = query.data.accounts.find((one) => one.providerId === providerId);
  if (!account) return <Choose accounts={query.data.accounts} onChoose={setProviderId} />;
  return <One key={providerId} account={account} asked={asked === "rent" || asked === "back-rent" ? Permission.RENT : undefined} back={asked?.startsWith("back-") === true} onBack={startAt ? undefined : () => { setProviderId(""); }} />;
}

function Choose({ accounts, onChoose }: { accounts: readonly Account[]; onChoose: (id: string) => void }) {
  const { t } = useTranslation();
  const { w } = useCompute();
  return (
    <Panel title={t(strings.common.connectAccount)}>
      <ul className="cm-places" data-testid={selectors.account.providers}>
        {accounts.map((account) => (
          <li key={account.providerId}>
            <b className="cm-mark" aria-hidden="true">{account.providerName.slice(0, 1)}</b>
            <span><b>{account.providerName}</b></span>
            {isConnected(account)
              ? <small className="cm-ok"><Check size={18} aria-hidden="true" />{t(strings.account.connected)}</small>
              : <Button aria-label={w.gate.connectDo(account.providerName)} onClick={() => { onChoose(account.providerId); }}>{t(strings.account.connect)}</Button>}
          </li>
        ))}
      </ul>
    </Panel>
  );
}

const savedWords = (t: ReturnType<typeof useTranslation>["t"], provider: string, level: Level): string =>
  t(strings.account.saved, { provider, level: t(level === Permission.RENT ? strings.accounts.rent : strings.accounts.look) });

type Step = { at: "choose" } | { at: "key"; account: Account; url: string; back?: boolean } | { at: "found"; found: readonly FoundComputer[] };

interface OneProps {
  account: Account;
  asked: Level | undefined;
  /** Just came back from the page that takes the key. */
  back: boolean;
  onBack: (() => void) | undefined;
}

function One({ account, asked, back, onBack }: OneProps) {
  const { t } = useTranslation();
  const { close, say } = useCompute();
  // Someone who comes back is shown what the key found, whether or not it was connected before.
  const [knownBefore] = useState(() => !back && isConnected(account));
  const [step, setStep] = useState<Step>(back ? { at: "key", account, url: "", back } : { at: "choose" });
  const [level, setLevel] = useState<Level>(asked ?? (account.permission === Permission.RENT ? Permission.RENT : Permission.LOOK));
  switch (step.at) {
    case "key":
      return <Key account={step.account} url={step.url} back={step.back === true} level={level} onBack={() => { setStep({ at: "choose" }); }} onFound={(found) => {
        // A new key for an account whose computers are already here has nothing to show.
        if (!knownBefore || found.length) {
          setStep({ at: "found", found });
          return;
        }
        close();
        say(savedWords(t, account.providerName, level));
      }}
      />;
    case "found":
      return <Found account={account} level={level} found={step.found} stays={asked !== undefined} />;
    default:
      return <Allow account={account} level={level} onLevel={setLevel} onBack={onBack} onKey={(next, url) => { setStep({ at: "key", account: next, url }); }} />;
  }
}

interface AllowProps {
  account: Account;
  level: Level;
  onLevel: (level: Level) => void;
  onBack: (() => void) | undefined;
  onKey: (account: Account, url: string) => void;
}

function Allow({ account, level, onLevel, onBack, onKey }: AllowProps) {
  const { t } = useTranslation();
  const { clients, w, close, say } = useCompute();
  const refresh = useRefresh();
  const [working, setWorking] = useState(false);
  const [problem, setProblem] = useProblem();
  const provider = account.providerName;
  const joined = isConnected(account);
  const broken = joined && account.keyState === "refused";
  const ways = [
    { is: Permission.LOOK, icon: Search, title: t(strings.account.look), note: t(strings.account.lookNote) },
    { is: Permission.RENT, icon: KeyRound, title: t(strings.account.rent), note: t(strings.account.rentNote) },
  ] as const;

  const attempt = async (act: () => Promise<void>) => {
    setWorking(true);
    setProblem("");
    try {
      await act();
    } catch (error) {
      setProblem(explain(error, w));
    } finally {
      setWorking(false);
    }
  };
  const save = () => attempt(async () => {
    if (joined && !broken && level === account.permission) {
      close();
      return;
    }
    const { account: next, keyPromptUrl } = await clients.accounts.connect({ providerId: account.providerId, permission: level });
    await refresh();
    if (keyPromptUrl) {
      onKey(next ?? account, keyPromptUrl);
      return;
    }
    close();
    say(savedWords(t, provider, level));
  });
  return (
    <Panel
      title={joined ? provider : t(strings.account.connectAt, { provider })}
      {...(onBack ? { onBack } : {})}
      footer={(
        <>
          {problem && <div role="alert"><Note hot>{problem}</Note></div>}
          <Button look="go" busy={working} onClick={() => { void save(); }}>{broken ? w.gate.keyDo(provider) : joined ? t(strings.account.save) : t(strings.account.signIn, { provider })}</Button>
        </>
      )}
    >
      {account.problem && <Note hot>{account.problem}</Note>}
      <h3 id="allow">{t(strings.account.what)}</h3>
      <div className="vc-two-ways" role="group" aria-labelledby="allow">
        {ways.map(({ is, icon: Icon, title, note }) => (
          <button key={is} type="button" aria-pressed={level === is} onClick={() => { onLevel(is); }}><Icon size={20} aria-hidden="true" /><b>{title}</b><small>{note}</small></button>
        ))}
      </div>
      <p>{t(account.hasSmallKeys ? strings.account.smallKey : strings.account.fullKey, { provider })} {t(strings.account.everyUse)}</p>
      {account.unproven && <Note>{account.unproven}</Note>}
      {joined && <Disconnect account={account} />}
    </Panel>
  );
}

function Disconnect({ account }: { account: Account }) {
  const { t } = useTranslation();
  const { clients, f, w, close, say } = useCompute();
  const refresh = useRefresh();
  const [sure, setSure] = useState(false);
  const [working, setWorking] = useState(false);
  const [problem, setProblem] = useProblem();
  const provider = account.providerName;
  const review = useQuery({
    queryKey: ["compute", "disconnect", account.providerId],
    queryFn: ({ signal }) => clients.accounts.reviewDisconnect({ providerId: account.providerId }, { signal }),
    enabled: sure,
    gcTime: 0,
  });
  if (!sure) return <TextButton icon={Unplug} onClick={() => { setSure(true); }}>{t(strings.account.disconnect, { provider })}</TextButton>;
  if (review.isPending) return <Spinner>{w.common.loading}</Spinner>;
  const names = review.data?.consequences.filter((one) => one.kind === "keeps_charging")
    .map((one) => (one.monthly ? t(strings.account.stillCosts, { name: one.subject, price: w.computer.aMonth(f.money(one.monthly)) }) : one.subject)) ?? [];
  // What else goes out of sight: tasks, later rounds, and the watcher.
  const said = (kind: string) => review.data?.consequences.filter((one) => one.kind === kind) ?? [];
  const tasks = said("task_unseen").map((one) => one.subject);
  const also = [
    tasks.length > 0 && t(strings.account.tasksThere, { names: f.list(tasks) }),
    said("tasks_unknown").length > 0 && t(strings.account.tasksThereUnknown),
    ...said("rounds_stop").map((one) => t(strings.account.roundsStop, { name: one.subject })),
    said("watcher_lost").length > 0 && t(strings.account.watcherThere),
  ].filter(Boolean).join(" ");
  const failed = problem || (review.isError ? explain(review.error, w) : "");
  // The kinds said above, in one sentence. Anything else the review says is shown below it.
  const worded = ["keeps_charging", "task_unseen", "tasks_unknown", "rounds_stop", "watcher_lost"];
  const more = review.data?.consequences.some((one) => !worded.includes(one.kind)) ?? false;
  return (
    <div role="alert">
      <Note hot>
        {failed || review.data?.blockedReason
          || [names.length ? t(names.length > 1 ? strings.account.unseenMany : strings.account.unseen, { names: f.list(names) }) : !also && !more && t(strings.account.nothingThere), also].filter(Boolean).join(" ")}
      </Note>
      <AlsoKnow items={review.data?.consequences ?? []} worded={worded} />
      <Button
        look="danger"
        wide
        busy={working}
        disabled={!review.data || review.data.blockedReason !== ""}
        onClick={() => {
          setWorking(true);
          clients.accounts.disconnect({ providerId: account.providerId })
            .then(refresh)
            .then(() => { close(); say(t(strings.account.didDisconnect, { provider })); })
            .catch((error: unknown) => { setProblem(explain(error, w)); setWorking(false); });
        }}
      >
        {t(strings.account.disconnectAnyway)}
      </Button>
    </div>
  );
}

const LOOK_EVERY_MS = 2000;

interface KeyProps {
  account: Account;
  /** Not known yet for someone who just came back. */
  url: string;
  back: boolean;
  level: Level;
  onBack: () => void;
  onFound: (found: readonly FoundComputer[]) => void;
}

/** What to do at the provider, and the way to the page that takes the key. */
function Key({ account, url, back, level, onBack, onFound }: KeyProps) {
  const { t } = useTranslation();
  const { clients, go, w } = useCompute();
  const refresh = useRefresh();
  const [opened, setOpened] = useState(back);
  const [opening, setOpening] = useState(false);
  const [failed, setFailed] = useProblem();
  const provider = account.providerName;
  const check = useQuery({
    queryKey: ["compute", "check-account", account.providerId],
    queryFn: ({ signal }) => clients.accounts.checkAccount({ providerId: account.providerId }, { signal }),
    enabled: opened,
    refetchInterval: LOOK_EVERY_MS,
    gcTime: 0,
  });
  const now = check.data?.account;
  // A key that only reads still works after more was asked for, so the wait goes on until the new one is there.
  const ready = now?.keyState === "ok" && (now.keyAllows === Permission.UNSPECIFIED || now.keyAllows >= level);
  const found = check.data?.found;
  useEffect(() => {
    if (!ready || !found) return;
    void refresh();
    onFound(found.filter((one) => !one.alreadyListed));
  // Only the first good answer moves on.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ready]);
  // The server says what is wrong with a key better than the address does.
  const problem = now?.problem || (now?.keyState === "refused" ? t(strings.account.keyRefused, { provider }) : "");
  const enter = async () => {
    setOpening(true);
    setFailed("");
    try {
      const to = url || (await clients.accounts.connect({ providerId: account.providerId, permission: level })).keyPromptUrl;
      const { href, leaves } = keyPage(to, { providerId: account.providerId, level, base: basename(), here: window.location });
      if (leaves) {
        window.location.assign(href);
        return;
      }
      setOpened(true);
      if (href) go({ to: "url", href });
    } catch (error) {
      setFailed(explain(error, w));
    }
    setOpening(false);
  };
  return (
    <Panel
      title={provider}
      onBack={onBack}
      footer={<Button look="go" icon={ExternalLink} busy={opening} onClick={() => { void enter(); }}>{t(strings.account.keyDo)}</Button>}
    >
      <p className="vc-big">{t(strings.account.keyTitle)}</p>
      <p>{t(strings.account.keyText)}</p>
      <ol className="vc-join">
        {account.steps.map((step) => (
          <li key={step.id}>
            <b>{step.title}</b>
            {step.instructions && <span>{step.instructions}</span>}
            {step.url && <TextButton icon={ExternalLink} onClick={() => { go({ to: "url", href: step.url }); }}>{new URL(step.url).hostname}</TextButton>}
          </li>
        ))}
      </ol>
      {(failed || problem) && <div role="alert"><Note hot>{failed || problem}</Note></div>}
      {opened && isLocked(check.error) ? <Locked /> : opened && !problem && <Spinner>{t(strings.account.keyWaiting)}</Spinner>}
    </Panel>
  );
}

function Found({ account, level, found, stays }: { account: Account; level: Level; found: readonly FoundComputer[]; stays: boolean }) {
  const { t } = useTranslation();
  const { f, close, go } = useCompute();
  // From a rental the person goes back to it. Otherwise to the computers that were just found.
  const leave = stays || !found.length;
  return (
    <Panel
      title={account.providerName}
      footer={<Button look="go" onClick={() => { if (leave) close(); else go({ to: "home" }); }}>{t(leave ? strings.account.done : strings.account.add)}</Button>}
    >
      {found.length ? (
        <>
          <p className="vc-big">{t(strings.account.found, { count: found.length, shown: f.number(found.length) })}</p>
          <ul className="vc-fate">
            {found.map((one) => <li key={one.computerId}><b>{one.name}</b>{one.monthly ? t(strings.account.foundMonthly, { summary: one.summary, money: f.money(one.monthly) }) : one.summary}</li>)}
          </ul>
          <p>{t(strings.account.foundText)}</p>
        </>
      ) : (
        <>
          <p className="vc-big">{t(strings.account.nothingThere)}</p>
          <p>{t(level === Permission.RENT ? strings.account.foundNoneRent : strings.account.foundNoneLook)}</p>
        </>
      )}
    </Panel>
  );
}
