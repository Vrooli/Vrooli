import { useState } from "react";
import { ArrowRight, B, Blank, CalendarDays, ChevronRight, Net, Plus, Sheet, ShieldCheck, fmt } from "./shared";
import { Blocks, Building2, FileClock, HardDrive, Shield } from "lucide-react";
import { SRow } from "./settingsControls";

export function Publishing({ s, prefs, save, patch, visit, open, flash }) {
  const plans = s.posts.filter((p) => p.st === "Scheduled"),
    [confirm, C] = useState(false);
  return (
    <div className="sf-stack sf-in">
      <section>
        <h2>{s.name}</h2>
        <div className="sf-lines">
          <SRow
            label={s.paused ? "Handoffs paused" : "Manual publishing"}
            detail={
              plans.length +
              " scheduled · " +
              prefs.zone +
              " · Each revision needs your approval."
            }
          >
            <B cls="line" onClick={() => C(true)}>
              {s.paused ? "Resume" : "Pause"} schedule
            </B>
          </SRow>
          <SRow
            icon={CalendarDays}
            label="Check reminders"
            detail="Open Planner for this campaign"
            next={() => visit("Planner")}
          />
        </div>
      </section>
      <section>
        <h2>Across campaigns</h2>
        <div className="sf-lines">
          <SRow
            label="Minimum time between posts"
            detail="Applies to future approvals on the same account. Existing reminders keep their time."
          >
            <select
              aria-label="Minimum gap"
              value={prefs.gap}
              onChange={(e) => {
                save({ gap: +e.target.value }, "Changed posting interval");
                flash("New spacing applies to future approvals");
              }}
            >
              {[30, 60, 90, 120].map((t) => (
                <option key={t} value={t}>
                  {t} min
                </option>
              ))}
            </select>
          </SRow>
          <SRow
            icon={Shield}
            label="Agent permissions"
            detail="Each browser action needs separate approval."
            next={() => open("access")}
          />
        </div>
      </section>
      <section>
        <div className="heading">
          <h2>Channel accounts</h2>
          <B cls="link" onClick={() => open("add")}>
            <Plus />
            Add account
          </B>
        </div>
        <div className="sf-lines">
          {s.accounts.map((a, i) => (
            <button
              key={i}
              className="sf-row"
              onClick={() => open("account", i)}
            >
              <Net p={a.p} />
              <span className="grow">
                <b>
                  {a.p} · {a.h}
                </b>
                <small>
                  {a.mode} · {a.p === "LinkedIn" ? 1 : 3} per day
                </small>
              </span>
              <ChevronRight />
            </button>
          ))}
        </div>
      </section>
      {confirm && (
        <Sheet
          title={(s.paused ? "Resume" : "Pause") + " handoffs?"}
          close={() => C(false)}
        >
          <div className="body">
            <p>
              {s.name} · {plans.length} reminders.{" "}
              {s.paused
                ? "Existing approval and channel limits still apply."
                : "Drafts and live posts stay in place. You can resume here or in Planner."}
            </p>
            {plans.map((x) => (
              <SRow
                label={x.name}
                detail={s.accounts[x.a].p + " · " + fmt(x.d)}
                key={x.id}
              />
            ))}
            <B
              cls="primary"
              onClick={() => {
                patch(
                  { paused: !s.paused },
                  s.paused ? "Schedule resumed" : "Schedule paused",
                );
                C(false);
                flash(s.paused ? "Schedule resumed" : "Schedule paused");
              }}
            >
              Confirm {s.paused ? "resume" : "pause"}
            </B>
          </div>
        </Sheet>
      )}
    </div>
  );
}
export function Privacy({ s, jump, visit, open, billing }) {
  return (
    <div className="sf-stack sf-in">
      <section>
        <h2>Data and access</h2>
        <div className="sf-lines">
          <SRow
            icon={HardDrive}
            label="Local profile & drafts"
            detail="Drafts and preferences are saved in Channel Manager. Your photo stays in this browser."
          />
          <SRow
            icon={ShieldCheck}
            label="Browser access"
            detail="Review the specific action before an agent uses a dedicated Chrome profile."
            next={() => open("access")}
          />
          <SRow
            icon={Blocks}
            label="Connected services"
            detail="Inspect or revoke access to post text, media and browser sessions."
            next={() => jump("integrations")}
          />
          <SRow
            icon={Building2}
            label="Business account"
            detail={billing.info.who + " · Manage sign-in and billing access"}
            next={() => jump("billing")}
          />
        </div>
      </section>
      <section>
        <div className="heading">
          <h2>Recent activity</h2>
          <B cls="link" onClick={() => visit("Activity")}>
            All activity <ArrowRight />
          </B>
        </div>
        <div className="sf-lines">
          {s.logs.length ? (
            s.logs
              .slice(0, 5)
              .map(([n, d], i) => (
                <SRow icon={FileClock} key={i} label={n} detail={d} />
              ))
          ) : (
            <Blank>Changes will appear here.</Blank>
          )}
        </div>
      </section>
    </div>
  );
}
