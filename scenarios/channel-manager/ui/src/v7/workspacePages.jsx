import { B, Sparkles, Blank, Link2, CircleCheck } from "./shared";
import { Accounts, Profile } from "./profile";
import { Outcomes } from "./outcomes";
import { Inbox } from "./inbox";
import { CatchIssue } from "./recovery";
export function workspacePages({
  inboxProps,
  prefs,
  initialMetric,
  s,
  posts,
  accounts,
  open,
  detail,
  edit,
  visit,
  get,
  acc,
  showProfile,
  idx,
  onRecover,
  patch,
  flash,
  reply,
  logs,
}) {
  function inbox() {
    return <Inbox {...inboxProps} />;
  }
  function results() {
    return (
      <Outcomes
        prefs={prefs}
        initialMetric={initialMetric}
        {...{
          s,
          posts,
          accounts,
          open,
          detail,
          edit,
          visit,
          get,
          acc,
          showProfile,
        }}
      />
    );
  }
  function accountList() {
    return <Accounts {...{ s, open, showProfile, detail }} />;
  }
  function profile() {
    return (
      <CatchIssue key={idx} reset={onRecover} home={() => visit("Accounts")}>
        <Profile
          {...{
            s,
            idx,
            open,
            detail,
            showProfile,
            visit,
            edit,
            patch,
            flash,
            onRecover,
            reply,
          }}
        />
      </CatchIssue>
    );
  }
  function activity() {
    return (
      <>
        <div className="toolbar">
          <B
            cls="line"
            data-testid="operator-open"
            onClick={() => open("operations")}
          >
            Operator tools
          </B>
          <B cls="line" onClick={() => open("agent")}>
            <Sparkles />
            Ask an agent
          </B>
          <B cls="link" onClick={() => open("change")}>
            <Link2 />
            Check campaign link
          </B>
        </div>
        <div className="paper">
          {logs.map(([name, desc], i) => (
            <div className="log" key={i}>
              <CircleCheck />
              <div>
                <strong>{name}</strong>
                <small>{desc}</small>
              </div>
            </div>
          ))}
          {!logs.length && <Blank>No activity yet</Blank>}
        </div>
      </>
    );
  }
  return { inbox, results, accountList, profile, activity };
}
