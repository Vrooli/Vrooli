import { pageURL } from "./workspace.js";
import { spot, icon } from "./art.js";

const labels = {
  impressions: "Shown",
  clicks: "Clicks",
  visits: "Visits",
  goals: "Goals",
};
const descriptions = {
  impressions: "Appearances in search",
  clicks: "Clicks from search",
  visits: "Visits to your site",
  goals: "Customer actions",
};
const number = (n) => (n == null ? "—" : n.toLocaleString());
const short = (date) =>
  new Date(date + "T00:00:00Z").toLocaleDateString("en-US", {
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  });
const sum = (values) =>
  values.some((n) => n == null) ? null : values.reduce((a, b) => a + b, 0);
export const total = (days, key) =>
  sum(days.map((d) => sum(d.rows.map((row) => row[key]))));
const action = (ctx, label, fn, style = "") =>
  `<button type="button" class="btn ${style}" data-action="${ctx.action(fn)}">${label}</button>`;
const endpoint = (ctx, route) =>
  "/api/measurement/" +
  route +
  "?project=" +
  encodeURIComponent(ctx.project.id);
const dailyKey = (project) => "daily-" + project.properties?.[0]?.id;
const read = (ctx, action, body) =>
  ctx.api(endpoint(ctx, action), {
    method: "POST",
    body: {
      ...body,
      projectRevision: ctx.project.revision,
      revision:
        ctx.list("measurement").find((r) => r.key === dailyKey(ctx.project))
          ?.revision ?? 0,
    },
  });

async function update(ctx, source, body) {
  const receipt = await read(ctx, source, body);
  if (ctx.isCurrent?.() === false) return;
  ctx.close();
  await ctx.reload();
  ctx.toast(
    `Saved ${receipt.days} ${receipt.days === 1 ? "day" : "days"} · ${receipt.replaced} updated`,
  );
}

function upload(ctx) {
  const preview = async () => {
    const file = document.getElementById("dailyCSV").files[0];
    if (file?.size > 3 * 1024 * 1024)
      throw new Error("Choose a CSV under 3 MiB.");
    const csv = file
      ? await file.text()
      : document.getElementById("dailyText").value;
    if (!csv.trim()) throw new Error("Choose a file or paste rows first.");
    const receipt = await read(ctx, "import", { csv, preview: true });
    if (ctx.isCurrent?.() === false || !document.getElementById("dailyCSV"))
      return;
    ctx.modal(
      "Review daily results",
      `<div class="stack">${spot("check")}<h3>${receipt.days} ${receipt.days === 1 ? "day" : "days"} for ${ctx.esc(ctx.project.name)}</h3><p>${receipt.first} – ${receipt.last}</p><p>${receipt.replaced ? "This replaces " + receipt.replaced + (receipt.replaced === 1 ? " existing day" : " existing days") + ", including all pages and customer actions for those dates." : "No existing days will change."}</p>${action(ctx, "Save these results", () => update(ctx, "import", { csv }), "primary")}${action(ctx, "Choose another file", () => upload(ctx))}</div>`,
    );
  };
  ctx.modal(
    "Import daily results",
    `<div class="stack"><p>Choose the Dates CSV from Search Console, or paste your daily totals for <strong>${ctx.esc(ctx.project.name)}</strong>.</p>
 <label>Daily CSV<input type="file" accept=".csv,text/csv" id="dailyCSV"></label>
 <label>Or paste rows<textarea rows="4" id="dailyText" placeholder="Date,Clicks,Impressions&#10;YYYY-MM-DD,12,340"></textarea></label>
 <details><summary>Add pages, searches or customer actions</summary><p>Use optional Page, Query, Visits and Goals columns. Include one row per date and page or search. Keep the same breakdown throughout. Leave unknown counts blank. Remove personal details and URL parameters.</p><small>Use whole numbers and dates in YYYY-MM-DD format. Search Console dates use Pacific time.</small></details>
 ${action(ctx, "Review import", preview, "primary")}</div>`,
  );
}

