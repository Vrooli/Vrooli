const sections = [
  [
    "My profile",
    "Name, portrait, time zone, sign in",
    "user-round",
    "account avatar",
  ],
  [
    "Plan & credits",
    "Balance, limits, bills, usage",
    "wallet",
    "spend billing",
  ],
  [
    "Notifications",
    "Delivery, reminders, quiet hours",
    "bell",
    "alerts digest",
  ],
  ["Sites & access", "Projects, roles, properties", "globe", "site owner goal"],
  ["Integrations", "Connections, sources, calendar", "blocks"],
  ["Agent permissions", "Device Control, tasks, runs", "bot"],
  ["Release rules", "Test Genie, public pages, previews", "list-checks"],
  [
    "Data & activity",
    "History, privacy, export",
    "history",
    "delete restore recover",
  ],
  ["Help", "Glossary, setup, shortcuts", "circle-help"],
];

const connections = [
  [
    "content-desk",
    "Content Desk",
    "Prepare an editorial brief.",
    "Selected title, reader question and brief",
    "notebook-pen",
  ],
  [
    "channel-manager",
    "Channel Manager",
    "Plan distribution for a story.",
    "Selected draft, destination and release details",
    "radio",
  ],
  [
    "personal-planner",
    "Personal Planner",
    "Reserve or withdraw time for review.",
    "Task title, time, due date and return link",
    "calendar-days",
  ],
  [
    "device-control",
    "Device Control",
    "Inspect a public page in an isolated browser.",
    "Page address and selected interactions",
    "monitor-smartphone",
  ],
  [
    "search-console",
    "Search Console",
    "Read results for a verified property.",
    "Property, page and date range",
    "search",
  ],
];
const notices = {
  checks: "Failed page checks",
  reviews: "Reviews due",
  results: "New results",
  runs: "Agent updates",
};
const levels = [
  ["off", "Off", "Keep agent work manual.", "pause"],
  [
    "investigate",
    "Investigate",
    "Inspect public pages and return evidence.",
    "scan-search",
  ],
  [
    "draft",
    "Draft for review",
    "Also prepare private changes for review.",
    "file-pen-line",
  ],
];
const rules = [
  [
    "public",
    "Public website",
    "Check public pages, search visibility, share images and visitor actions.",
    "globe",
  ],
  [
    "private",
    "Private preview",
    "Verify restricted access, search exclusion and absence from public sitemaps.",
    "lock-keyhole",
  ],
  [
    "api",
    "API only",
    "Confirm that no public web routes exist before excluding page checks.",
    "server",
  ],
  [
    "unknown",
    "Unknown exposure",
    "Hold promotion until the deployment owner confirms what is public.",
    "circle-help",
  ],
];
const portraits = ["ice", "ski", "snow", "gear"];
let section = -1;

export function openSettings(ctx, index = 0) {
  section = index;
  ctx.go("Settings");
}

function localDate(date, zone) {
  const d = new Intl.DateTimeFormat("sv-SE", {
    timeZone: zone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    hourCycle: "h23",
  }).formatToParts(date);
  const parts = Object.fromEntries(d.map(({ type, value }) => [type, value]));
  return {
    date: [parts.year, parts.month, parts.day].join("-"),
    hour: Number(parts.hour),
  };
}

// The inbox derives from existing site evidence. It never sends project data to
// another service or starts a background collection.
export function inbox(ctx, now = new Date()) {
  if (!ctx.project || !ctx.settings?.policy) return [];
  const { policy: p, account: a } = ctx.settings;
  if (p.muted) return [];
  const { date, hour } = localDate(now, a.zone);
  const quiet =
    p.quietStart > p.quietEnd
      ? hour >= p.quietStart || hour < p.quietEnd
      : hour >= p.quietStart && hour < p.quietEnd;
  const read = Date.parse(p.readAt);
  const events = [];
  function add(key, at, text, route) {
    if (!p.alerts[key] || p.alerts[key] === "off" || !(Date.parse(at) > read))
      return;
    events.push({
      key,
      at,
      text,
      route,
      notify: !quiet && p.alerts[key] === "now",
    });
  }
  const failed = ctx.capture?.checks?.filter((x) => x.status === "fail").length;
  if (failed)
    add(
      "checks",
      ctx.capture.observedAt,
      `${failed} page check${failed === 1 ? "" : "s"} failed`,
      "Checks",
    );
  const run = ctx.batch?.events?.at(-1);
  if (run) add("runs", run.at, `Agent · ${ctx.batch.state}`, "Run");
  for (const record of ctx.records) {
    if (record.kind === "measurement" && record.data.url === ctx.project.url)
      add("results", record.updatedAt, "Search totals updated", "Results");
    if (
      record.kind === "planning" &&
      record.key === "board" &&
      Array.isArray(record.data.tasks)
    ) {
      for (const task of record.data.tasks) {
        if (task.day && task.day <= date && !task.receipt) {
          const due = localDate(new Date(read), a.zone).date < task.day;
          add(
            "reviews",
            due ? now.toISOString() : record.updatedAt,
            task.title,
            "Planner",
          );
        }
      }
    }
  }
  return events.sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
}
export const notificationCount = (ctx) =>
  inbox(ctx).filter((e) => e.notify).length;

