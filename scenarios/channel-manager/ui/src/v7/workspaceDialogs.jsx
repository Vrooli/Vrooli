import Operations from "./Operations";
import {
  B,
  Plus,
  ArrowRight,
  Hint,
  Link2,
  clock,
  LockKeyhole,
  ShieldCheck,
} from "./shared";
import { Setup, Connect, Reading } from "./setup";
import { PublicView, BringIn } from "./profile";
import { Editor } from "./compose";
import { Conversation, Suggest, Agent } from "./inbox";
import { ConnectionDetail } from "./connections";
import { Find, Handoff, LinkCheck, Account } from "./campaignSheets";
export function workspaceDialogs({
  get,
  msgs,
  s,
  open,
  detail,
  showProfile,
  all,
  patch,
  done,
  navigation,
  bodyPost,
  prefs,
  save,
  flash,
  back,
  problem,
  Preview,
  visit,
  inboxProps,
  acc,
  text,
  update,
  posts,
  close,
  accounts,
  reply,
  jump,
  page,
  idx,
  A,
  activate,
}) {
  function content(v, k, a) {
    let p = get(k),
      m = msgs.find((x) => x.id === k),
      topic = a === "reply" ? get(m?.from) : p;
    switch (v) {
      case "public":
        return (
          <PublicView {...{ s, open, detail, showProfile }} i={k} postId={a} />
        );
      case "import":
        return <BringIn all={all} {...{ s, patch, done, detail }} i={k} />;
      case "operations":
        return <Operations />;
      case "menu":
        return navigation();
      case "post":
        return bodyPost(p);
      case "integrate":
        return (
          <ConnectionDetail
            {...{ prefs, save, flash, s }}
            name={k}
            dismiss={back}
          />
        );
      case "edit":
        return (
          <Editor
            prefs={prefs}
            key={k.id}
            {...{ s, open, patch, done, problem, Preview, visit }}
            basePost={k}
            day={a}
          />
        );
      case "reply":
        return <Conversation {...inboxProps} m={m} />;
      case "suggest":
        return <Suggest {...inboxProps} m={m} />;
      case "handoff":
        return (
          <Handoff
            media={topic.mediaURL}
            account={acc(topic)}
            text={a === "reply" ? m.draft : text(p)}
            uncertain={
              !a && p.st === "Scheduled"
                ? () => {
                    update(
                      p,
                      { st: "Uncertain" },
                      "Check publication before retrying",
                    );
                    done("Held for verification");
                  }
                : null
            }
            existing={[...all.posts, ...all.msgs]
              .flatMap((x) => [x.receipt, x.sourceURL])
              .filter(Boolean)}
            mode={a}
            submit={(receipt) => {
              if (a === "reply") {
                patch(
                  {
                    msgs: msgs.map((x) =>
                      x === m
                        ? {
                            ...x,
                            done: true,
                            sent: m.draft,
                            draft: "",
                            receipt,
                          }
                        : x,
                    ),
                  },
                  "Reply recorded",
                  m.n + " · " + receipt,
                );
              } else
                patch(
                  {
                    posts: posts.map((x) =>
                      x === p
                        ? {
                            ...p,
                            planned: { d: p.d, t: p.t },
                            d: clock(prefs.zone).day,
                            t: clock(prefs.zone).time,
                            st: "Published",
                            receipt,
                          }
                        : x,
                    ),
                  },
                  "Publication recorded",
                  p.name + " · " + receipt,
                );
              done("Receipt saved in Activity");
            }}
          />
        );
      case "missing":
        return (
          <>
            <Hint warn>
              Delayed posts can appear later. Keep this on hold until you’ve
              checked the account history and the public profile.
            </Hint>
            <B cls="line" onClick={close}>
              Keep on hold
            </B>
            <B
              cls="primary"
              onClick={() => {
                update(
                  p,
                  { st: "Draft" },
                  "Checked both sources · No post found",
                );
                done("Returned to drafts for a fresh review");
              }}
            >
              Checked both · Return to drafts
            </B>
          </>
        );
      case "measure":
        return (
          <Reading
            p={p}
            a={acc(p)}
            onSubmit={(x) => {
              patch(
                {
                  checks: [
                    ...s.checks.filter(
                      (y) =>
                        y.id !== p.id || y.ref !== x.ref || y.key !== x.key,
                    ),
                    { id: k, ...x },
                  ],
                },
                "Recorded " + x.key,
                p.name + " · " + x.value + " · " + x.ref,
              );
              back();
            }}
          />
        );
      case "search":
        return (
          <Find
            {...{
              posts,
              accounts,
              msgs,
              detail,
              reply,
              open,
              visit,
              showProfile,
              jump,
            }}
          />
        );
      case "change":
        return <LinkCheck {...{ s, patch, done, detail }} />;
      case "access":
        return (
          <>
            <Hint warn>
              Manual publishing only. No platform has a browser action approved.
            </Hint>
            {[
              "Read replies and statistics",
              "Publish a post",
              "Respond publicly",
            ].map((t) => (
              <div className="log" key={t}>
                <LockKeyhole />
                <div>
                  <strong>{t}</strong>
                  <small>
                    Off · Requires separate approval for this platform and
                    action
                  </small>
                </div>
              </div>
            ))}
            <p>
              Device Control uses a dedicated Chrome profile. Personal tabs
              require explicit sharing. Complete sign-in in the dedicated
              profile. Keep passwords and verification codes out of requests.
            </p>
            <B
              cls="line"
              onClick={() =>
                open(
                  "agent",
                  page === "Profile" ? idx : null,
                  "Check replies and stats",
                )
              }
            >
              Explore a read request
            </B>
            <B cls="link" onClick={() => jump("integrations")}>
              Manage integrations <ArrowRight />
            </B>
          </>
        );
      case "agent":
        return <Agent {...inboxProps} initialTask={a} startAccount={k} />;
      case "add":
        return (
          <Connect
            s={s}
            finish={(account) => {
              patch(
                { accounts: [...accounts, account] },
                "Added " + account.p,
                account.h,
              );
              showProfile(accounts.length);
              flash("Account added · Manual publishing");
            }}
          />
        );
      case "account":
        return <Account {...{ s, prefs, patch, open, done, visit, A }} i={k} />;
      case "campaign":
        return (
          <>
            <div className="row">
              <span className="product">
                <svg viewBox="0 0 32 32" width="25" aria-hidden="true">
                  <path fill="white" d="M2 25L16 4L30 25L16 16Z" />
                  <path fill="white" opacity=".7" d="M10 27L16 20L22 27Z" />
                </svg>
              </span>
              <div>
                <strong>{s.name}</strong>
                <small>
                  {s.goal} · {prefs.zone}
                </small>
              </div>
            </div>
            <B cls="line" onClick={() => open("change")}>
              <Link2 />
              Campaign link
            </B>
            <B cls="line" onClick={() => open("access")}>
              <ShieldCheck />
              Agent access
            </B>
            <B cls="line" onClick={() => open("new")}>
              <Plus />
              Start a campaign
            </B>
            {s.campaigns?.map((c) => (
              <B cls="line" key={c.name} onClick={() => activate(c)}>
                {c.name}
                <ArrowRight />
              </B>
            ))}
          </>
        );
      case "new":
        return (
          <Setup
            compact
            reservedNames={[
              all.name,
              ...(all.campaigns || []).map((c) => c.name),
            ]}
            finish={(x) => {
              const existing = [s, ...(s.campaigns || [])].find(
                (c) => c.name.toLowerCase() === x.name.toLowerCase(),
              );
              if (existing) {
                done(
                  "That campaign already exists. Choose it from the campaign menu.",
                );
                return;
              }
              activate(x);
            }}
          />
        );
    }
  }
  let titles = {
    operations: "Operator tools",
    integrate: "Integration",
    public: "Public view",
    import: "Add published post",
    post: "Post details",
    menu: "Channel Manager",
    edit: "Compose",
    reply: "Conversation",
    suggest: "Suggested reply",
    handoff: "Manual handoff",
    measure: "Add observation",
    search: "Search workspace",
    missing: "Check publication",
    evidence: "How we count",
    change: "Campaign link",
    access: "Agent access",
    agent: "Ask an agent",
    add: "Add account",
    account: "Account details",
    campaign: "Campaign",
    settings: "Workspace",
    new: "New campaign",
  };
  return { titles, content };
}