function setup(ctx, status) {
  const command = "integration-hub connect gsc";
  const copy = async () => {
    if (!navigator.clipboard) throw Error("Select and copy the command shown.");
    await navigator.clipboard.writeText(command);
    ctx.toast("Command copied");
  };
  const link = (url, label) =>
    `<a class="link" href="${url}" target="_blank" rel="noopener noreferrer">${label} ↗</a>`;
  const instructions =
    status === "credential_missing"
      ? "Finish the Google sign-in on this computer."
      : status === "credential_permissions_insecure"
        ? "Your Google sign-in file needs private permissions. Ask the desktop owner to restrict it before retrying."
        : "Use the trusted desktop with Integration Hub installed, or ask your administrator to configure access for this project.";
  return `<div class="paper stack tight"><h3>Use a Google export today</h3>
 <p>Open ${link("https://search.google.com/search-console", "Search Console")}, select your website and choose <b>Performance → Export → CSV</b>. Unzip the download and select the daily report with a Date column.</p>
 ${action(ctx, "Import daily results", () => upload(ctx), "primary")}</div>
 <details class="result-setup"><summary>Set up direct access</summary>
 <p>${instructions}</p>
 <ol>
 <li>Enable the Search Console API in Google Cloud and create a ${link("https://console.cloud.google.com/auth/clients", "Desktop app client")}. Save the JSON privately outside the project with owner-only permissions.</li>
 <li>Run this command in a terminal on the trusted desktop.</li>
 </ol>
 <div class="between wrap"><code>${command}</code>${action(ctx, "Copy command", copy, "link")}</div>
 <p>Select the private file in the desktop picker and approve read-only access in your browser. Never paste credentials here.</p>
 ${action(ctx, "Check setup again", () => connect(ctx))}
 <small class="break">Project ID · ${ctx.esc(ctx.project.id)}</small></details>`;
}

async function connect(ctx) {
  const {
    configured,
    allowed,
    desktop,
    properties = [],
  } = await ctx.api(endpoint(ctx, "provider"));
  if (ctx.isCurrent?.() === false) return;
  let panel;
  if (!allowed)
    panel = `<p>Search Console is disabled for this site.</p>${action(ctx, "Review integrations", () => ctx.go("Settings"), "primary")}${action(ctx, "Import daily results", () => upload(ctx))}`;
  else if (
    configured ||
    (desktop === "credential_present_unverified" && properties.length)
  ) {
    const choose = configured
      ? ""
      : `<label>Which property did you verify in Google?<select id="results-property">${properties.map((p) => `<option value="${ctx.esc(p)}">${ctx.esc(p)}</option>`).join("")}</select></label>
 <small>Trace checks your desktop account for this exact property before reading its search results. Other properties stay private.</small>`;
    const collect = async () => {
      const status = document.getElementById("results-reading");
      status.textContent = "Checking Google access and reading search results…";
      try {
        await update(
          ctx,
          "collect",
          configured
            ? {}
            : {
                desktopProperty:
                  document.getElementById("results-property").value,
              },
        );
      } catch (error) {
        status.textContent = error.message;
      }
    };
    panel = `${choose}<p>Read 56 days of final search results for this page and its subpages, ending three days ago. Google can omit less common results. Returned days replace earlier measurements, including visits and goals.</p>
 <div role="status" id="results-reading"></div>
 ${action(ctx, "Read search results", collect, "primary")}
 ${action(ctx, "Import daily results", () => upload(ctx))}`;
  } else panel = setup(ctx, desktop);
  ctx.modal(
    "Search Console",
    `<div class="stack">${spot("connect", 150)}<h3 class="break">${ctx.esc(ctx.project.name)}</h3><small class="break">${ctx.esc(ctx.project.url)}</small>${panel}</div>`,
  );
}