function download(filename, body) {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(
    new Blob([JSON.stringify(body, null, 2)], { type: "application/json" }),
  );
  link.download = filename;
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 10000);
}

function settings(ctx) {
  const {
    project,
    projects,
    deleted,
    button: B,
    esc,
    icon: I,
    spot,
    api,
    modal,
    go,
    settings: state,
  } = ctx;
  const { account: a, policy: p } = state;
  const site = esc(project?.name || "No site selected");
  const projectPath = "/api/v1/projects/" + project?.id;
  const settingsPath =
    "/api/v1/settings?project=" + encodeURIComponent(project?.id || "");
  const i = section;
  const choose = (n) => openSettings(ctx, n);
  const card = (html) => `<section class="box pad stack">${html}</section>`;
  const hint = (text) => `<div class="eyebrow">${text}</div>`;
  const block = (title, body) =>
    `<div class="stack tight"><h2>${title}</h2><p>${body}</p></div>`;
  const pair = (title, text) =>
    `<div class="between wrap"><span>${title}</span><b>${text}</b></div>`;
  const thumb = (id) =>
    `<img class="thumb" alt="" src="./portraits/${portraits.includes(id) ? id : "ice"}.webp">`;
  const item = (title, detail, icon, fn, status = "", extra = "") =>
    B(
      `<span class="badge">${I(icon, 20)}</span><span class="grow"><b>${title}</b><small>${detail}</small></span>${status ? `<span class="status8">${status}</span>` : I("chevron-right", 16)}`,
      fn,
      "item",
      "",
      extra,
    );
  const field = (id, label, value, attrs = "") =>
    `<label class="setting-field">${label}<input id="${id}" value="${esc(value)}" ${attrs}></label>`;
  const select = (id, label, value, choices) =>
    `<label class="setting-field">${label}<select id="${id}">${choices.map(([k, v]) => `<option value="${esc(k)}" ${k === value ? "selected" : ""}>${esc(v)}</option>`).join("")}</select></label>`;
  const value = (id) => document.getElementById(id).value;
  const time = (at) =>
    esc(
      new Date(at).toLocaleString(undefined, {
        timeZone: a.zone,
        dateStyle: "medium",
        timeStyle: "short",
      }),
    );
  const pick = (choices, key) =>
    choices
      .map(([id, title, detail, icon]) =>
        item(
          title,
          detail,
          icon,
          () => save("policy", { [key]: id }),
          id === p[key] ? I("check", 20) : "",
          `aria-pressed="${id === p[key]}"`,
        ),
      )
      .join("");
  async function save(kind, patch) {
    if (kind === "account" && !projects.some((x) => x.id === a.preferred))
      patch.preferred ??= "";
    const body = {
      revision: state[kind + "Revision"],
      [kind]: { ...state[kind], ...patch },
    };
    await api(settingsPath, { method: "PUT", body });
    await ctx.reload();
    ctx.toast("Settings saved");
  }
  function home() {
    return (
      `<div class="welcome8 box"><div class="stack">${hint("Workspace settings")}<h2>Who can do what?</h2><p>Check who has access, where your work goes and what could use credits.</p>${B("Review permissions" + I("arrow-right"), () => choose(5), "primary")}</div>${spot("connect", 220)}</div>` +
      card(
        '<h2>Worth a look</h2><div class="noTop">' +
          item("Plan & credits", "Paid work is paused", "wallet", () =>
            choose(1),
          ) +
          item(
            "Connections",
            project
              ? `${connections.length - p.disabled.length} allowed by site policy`
              : "Choose a site",
            "cable",
            () => choose(4),
          ) +
          (project
            ? item(
                "Visitor journey",
                ctx.capture
                  ? "Review the latest page checks"
                  : "Capture a public page",
                "signpost",
                () => go("Checks"),
              )
            : "") +
          "</div>",
      )
    );
  }
  function editProfile() {
    const zones = [
      ...new Set([
        a.zone,
        "UTC",
        Intl.DateTimeFormat().resolvedOptions().timeZone,
        ...(Intl.supportedValuesOf?.("timeZone") || []),
      ]),
    ];
    modal(
      "Edit profile",
      `<fieldset class="portraits8"><legend>Choose a portrait</legend>${portraits.map((id) => `<label><input type="radio" name="portrait" aria-label="${id}" value="${id}" ${id === a.portrait ? "checked" : ""}>${thumb(id)}</label>`).join("")}</fieldset>` +
        field(
          "display-name",
          "Display name",
          a.name,
          'maxlength="48" required',
        ) +
        select(
          "zone",
          "Time zone",
          a.zone,
          zones.map((z) => [z, z.replaceAll("_", " ")]),
        ) +
        select("preferred", "Preferred site", a.preferred, [
          ["", "Choose a site"],
          ...projects.map((x) => [x.id, x.name]),
        ]) +
        B(
          "Save profile",
          () =>
            save("account", {
              name: value("display-name"),
              zone: value("zone"),
              preferred: value("preferred"),
              portrait: document.querySelector("[name=portrait]:checked").value,
            }),
          "primary",
        ),
    );
  }
  function profile() {
    const preferred = projects.find((x) => x.id === a.preferred);
    return (
      card(
        `<div class="row">${thumb(a.portrait)}<div class="grow"><h2>${esc(a.name)}</h2><small>Private workspace · Owner</small></div></div>` +
          pair("Calendar time", esc(a.zone)) +
          pair("Preferred site", esc(preferred?.name || "Choose a site")) +
          B("Edit profile", editProfile, "primary") +
          (preferred
            ? B(
                "Open preferred site",
                () => ctx.switchProject(preferred.id),
                "link",
              )
            : ""),
      ) +
      card(
        block(
          "Account and sign-in",
          "Vrooli manages access to this workspace. Changing your display name only changes how you appear here.",
        ) +
          item(
            "Workspace access",
            "View this site and its permissions",
            "users",
            () => choose(3),
          ),
      )
    );
  }
  function credits() {
    return (
      card(
        hint("Available for paid work") +
          '<div class="balance8"><strong>0</strong><b>Paused</b></div><div class="creditTrack8"></div>' +
          pair("Monthly limit", a.cap.toLocaleString() + " credits") +
          pair("Warning threshold", a.warn + "%") +
          B(
            "Set a monthly limit",
            () =>
              modal(
                "Set a monthly limit",
                field(
                  "cap",
                  "Maximum credits · 0 pauses new work",
                  a.cap,
                  'type="number" min="0" max="100000" step="1" required',
                ) +
                  select(
                    "warn",
                    "Warn me at",
                    a.warn,
                    [50, 80, 90].map((x) => [x, x + "%"]),
                  ) +
                  "<p>This saves a preference. Paid work stays paused at any limit.</p>" +
                  B(
                    "Save limit",
                    () => {
                      if (document.getElementById("cap").reportValidity())
                        return save("account", {
                          cap: Number(value("cap")),
                          warn: Number(value("warn")),
                        });
                    },
                    "primary",
                  ),
              ),
            "primary",
          ),
      ) +
      card(
        block(
          "Plan and billing",
          "Planning and local checks are available. Business Suite has no approved paid analysis here. No balance, holds or invoices have been retrieved.",
        ) +
          "<small>Hosted work requires a linked payer, an approved quote and an enforced limit across every related task.</small>",
      )
    );
  }
  function notifications() {
    const events = inbox(ctx);
    const hours = Array.from({ length: 24 }, (_, i) => [
      i,
      String(i).padStart(2, "0") + ":00",
    ]);
    return (
      card(
        block(
          "Updates for " + site,
          "Right away shows a badge when the workspace refreshes. Digest keeps updates here without a badge.",
        ) +
          B(
            '<span class="grow"><b>Mute this site</b><small>' +
              (p.muted
                ? "Muted until you resume"
                : "Your choices below are active") +
              '</small></span><i class="toggle8"></i>',
            () => save("policy", { muted: !p.muted }),
            "item",
            "",
            `role="switch" aria-checked="${p.muted}"`,
          ) +
          Object.entries(notices)
            .map(([key, label]) =>
              select("alert-" + key, label, p.alerts[key], [
                ["off", "Off"],
                ["digest", "Digest"],
                ["now", "Right away"],
              ]),
            )
            .join("") +
          block(
            "Quiet hours",
            "Pause badges in " +
              esc(a.zone) +
              ". Choose the same start and end to keep badges on.",
          ) +
          '<div class="even cols">' +
          select("quiet-start", "From", p.quietStart, hours) +
          select("quiet-end", "Until", p.quietEnd, hours) +
          "</div>" +
          B(
            "Save notifications",
            () =>
              save("policy", {
                alerts: Object.fromEntries(
                  Object.keys(notices).map((key) => [
                    key,
                    value("alert-" + key),
                  ]),
                ),
                quietStart: +value("quiet-start"),
                quietEnd: +value("quiet-end"),
              }),
            "primary",
          ),
      ) +
      card(
        "<h2>In-app digest</h2>" +
          (events.length
            ? events
                .map((e) =>
                  item(esc(e.text), time(e.at), "bell", () => go(e.route)),
                )
                .join("") +
              B("Mark all as read", () =>
                save("policy", { readAt: new Date().toISOString() }),
              )
            : "<p>No unread updates for this site.</p>"),
      )
    );
  }
  function sites() {
    return (
      (project
        ? card(
            hint("Current site") +
              block(site, esc(project.url)) +
              pair("Customer goal", esc(project.goal)) +
              item(
                "Edit goal",
                "Change what you want visitors to do",
                "flag",
                ctx.editGoal,
              ) +
              item(
                "Review source access",
                "Choose allowed connections",
                "blocks",
                () => choose(4),
              ) +
              pair("Owner", esc(a.name)) +
              "<small>Only the workspace owner has access. Source accounts authorize their own data.</small>",
          )
        : "") +
      card(
        "<h2>Your sites</h2>" +
          projects
            .map((x) =>
              item(
                esc(x.name),
                esc(x.url),
                "globe",
                () => ctx.switchProject(x.id),
                x.id === project?.id ? "Current" : "",
              ),
            )
            .join("") +
          B("Add a site", () => go("Start"), "primary") +
          B("Recover deleted sites", () => choose(7), "link"),
      )
    );
  }
  function connection(entry) {
    const [key, title, description, shared] = entry;
    const denied = p.disabled.includes(key);
    const google = key === "search-console";
    async function test() {
      if (google) {
        const provider = await api(
          "/api/measurement/provider?project=" + project.id,
        );
        ctx.toast(
          provider.configured
            ? "Property configured. Open Results to collect data."
            : "No matching read-only property is configured.",
        );
      } else {
        await api(settingsPath + "&check=" + key, { method: "POST" });
        ctx.toast("Service reachable. Account access is checked during use.");
      }
    }
    const disable = () =>
      modal(
        "Disconnect " + title + "?",
        block(
          site,
          "Block new work for this site. Previous evidence and external records stay with their owners.",
        ) +
          B(
            "Confirm disconnect",
            () => save("policy", { disabled: [...p.disabled, key] }),
            "primary",
          ) +
          B("Keep access", () => connection(entry), "link"),
      );
    modal(
      title,
      hint(site) +
        block(denied ? "Access blocked" : "Allowed on request", description) +
        pair("Shared data", shared) +
        "<p>This choice controls access for this site. The service checks your account when you use it.</p>" +
        (denied
          ? B(
              "Allow on request",
              () =>
                save("policy", {
                  disabled: p.disabled.filter((x) => x !== key),
                }),
              "primary",
            )
          : B(
              google ? "Check property setup" : "Test connection",
              test,
              "primary",
            ) + B("Disconnect", disable, "link bad")) +
        (google ? B("Open Results", () => go("Results"), "link") : ""),
    );
  }
  function integrations() {
    return (
      card(
        block(
          "Connections for " + site,
          "Select a service to see what it receives, check its availability or block access.",
        ) +
          connections
            .map((entry) =>
              item(
                entry[1],
                entry[2],
                entry[4],
                () => connection(entry),
                p.disabled.includes(entry[0]) ? "Blocked" : "On request",
              ),
            )
            .join(""),
      ) +
      card(
        block(
          "Other sources",
          "Use Results to import analytics. Test Genie and Deployment Manager own their release evidence independently.",
        ) + B("Review release rules", () => choose(6), "link"),
      )
    );
  }
  function permissions() {
    return (
      card(
        block(
          "What can an agent do here?",
          "Applies only to " +
            site +
            ". Review the task before you start a session.",
        ) +
          "<div>" +
          pick(levels, "grant") +
          '</div><div class="soft">No personal tabs, charges, publishing, deployment or outreach. Stop active work before reducing access.</div>',
      ) +
      card(
        block(
          "Agent workspace",
          "Each run can request less access. Device Control adds an isolated browser.",
        ) +
          item(
            "Device Control",
            p.disabled.includes("device-control")
              ? "Blocked"
              : p.grant === "off"
                ? "Agent work paused"
                : "On request",
            "monitor-smartphone",
            () =>
              connection(connections.find((x) => x[0] === "device-control")),
          ) +
          (ctx.batch
            ? B("View agent run", () => go("Run"), "primary")
            : B("Choose work for the agent", () => go("Now"), "primary")),
      )
    );
  }
  function release() {
    return (
      card(
        block(
          "Which routes should be checked?",
          "Declare the intended exposure of this site. Confirm live visibility separately before promotion.",
        ) +
          "<div>" +
          pick(rules, "exposure") +
          "</div>",
      ) +
      card(
        block(
          "Evidence before promotion",
          "Require a complete report for the exact build. Expired, missing or skipped checks stay unresolved.",
        ) + B("Open release checks", () => go("Checks"), "primary"),
      )
    );
  }
  async function exportProject() {
    download(
      "trace-project-" + project.id + ".json",
      await api(projectPath + "/export"),
    );
  }
  function removal() {
    modal(
      "Delete " + project.name + "?",
      block(
        "Recoverable for seven days",
        "The site, captures, results, drafts and history become unavailable immediately. Connections, agent access and alerts turn off. Restore preserves these restrictions.",
      ) +
        "<p>Stop active work first. This leaves external drafts, reservations and backups with their owners. Permanent erasure requires separate authorization.</p>" +
        B("Export project", exportProject) +
        field(
          "confirm-delete",
          "Type “" + site + "” to confirm",
          "",
          'autocomplete="off"',
        ) +
        B(
          "Delete project",
          async () => {
            if (value("confirm-delete") !== project.name)
              throw new Error("Enter the exact site name.");
            await api(projectPath, {
              method: "DELETE",
              body: { revision: project.revision },
            });
            await ctx.reload(null, "Settings");
            ctx.toast("Project deleted. Restore within seven days.");
          },
          "primary",
        ) +
        B("Cancel", ctx.close, "link"),
    );
  }
  function recover(x) {
    const deadline = new Date(Date.parse(x.deletedAt) + 7 * 86400000);
    if (deadline <= new Date()) return pair(esc(x.name), "Recovery expired");
    return item(
      esc(x.name),
      "Recover by " + time(deadline) + " · " + esc(a.zone),
      "history",
      () =>
        modal(
          "Restore " + x.name + "?",
          block(
            "Recover your work",
            "Agent access, alerts and connections stay off until you turn them back on.",
          ) +
            B(
              "Restore project",
              async () => {
                const restored = await api(
                  "/api/v1/projects/" + x.id + "/restore",
                  { method: "POST", body: { revision: x.revision } },
                );
                await ctx.switchProject(restored.id);
                ctx.toast("Project restored with access restricted.");
              },
              "primary",
            ),
        ),
      "Restore",
    );
  }
  async function history() {
    const response = await api(projectPath + "/activity");
    modal(
      "Project activity",
      B("Export activity", () => download("trace-activity.json", response)) +
        (response.events
          .map(
            (x) =>
              `<div class="strip break"><b>${esc(x.action)} · ${esc(x.kind)} · ${esc(x.key)}</b><small>Revision ${esc(x.revision)} · ${time(x.createdAt)}</small></div>`,
          )
          .join("") || "<p>No activity yet.</p>"),
    );
  }
  function activity() {
    return (
      (project
        ? card(
            block(
              "Your data",
              "Export a private copy of this project. Keep it secure. It may include drafts, captured content and earlier revisions.",
            ) +
              B("Export project", exportProject, "primary") +
              item(
                "Project activity",
                "Inspect changes or export the activity log",
                "history",
                history,
              ) +
              B("Delete project", removal, "link warn-action"),
          )
        : "") +
      card(
        block(
          "Recently deleted",
          "Restore deleted projects within seven days. Recovery does not reconnect services.",
        ) +
          (deleted.map(recover).join("") || "<small>No deleted sites.</small>"),
      )
    );
  }
  function help() {
    return (
      card(
        block(
          "Start with one visitor",
          "Name what a customer should be able to do. Capture the page and check that journey before investing in traffic.",
        ) +
          item("Site setup", "Add a website or scenario", "globe", () =>
            go("Start"),
          ) +
          item(
            "Search",
            "Find pages, projects and tasks with the search button",
            "search",
            () =>
              document.querySelector('[aria-label="Search Trace"]')?.click(),
          ) +
          item(
            "Data and access",
            "Manage site permissions and evidence",
            "history",
            () => choose(7),
          ),
      ) +
      card(
        "<h2>Glossary</h2>" +
          [
            ["Impression", "One appearance in search results."],
            ["Click", "Someone followed a search result to your page."],
            [
              "Conversion",
              "A visitor finished the action you care about, such as booking or purchasing.",
            ],
            ["Backlink", "Another website links to yours."],
            [
              "Canonical URL",
              "The preferred web address when several pages have similar content.",
            ],
            [
              "Answer visibility",
              "Whether an assistant mentions or cites you in a particular observed answer.",
            ],
          ]
            .map(
              ([term, text]) =>
                `<details class="fold"><summary>${term}</summary><p>${text}</p></details>`,
            )
            .join(""),
      )
    );
  }
  const count = notificationCount(ctx);
  const menu = sections
    .map(([title, desc, ic], k) =>
      B(
        I(ic, 19) +
          `<span class="grow"><b>${title}${k === 2 && count ? " · " + count : ""}</b><small>${desc}</small></span>` +
          I("chevron-right", 16),
        () => choose(k),
        "setRow8" + (k === i ? " now8" : ""),
      ),
    )
    .join("");
  const index = `<aside class="setIndex8"><label class="find8">${I("search")}<input id="find-settings" aria-label="Find a setting" type="search" placeholder="Find a setting"></label><div id="settings-menu">${menu}<p hidden>No matches. Try “alerts” or “access”.</p></div></aside>`;
  queueMicrotask(() => {
    const search = document.getElementById("find-settings");
    if (search)
      search.oninput = () => {
        const rows = document.querySelectorAll("#settings-menu button");
        rows.forEach((el, n) => {
          el.hidden = !(
            sections[n].join(" ") +
            (n === 4 ? connections.flat().join(" ") : "")
          )
            .toLowerCase()
            .includes(search.value.trim().toLowerCase());
        });
        document.querySelector("#settings-menu p").hidden = Array.from(
          rows,
        ).some((el) => !el.hidden);
      };
  });
  const intro = `<div class="box top8"><div class="stack tight">${hint("Private workspace")}<h2 class="break">${esc(a.name)}</h2><p>${site} · Owner</p></div>${B(thumb(a.portrait), editProfile, "avatar8", "Edit profile portrait")}</div>`;
  const detail =
    !project && [2, 4, 5, 6].includes(i)
      ? () =>
          card(
            block("Choose a site", "These settings apply to one site.") +
              B("Add a site", () => go("Start"), "primary"),
          )
      : [
          profile,
          credits,
          notifications,
          sites,
          integrations,
          permissions,
          release,
          activity,
          help,
        ][i];
  const content =
    i < 0
      ? home()
      : `<div class="stack tight">${hint(i < 2 ? "My account" : "Workspace · " + site)}<h1>${sections[i][0]}</h1></div>${detail()}`;
  return `<div class="between heading wrap">${B(I("arrow-left") + (i < 0 ? "Back" : "All settings"), () => (i < 0 ? go("Now") : choose(-1)), "link")}</div><div class="account8 ${i < 0 ? "isIndex8" : "isDetail8"}"><div class="stack side8">${i < 0 ? "<h1>Settings</h1>" : ""}${intro}${index}</div><div class="stack body8">${content}</div></div>`;
}
export const views = { Settings: settings };
