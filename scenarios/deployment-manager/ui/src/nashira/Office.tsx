import { OfficeAgents } from "./OfficeAgents";
import { usePendingMessages } from "./pendingMessages";
import type { Draft } from "./Listing";
import { preparation } from "./preparation";
import { useState } from "react";
import {
  useMutation,
  useQueries,
  useQueryClient,
  useQuery,
} from "@tanstack/react-query";
import { ArrowLeft, FileBadge, Moon, Sun } from "lucide-react";
import { request, readShops, type Catalog } from "./shops";
import { OpeningDays } from "./OpeningDays";
import {
  useOffice,
  dueAlerts,
  type Seller,
  type Paper,
  type OfficeData,
} from "./officeState";

import "./office.css";
import { Seal, PaperDialog, PaperCard } from "./OfficePapers";
import { SellerCard } from "./OfficeSeller";
import { Diary } from "./OfficeDiary";
import { OfficeTurn } from "./OfficeTurn";
type Props = {
  focusPaper?: string;
  dark: boolean;
  toggle: () => void;
  apps: string[];
  names?: ReadonlyMap<string, string>;
  plans?: Record<string, { profile: string; planned?: string[] }>;
  listing: (app: string) => void;
  visit?: (app: string, shop: string, profile?: string) => void;
  start?: "turn" | "seller";
  back?: () => void;
};
type Edit = {
  confirm_play_reset?: boolean;
  kind: string;
  id?: string;
  value?: string;
  seller?: Seller;
  record?: { status: string; ends: string };
};
const alerts = [
  ["shop", "A shop closed or broke"],
  ["refund", "Someone wants their money back"],
  ["refusal", "A shop refused a change"],
  ["shopper", "A shopper turned back"],
  ["paper", "A paper runs out in a month"],
] as const;
const tone = {
  expired: "bad",
  soon: "bad",
  missing: "bad",
  ok: "ok",
  waiting: "calm",
};
const stateName = {
  expired: "Expired",
  soon: "Ends soon",
  missing: "Missing",
  ok: "In place",
  waiting: "On its way",
};
export function Office({
  dark,
  toggle,
  apps,
  names,
  plans,
  listing,
  visit,
  start,
  focusPaper,
  back,
}: Props) {
  const pending = usePendingMessages();
  const q = useOffice(),
    client = useQueryClient(),
    data = q.data;
  const [tab, setTab] = useState("Papers"),
    [turn, setTurn] = useState(start === "turn"),
    [selected, select] = useState(""),
    [ring, setRing] = useState("paper");
  const [calendar, chooseCalendar] = useState("");
  const catalog = useQuery({
    queryKey: ["shops", ""],
    queryFn: () => readShops(""),
  });
  const targets = useQueries({
    queries: [...new Set(apps)].map((app) => ({
      queryKey: ["office-parts", app, plans?.[app]?.profile],
      queryFn: async () => {
        const profile = plans?.[app]?.profile;
        const c: Catalog & { listing?: Draft } = await request(
          "shops?" +
            new URLSearchParams({
              app,
              ...(profile ? { profile } : {}),
            }).toString(),
        );
        return { ...c, app };
      },
      select: (data: Catalog & { listing?: Draft; app: string }) => ({
        ...data,
        shops: preparation({ ...data, planned: plans?.[app]?.planned }),
      }),
      enabled: turn || calendar === app,
    })),
  });
  const refresh = () => {
    void client.invalidateQueries({ queryKey: ["shops"] });
    void client.invalidateQueries({ queryKey: ["office-parts"] });
  };
  const update = useMutation({
    mutationFn: (edit: Edit) =>
      request<OfficeData>(
        "office",
        { ...edit, revision: data?.revision },
        "PUT",
      ),
    onSuccess: (v, edit) => {
      client.setQueryData(["office"], v);
      select("");
      refresh();
      if (focusPaper || (start === "seller" && edit.kind === "seller"))
        back?.();
    },
  });
  const saveListing = useMutation({
    mutationFn: (draft: Draft) => request("shops/listing", draft, "PUT"),
    onSuccess: async (_, draft) => {
      await Promise.all([
        client.invalidateQueries({ queryKey: ["shops", draft.app] }),
        client.invalidateQueries({ queryKey: ["office-parts", draft.app] }),
      ]);
    },
  });
  if (!data || q.isError)
    return (
      <section className="pg">
        <h1>Office</h1>
        {q.error ? (
          <>
            <p role="alert">{q.error.message}</p>
            <button className="b" onClick={() => void q.refetch()}>
              Try again
            </button>
          </>
        ) : (
          <p>Reading your papers…</p>
        )}
      </section>
    );
  const busy = update.isPending || saveListing.isPending;
  const error = update.error ?? saveListing.error;
  const problem = error && (
    <p role="alert">
      {error.message}{" "}
      <button
        className="b"
        onClick={() => {
          update.reset();
          saveListing.reset();
          void q.refetch();
          refresh();
        }}
      >
        Reload
      </button>
    </p>
  );
  const paperNames = (p: Paper) =>
    p.shops
      .map((id) => catalog.data?.shops.find((s) => s.id === id)?.name ?? id)
      .join(", ");
  const editPaper = (p: Paper) => (
    <PaperCard
      key={p.id}
      paper={p}
      shops={paperNames(p)}
      save={update.mutate}
      busy={busy}
    />
  );
  const seller = (
    <SellerCard
      key={JSON.stringify([data.seller, data.play])}
      tracked={Object.keys(data.play ?? {}).length}
      seller={data.seller}
      planning={data.planning}
      save={(s, reset) =>
        update.mutate({
          kind: "seller",
          seller: s,
          ...(reset ? { confirm_play_reset: true } : {}),
        })
      }
      busy={busy}
    />
  );
  if (start === "seller")
    return (
      <section className="pg nar office seller-setup">
        <button className="back" onClick={back}>
          <ArrowLeft size={20} />
          The street
        </button>
        {problem}
        {seller}
      </section>
    );
  const papers = [...data.papers].sort(
    (a, b) =>
      ["expired", "soon", "missing", "waiting", "ok"].indexOf(a.state) -
      ["expired", "soon", "missing", "waiting", "ok"].indexOf(b.state),
  );
  const paper = papers.find((p) => p.id === selected);

  if (turn)
    return (
      <OfficeTurn
        data={data}
        papers={papers}
        targets={targets}
        focusPaper={focusPaper}
        back={back}
        leave={() => setTurn(false)}
        problem={problem}
        seller={seller}
        editPaper={editPaper}
        busy={busy}
        saveListing={saveListing.mutate}
        visit={visit}
        listing={listing}
        update={update.mutate}
        refresh={refresh}
      />
    );
  const notices = dueAlerts(
    data,
    new Date(Math.max(q.dataUpdatedAt, pending.dataUpdatedAt)),
    names,
    pending.data,
  );
  const soon = papers.find((p) => p.state === "soon" || p.state === "expired");
  return (
    <section className="pg office">
      <div className="ph0 row">
        <h1>Office</h1>
        <button className="b" onClick={() => setTurn(true)}>
          Your part
        </button>
        <button
          className="x2"
          aria-label={dark ? "Light street" : "Dark street"}
          onClick={toggle}
        >
          {dark ? <Sun /> : <Moon />}
        </button>
      </div>
      <div className="seg wide4 w5" role="group" aria-label="Office">
        {["Papers", "Seller", "Agents", "Alerts", "Diary"].map((t) => (
          <button key={t} aria-pressed={tab === t} onClick={() => setTab(t)}>
            {t}
          </button>
        ))}
      </div>
      {!paper && problem}
      {tab === "Alerts" && pending.isError && (
        <p role="alert">Couldn’t check messages. Open People to try again.</p>
      )}
      {(tab === "Papers" || tab === "Alerts") && notices.length > 0 && (
        <div role="status" className="note1">
          <FileBadge />
          <div>
            {notices.map((m) => (
              <p key={m}>{m}</p>
            ))}
          </div>
        </div>
      )}
      {tab === "Papers" && (
        <div className="wallp">
          {papers.map((p) => (
            <button
              key={p.id}
              className={
                "paper " +
                (p.state === "missing" || p.state === "expired"
                  ? "miss"
                  : p.state)
              }
              onClick={() => select(p.id)}
            >
              <Seal id={p.id} />
              <b>{p.name}</b>
              <small>
                {p.ends
                  ? "Ends " + p.ends
                  : p.blocked_by
                    ? "After " + p.blocked_by
                    : "For " + paperNames(p)}
              </small>
              <span className="pf">
                <em className={"chip " + tone[p.state]}>
                  {p.state === "soon"
                    ? `Ends in ${p.days} days`
                    : stateName[p.state]}
                </em>
              </span>
            </button>
          ))}
        </div>
      )}
      {tab === "Papers" && apps.length > 0 && (
        <div className="sec">
          <label className="field">
            <span>Estimate opening days</span>
            <select
              value={calendar}
              onChange={(e) => chooseCalendar(e.target.value)}
            >
              <option value="">Choose an app</option>
              {apps.map((app) => (
                <option key={app} value={app}>
                  {catalog.data?.apps?.find((a) => a.id === app)?.name ?? app}
                </option>
              ))}
            </select>
          </label>
          {calendar &&
            targets.map((t, i) => {
              if (apps[i] !== calendar) return null;
              if (t.error)
                return (
                  <p key={i} role="alert">
                    {t.error.message}
                  </p>
                );
              if (!t.data) return <p key={i}>Checking papers…</p>;
              if (!data.seller.kind)
                return (
                  <button
                    key={i}
                    className="b"
                    onClick={() => setTab("Seller")}
                  >
                    Choose who’s selling
                  </button>
                );
              return (
                <OpeningDays
                  key={calendar}
                  shops={t.data.shops}
                  visit={(id) => {
                    const p = papers.find(
                      (item) =>
                        t.data?.shops
                          .find((shop) => shop.id === id)
                          ?.parts.some(
                            (part) => part.office_id === "paper:" + item.id,
                          ) && !item.blocked_by,
                    );
                    if (p) select(p.id);
                    else if (visit) visit(calendar, id);
                    else listing(calendar);
                  }}
                />
              );
            })}
        </div>
      )}
      {paper && (
        <PaperDialog paper={paper} close={() => select("")}>
          {problem}
          {editPaper(paper)}
        </PaperDialog>
      )}
      {tab === "Seller" && (
        <div className="two">
          <div>{seller}</div>
          <div>
            <h2>Pages every shop asks for</h2>
            <p className="mut">
              Review privacy, terms, help and cancellation on each app’s
              listing.
            </p>
            {apps.map((a) => (
              <button className="arow" key={a} onClick={() => listing(a)}>
                {catalog.data?.apps?.find((app) => app.id === a)?.name ?? a}
              </button>
            ))}
          </div>
        </div>
      )}
      {tab === "Agents" && (
        <OfficeAgents
          rules={data.rules}
          busy={busy}
          save={(id, value) => update.mutate({ kind: "rule", id, value })}
        />
      )}
      {tab === "Alerts" && (
        <div className="two w al">
          <div className="rows">
            {alerts.map(([id, label]) => (
              <div key={id} className={"arow " + (ring === id ? "at" : "")}>
                <button
                  className="alb"
                  aria-pressed={id === ring}
                  onClick={() => setRing(id)}
                >
                  <b>{label}</b>
                </button>
                <label>
                  <span className="sr">When: {label}</span>
                  <select
                    disabled={busy}
                    value={data.alerts[id]}
                    onChange={(e) =>
                      update.mutate({
                        kind: "alert",
                        id,
                        value: e.target.value,
                      })
                    }
                  >
                    <option value="any">Any time</option>
                    <option value="day">In the day</option>
                    <option value="week">Once a week</option>
                  </select>
                </label>
              </div>
            ))}
            <p className="mut pad">
              In-app reminders use your device clock. Daytime is 8 am to 10 pm.
              Weekly reminders arrive on Monday.
            </p>
          </div>
          <div className="lock" aria-label="Alert preview">
            <time>{data.alerts[ring] === "any" ? "3:13" : "8:00"}</time>
            <small>Preview</small>
            <div className="ntf">
              <FileBadge />
              <div>
                <b>{alerts.find(([k]) => k === ring)?.[1]}</b>
                <p>
                  {ring === "paper" && soon
                    ? soon.name + " · " + soon.ends
                    : "Open Office to see what happened."}
                </p>
              </div>
            </div>
          </div>
        </div>
      )}
      {tab === "Diary" && (
        <Diary entries={data.diary} names={names} visit={visit} />
      )}
    </section>
  );
}