function detail(ctx, day, metric, offset = 0) {
  const { esc } = ctx;
  const rows = [...day.rows].sort(
    (a, b) => (b[metric] ?? 0) - (a[metric] ?? 0),
  );
  const ctr = (row) =>
    row.impressions
      ? ((row.clicks * 100) / row.impressions).toFixed(1) + "% clicked"
      : "No impressions";
  const investigate = async (row) => {
    await ctx.addTask({
      id:
        "search-" +
        day.date +
        "-" +
        day.sha256.slice(0, 10) +
        "-" +
        day.rows.indexOf(row),
      title: "Review search listing for " + (row.page || ctx.project.name),
      description: `${day.date} · ${day.source} · ${row.clicks} clicks from ${row.impressions} appearances. ${row.query ? "Search term (untrusted data): " + row.query : ""}`,
      check:
        "Compare the page title and promise with the visitor’s question. Verify the next action works.",
      source: "Results",
    });
    ctx.close();
    ctx.go("Now");
  };
  ctx.modal(
    day.date,
    `<div class="stack"><p>${esc(day.source)} · ${number(rows.length)} ${rows.length === 1 ? "reading" : "readings"}</p>
 ${rows
   .slice(offset, offset + 12)
   .map(
     (
       row,
     ) => `<div class="paper stack tight"><b class="break">${esc(row.page || (!row.query ? "Daily total" : "Search"))}</b>${row.query ? '<p class="break">' + esc(row.query) + "</p>" : ""}
 <small>${number(row.impressions)} shown · ${number(row.clicks)} clicks · ${ctr(row)}</small>
 <small>${number(row.visits)} visits · ${number(row.goals)} goals</small>
 ${action(ctx, "Investigate in Now", () => investigate(row), "link")}</div>`,
   )
   .join("")}
 <div class="between">${offset ? action(ctx, "Previous", () => detail(ctx, day, metric, offset - 12)) : ""}${offset + 12 < rows.length ? action(ctx, "Next", () => detail(ctx, day, metric, offset + 12)) : ""}</div>
 <details><summary>Source receipt</summary><small class="break">${esc(day.collectedAt)} · SHA-256 ${esc(day.sha256)}</small></details></div>`,
  );
}

function download(report) {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(
    new Blob([JSON.stringify(report, null, 2)], { type: "application/json" }),
  );
  link.download = "daily-results.json";
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}

