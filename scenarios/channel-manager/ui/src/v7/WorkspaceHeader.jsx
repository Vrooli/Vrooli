import { B, Plus, Net, Settings2, Menu, fmt, date, Search } from "./shared";
export function WorkspaceHeader({ open, page, accounts, idx, s, jump, edit }) {
  function top() {
    return (
      <header>
        <B cls="mobile" aria-label="Menu" onClick={() => open("menu")}>
          <Menu />
        </B>
        <h1>
          {page === "Profile" ? (
            <>
              <Net p={accounts[idx].p} />
              {accounts[idx].p}
            </>
          ) : (
            page
          )}
        </h1>
        <span className="date">
          {page === "Today"
            ? fmt(date, { weekday: "long", month: "long", day: "numeric" })
            : page === "Profile"
              ? ""
              : s.name}
        </span>
        <div className="tools">
          <B cls="gear" aria-label="Open settings" onClick={() => jump("home")}>
            <Settings2 />
          </B>
          <B cls="search" aria-label="Search" onClick={() => open("search")}>
            <Search />
            <span>Search</span>
            <kbd>⌘ K</kbd>
          </B>
          <B cls="primary" aria-label="New post" onClick={() => edit()}>
            <Plus />
            New post
          </B>
        </div>
      </header>
    );
  }

  return top();
}
