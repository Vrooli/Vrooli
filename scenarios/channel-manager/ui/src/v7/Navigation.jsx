import {
  B,
  ChevronsUpDown,
  nav,
  Plus,
  Net,
  Sparkles,
  Settings2,
} from "./shared";
import { Monogram } from "./preferences";
export function Navigation({
  first,
  visit,
  open,
  s,
  navBtn,
  accounts,
  page,
  idx,
  showProfile,
  jump,
  prefs,
}) {
  function navigation() {
    if (first)
      return (
        <B cls="line" onClick={() => visit("Today")}>
          Set up a campaign
        </B>
      );
    return (
      <>
        <B cls="space" onClick={() => open("campaign")}>
          <span className="product">
            <svg viewBox="0 0 32 32" width="25" aria-hidden="true">
              <path fill="white" d="M2 25L16 4L30 25L16 16Z" />
              <path fill="white" opacity=".7" d="M10 27L16 20L22 27Z" />
            </svg>
          </span>
          <span>{s.name}</span>
          <ChevronsUpDown />
        </B>
        <nav>{nav.slice(0, 4).map(navBtn)}</nav>
        <hr />
        <nav>{nav.slice(4).map(navBtn)}</nav>
        <div className="cap flex">
          Channels
          <B aria-label="Add account" onClick={() => open("add")}>
            <Plus />
          </B>
        </div>
        <nav>
          {[...accounts]
            .filter((a) => a.mode !== "Retired")
            .sort((a, b) => (b.p === "Instagram") - (a.p === "Instagram"))
            .map((a, i) => (
              <B
                key={i}
                cls={page === "Profile" && accounts[idx] === a ? "here" : ""}
                onClick={() => showProfile(accounts.indexOf(a))}
              >
                <Net p={a.p} />
                <span className="chname">
                  {a.p}
                  {accounts.filter((b) => b.p === a.p).length > 1 && (
                    <small>{a.h}</small>
                  )}
                </span>
                <span
                  className={"dot " + (a.mode !== "Ready" ? "amber" : "")}
                />
              </B>
            ))}
        </nav>
        <div className="bottom">
          <B cls="agent" onClick={() => open("agent")}>
            <Sparkles />
            Ask an agent
          </B>
          <B
            cls={page === "Settings" ? "profile here" : "profile"}
            aria-label="Settings"
            onClick={() => jump("home")}
          >
            <Monogram prefs={prefs} />
            <span>
              Settings<small>{prefs.name}</small>
            </span>
            <Settings2 />
          </B>
        </div>
      </>
    );
  }

  return navigation();
}