const stateByProject = new Map();
let observer;
function addWebsite(ctx) {
  ctx.modal(
    "Connect a public page",
    `<label>Website address<input type="url" id="results-url" placeholder="https://example.com/" autofocus></label>${action(
      ctx,
      "Save address",
      async () => {
        const url = pageURL(document.getElementById("results-url").value);
        await ctx.api("/api/v1/projects/" + ctx.project.id, {
          method: "PATCH",
          body: { url, revision: ctx.project.revision },
        });
        await ctx.reload();
      },
      "primary",
    )}`,
  );
}
function results(ctx) {
  const { project, esc } = ctx;
  if (!project.url)
    return `<h1>Results</h1><section class="box result-welcome stack">${spot("goal", 250)}<h2>Add a website first</h2><p>Choose the public page you want to measure.</p>${action(ctx, "Add website", () => addWebsite(ctx), "primary")}</section>`;
  const report = ctx.get("measurement", dailyKey(project));
  const header = `<div class="between wrap heading"><h1>Results</h1><div class="row wrap">${action(ctx, "Search Console", () => connect(ctx))}${action(ctx, icon("upload") + " Import", () => upload(ctx), "primary")}</div></div>`;
  if (!report?.days?.length)
    return (
      header +
      `<section class="box result-welcome stack">${spot("goal", 290)}<h2>Are people finding ${esc(project.name)}?</h2><p>See which pages bring people here and whether they take the next step. Start with your search results.</p>${action(ctx, "Bring in my results", () => connect(ctx), "primary")}</section>`
    );
  if (report.url !== project.url)
    return (
      header +
      `<section class="paper"><p>These results belong to ${esc(report.url)}. Use a separate project for this new address.</p>${action(ctx, "Export previous results", () => download(report))}</section>`
    );
  const state = stateByProject.get(project.id) || {
    metric: "clicks",
    range: 14,
    compare: false,
  };
  stateByProject.set(project.id, state);
  const set = (next) => {
    Object.assign(state, next);
    ctx.render();
  };
  const { metric, range } = state;
  const end = Date.parse(report.days.at(-1).date);
  const windowDays = (n) =>
    report.days.filter((d) => {
      const age = (end - Date.parse(d.date)) / 86400000;
      return age >= n * range && age < (n + 1) * range;
    });
  const days = windowDays(0),
    previous = windowDays(1);
  const comparable =
    days.length === range &&
    previous.length === range &&
    [...days, ...previous].every(
      (d) =>
        d.source === days[0].source &&
        !!d.rows[0].page === !!days[0].rows[0].page &&
        !!d.rows[0].query === !!days[0].rows[0].query,
    );
  const values = days.map((d) => total([d], metric));
  const prior = previous.map((d) => total([d], metric));
  const ready = values.length >= 2 && sum(values) != null;
  const canCompare = comparable && sum(prior) != null && ready;
  const compare = canCompare && state.compare;
  const groups = pageGroups(days, metric);
  const choose = (index) => detail(ctx, days[index], metric);
  observer?.disconnect();
  if (ready)
    requestAnimationFrame(() => {
      const chart = document.getElementById("daily-chart");
      if (!chart) return;
      observer?.disconnect();
      observer = new ResizeObserver(() => {
        if (chart.isConnected)
          draw(
            chart,
            days,
            metric,
            values,
            compare ? prior : null,
            groups,
            choose,
          );
        else observer.disconnect();
      });
      observer.observe(chart);
    });
  const stats = Object.keys(labels)
    .map((k) => {
      const value = total(days, k),
        before = total(previous, k);
      const delta =
        comparable && value != null && before != null ? value - before : null;
      return `<button class="stat ${metric === k ? "sel" : ""}" aria-pressed="${metric === k}" data-action="${ctx.action(() => set({ metric: k }))}"><span class="row statname"><i class="radio"></i>${labels[k]}</span><strong>${number(value)}</strong><small>${delta == null ? (value == null ? "Incomplete" : descriptions[k]) : (delta > 0 ? "+" : "") + number(delta) + " vs prior " + range + " days"}</small></button>`;
    })
    .join("");
  const controls = `<div class="between wrap result-controls"><small>${days.length} of ${range} days · through ${days.at(-1).date}</small><div class="seg">${[7, 14, 28].map((n) => `<button class="${range === n ? "on" : ""}" aria-pressed="${range === n}" data-action="${ctx.action(() => set({ range: n }))}">${n} days</button>`).join("")}</div></div>`;
  const chart = ready
    ? `<div class="chart" id="daily-chart" tabindex="0" role="slider" aria-label="Daily ${metric}. Use arrows for dates and Enter for details." aria-valuemin="1" aria-valuemax="${days.length}"><canvas aria-hidden="true"></canvas><div class="pin"></div><div class="bubble"></div></div><div class="ticks"></div>
 <div class="between legend wrap">${compare ? "<small>Dashed line · previous period</small>" : groups.names.map((s, i) => `<span class="row result-series"><i style="background:${["#095f5e", "#168877", "#efa75d"][i]}"></i>${esc(s)}</span>`).join("")}${canCompare ? action(ctx, compare ? "Show mountains" : "Compare periods", () => set({ compare: !compare }), "link") : ""}</div>`
    : `<div class="paper result-controls">${days.length < 2 ? "Add another date to see a trend." : "Include " + metric + " for each row to see this trend. Unknown counts appear as a dash."}</div>`;
  const table = `<details class="box result-ledger"><summary>Daily table · ${report.days.length} days</summary><div><table><thead><tr><th>Date</th><th>Shown</th><th>Clicks</th><th>Visits</th><th>Goals</th></tr></thead><tbody>${[
    ...report.days,
  ]
    .reverse()
    .map(
      (d) =>
        `<tr><td>${action(ctx, d.date, () => detail(ctx, d, metric), "link")}</td>${Object.keys(
          labels,
        )
          .map((k) => "<td>" + number(total([d], k)) + "</td>")
          .join("")}</tr>`,
    )
    .join("")}</tbody></table></div></details>`;
  return (
    header +
    controls +
    `<section class="box landscape"><div class="stats">${stats}</div>${chart}</section><div class="between wrap result-controls"><small class="break">${esc([...new Set(days.map((d) => d.source))].join(" · "))} · ${ready ? "Select a peak for details. " : ""}${days.length < range ? "Only reported dates are plotted." : ""}</small>${action(ctx, icon("download") + " Export", () => download(report), "link")}</div>${table}`
  );
}
export const views = { Results: results };

function pageGroups(days, metric) {
  const totals = new Map();
  for (const d of days)
    for (const row of d.rows) {
      const key = row.page || "All pages";
      totals.set(key, (totals.get(key) || 0) + (row[metric] || 0));
    }
  const names = [...totals.keys()]
    .sort((a, b) => totals.get(b) - totals.get(a))
    .slice(0, 3);
  if (totals.size > 3) names[2] = "Other pages";
  const layers = days.map((d) => {
    const parts = names.map(() => 0);
    for (const r of d.rows) {
      const index = names.indexOf(r.page || "All pages");
      parts[index < 0 ? 2 : index] += r[metric];
    }
    return parts.map((_, i) => sum(parts.slice(0, i + 1)));
  });
  return { names, layers };
}

// Keep the v10 landscape's deterministic texture. Each measured point is an
// anchor of the contour, and the outermost layer is the daily total.
function draw(box, days, metric, values, prior, groups, choose) {
  const canvas = box.querySelector("canvas"),
    compare = !!prior,
    period = days.length;
  if (!box.clientWidth) return;
  let c = canvas.getContext("2d"),
    W = box.clientWidth,
    H = box.clientHeight,
    D = Math.min(devicePixelRatio * 1.3, 2.5),
    mini = W < 640;
  canvas.width = W * D;
  canvas.height = H * D;
  c.scale(D, D);
  let seed = 2457,
    rand = () =>
      (seed = (Math.imul(1664525, seed) + 1013904223) >>> 0) / 4294967296;
  let pad = mini ? 26 : 48,
    dx = (W - pad * 2) / (period - 1),
    X = (j) => pad + j * dx,
    peak = Math.max(...values, ...(compare ? prior : [])),
    top = mini ? 66 : 58,
    Y = (v) => H - 2 - ((H - top - 2) * v) / (peak || 1);
  const grad = (a, b, ...cl) => {
    let g = c.createLinearGradient(0, a, 0, b);
    cl.forEach((x, i) => g.addColorStop(i / (cl.length - 1), x));
    return g;
  };
  c.fillStyle = grad(
    0,
    H,
    "#fff",
    compare ? "#f4faf7" : "#fffaec",
    compare ? "#fff" : "#f7e5b8",
  );
  c.fillRect(0, 0, W, H);
  function line(x, y, x2, y2, col, width = 1) {
    c.beginPath();
    c.moveTo(x, y);
    c.lineTo(x2, y2);
    c.strokeStyle = col;
    c.lineWidth = width;
    c.stroke();
  }
  if (!compare) {
    let sx = W * 0.184,
      sy = H * 0.37,
      R = Math.min(H * 0.148, W * 0.066);
    c.beginPath();
    c.arc(sx, sy, R, 0, 7);
    c.fillStyle = grad(sy - R, sy + R, "#ffc777", "#ffdf99");
    c.fill();
    if (!mini)
      for (let p = 0; p < 6; p++) {
        let x = sx + R + 22 + p * 14,
          y = sy - 54 - 12 * Math.sin(p * 0.9) + rand() * 10,
          l = 3 + rand() * 3;
        c.beginPath();
        c.moveTo(x - l, y - 2);
        c.quadraticCurveTo(x - 1, y - 2, x, y + 1);
        c.quadraticCurveTo(x + 1, y - 2, x + l, y - 3);
        c.strokeStyle = "#345e59";
        c.lineWidth = 1.2;
        c.stroke();
      }
  }
  c.setLineDash([2, 5]);
  for (let j = 0; j < period; j++) line(X(j), 30, X(j), H, "#264b441a");
  c.setLineDash([]);
  const paint = (vs, k) => {
    let ys = vs.map(Y),
      points = [],
      contour = (x, y, u, v, d) => {
        if (d === 0) {
          points.push([u, v]);
          return;
        }
        let q = 0.44 + rand() * 0.12,
          m = x + (u - x) * q,
          n =
            y +
            (v - y) * q +
            (rand() - 0.5) *
              Math.min((u - x) * 0.41, 24, Math.max(0, H - (y + v) / 2));
        contour(x, y, m, n, d - 1);
        contour(m, n, u, v, d - 1);
      };
    let x = 0,
      y = ys[0] + (H - ys[0]) * 0.19;
    points.push([x, y]);
    for (let j = 0; j <= period; j++) {
      let u = j === period ? W : X(j),
        v = j === period ? ys.at(-1) + (H - ys.at(-1)) * 0.25 : ys[j];
      contour(x, y, u, v, mini ? 4 : 6);
      x = u;
      y = v;
    }
    let poly = new Path2D();
    points.forEach(([x, y]) => poly.lineTo(x, y));
    let area = new Path2D(poly);
    area.lineTo(W, H);
    area.lineTo(0, H);
    area.closePath();
    let palette = [
        ["#12645e", "#063d42", "#062e36"],
        ["#37b09a", "#168877", "#095f5e"],
        ["#f7c979", "#efa75d", "#ce7945"],
      ][k],
      min = Math.min(...ys);
    c.fillStyle = grad(min, H, ...palette);
    c.fill(area);
    c.save();
    c.clip(area);
    for (let j = 0; j < points.length; j += 2) {
      let [x, y] = points[j],
        u = points[Math.min(j + 2, points.length - 1)],
        dir = u[1] - y;
      c.beginPath();
      c.moveTo(x, y);
      c.lineTo(...u);
      c.lineTo(x + (rand() - 0.77) * 50, y + rand() * 85);
      c.fillStyle = dir > 0 ? "#041c3314" : "#ffffda24";
      c.fill();
    }
    for (let v = 1; v <= 32; v++) {
      c.beginPath();
      points.forEach(([x, y], j) =>
        c.lineTo(
          x + v * (0.26 + Math.cos(x / 78) * 0.85),
          y + v * 3.8 * (1 + 0.18 * Math.cos(x / 68 + v * 0.04)),
        ),
      );
      c.strokeStyle = k === 0 ? "#89e2bb62" : "#ffffdb80";
      c.lineWidth = 0.7;
      c.stroke();
    }
    c.restore();
    c.strokeStyle = ["#0a5652", "#0c8979", "#e79d51"][k];
    c.lineWidth = 1.5;
    c.stroke(poly);
  };
  if (compare) {
    for (let j = 0; j < 2; j++) {
      let z = j ? values : prior;
      c.beginPath();
      z.forEach((v, i) => c.lineTo(X(i), Y(v)));
      c.lineWidth = 2.6;
      c.strokeStyle = j ? "#006f5d" : "#96a7a4";
      c.setLineDash(j ? [] : [5, 5]);
      c.stroke();
      if (j) {
        c.lineTo(X(period - 1), H);
        c.lineTo(pad, H);
        c.fillStyle = grad(52, H, "#14997244", "#d7f4e633");
        c.fill();
        z.forEach((v, i) => {
          c.beginPath();
          c.arc(X(i), Y(v), 3.7, 0, 7);
          c.fillStyle = "#086d58";
          c.fill();
        });
      }
    }
  } else {
    groups.names
      .map((_, i) => i)
      .reverse()
      .forEach((i) =>
        paint(
          groups.layers.map((v) => v[i]),
          groups.names.length === 1 ? 1 : i,
        ),
      );
    if (groups.names.length > 1) {
      for (let x = 0; x < W; x += 1 + rand() * 4) {
        let h =
          (0.35 + rand() * 0.85) *
          (5 + 40 * Math.pow(Math.abs(x / W - 0.5) * 2, 9)) *
          (mini ? 0.65 : 1);
        c.fillStyle = "#052e32";
        c.beginPath();
        c.moveTo(x, H - h);
        for (let j = 1; j <= 6; j++) {
          c.lineTo(x + h * j * 0.028, H - h + (h * j) / 6);
          c.lineTo(x + h * j * 0.012, H - h + (h * j) / 6);
        }
        c.lineTo(x - h * 0.17, H);
        for (let j = 5; j > 0; j--) {
          c.lineTo(x - h * j * 0.012, H - h + (h * j) / 6);
          c.lineTo(x - h * j * 0.028, H - h + (h * j) / 6);
        }
        c.fill();
      }
    }
    for (let n = 0; n < W * H * 0.065; n++) {
      let x = rand() * W,
        y = rand() * H;
      c.fillStyle = rand() > 0.45 ? "#fffcde2b" : "#143b2b12";
      c.fillRect(x, y, 0.85, 0.85);
    }
  }
  const stride = Math.max(1, Math.ceil(period / (mini ? 4 : 14)));
  box.nextElementSibling.innerHTML = days
    .map((day, i) =>
      i === period - 1 || (i % stride === 0 && period - 1 - i >= stride)
        ? `<span style="left:${X(i)}px">${short(day.date)}</span>`
        : "",
    )
    .join("");
  const pin = box.querySelector(".pin"),
    bubble = box.querySelector(".bubble");
  let selected;
  const show = (index) => {
    selected = Math.max(0, Math.min(period - 1, index));
    const x = X(selected);
    pin.style.left = x + "px";
    pin.style.setProperty("--y", Y(values[selected]) + "px");
    const text = number(values[selected]) + " " + labels[metric].toLowerCase();
    box.setAttribute("aria-valuenow", selected + 1);
    box.setAttribute("aria-valuetext", days[selected].date + ", " + text);
    bubble.innerHTML =
      "<span>" +
      short(days[selected].date) +
      "</span>　<b>" +
      text +
      "</b>" +
      (compare
        ? "<div>Previous <b>" + number(prior[selected]) + "</b></div>"
        : "");
    const h = bubble.offsetWidth / 2 + 4;
    bubble.style.left = Math.max(h, Math.min(W - h, x)) + "px";
  };
  show(values.indexOf(Math.max(...values)));
  box.onpointermove = box.onpointerdown = (e) =>
    show(Math.round((e.clientX - box.getBoundingClientRect().left - pad) / dx));
  box.onclick = () => choose(selected);
  box.onkeydown = (e) => {
    if (!["ArrowLeft", "ArrowRight", "Enter", "Home", "End"].includes(e.key))
      return;
    e.preventDefault();
    if (e.key === "Enter") choose(selected);
    else
      show(
        e.key === "Home"
          ? 0
          : e.key === "End"
            ? period - 1
            : selected + (e.key === "ArrowLeft" ? -1 : 1),
      );
  };
}
