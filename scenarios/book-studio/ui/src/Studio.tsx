import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router-dom";
import {
  proofAssetUrl,
  request,
  type Trust,
  type TrustRow,
} from "./api/studio";
import { useConcepts, useTrust } from "./hooks/useStudioData";
import { humanizeId } from "./lib/bookFormat";
import { strings } from "./consts/strings";
import { useTranslation } from "./i18n";
import "./studio-library.css";

interface Style {
  id: string;
  role: string;
  name: string;
  summary: string;
  book_types: string[];
  sample?: { edition: string; asset: string };
  web?: string;
}
interface Resources {
  styles: Style[];
  skills: { id: string; summary: string; body: string; revision: string }[];
  types: string[];
  routes: Record<string, { label: string; task: string; skills: string[] }>;
  research: Record<string, string>;
  postures: Record<string, string>;
}
interface Study {
  key: string;
  title: string;
  task: string;
  book_type: string;
  cover_style: string;
  prompt: string;
  gaps: {
    id: string;
    briefs: number;
    reviews: { id: string; statement: string }[];
  }[];
}
interface Brief {
  brief: string;
  reader: string;
  reference: string;
  type: string;
  research: string;
  posture: string;
  edition: string;
  cover: string;
  illustration: string;
  interactive: string;
  route: string;
  purpose: string;
  skills: string[];
}
interface Receipt {
  id: string;
  input: Brief;
  prompt: string;
  created?: string;
}
const roles = ["cover", "illustration", "interactive"] as const;
const skillName = (id: string) => humanizeId(id.replace(/^book-studio-/, ""));
const useResources = () =>
  useQuery({
    queryKey: ["studio", "resources"],
    queryFn: ({ signal }) =>
      request<Resources>("/quality/resources", { signal }),
  });
const requestUrl = (fields: Record<string, string>) =>
  "/request?" + new URLSearchParams(fields).toString();

function Evidence({ row }: { row?: TrustRow }) {
  const { t } = useTranslation();
  const score = row?.ratings?.calibrated_average;
  return (
    <small className="evidence">
      {row ? humanizeId(row.trust_state) : t(strings.folio.untested)} ·{" "}
      {score == null
        ? t(strings.folio.noRating)
        : t(strings.folio.rating, {
            score,
            total: row?.ratings?.calibrated_count,
          })}
    </small>
  );
}

function Prompt({ text }: { text: string }) {
  const { t } = useTranslation();
  const [status, setStatus] = useState<"copy" | "copied" | "manual">("copy");
  const content = useRef<HTMLPreElement>(null);
  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setStatus("copied");
    } catch {
      setStatus("manual");
      if (content.current)
        window.getSelection()?.selectAllChildren(content.current);
    }
  }
  return (
    <div className="prompt-sheet">
      <button
        type="button"
        className="studio-text-link"
        aria-live="polite"
        onClick={() => {
          void copy();
        }}
      >
        {t(strings.folio[status])}
      </button>
      <pre ref={content} dir="auto">
        {text}
      </pre>
    </div>
  );
}

export function Collections({ children }: { children: ReactNode }) {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const tabs = [
    "Examples",
    "Styles",
    "Skills",
    "Methods",
    "Practice",
    "Evidence",
  ] as const;
  const current =
    tabs.find((t) => t === params.get("collection")) ?? "Examples";
  return (
    <>
      <nav className="folio-tabs" aria-label={t(strings.folio.collections)}>
        {tabs.map((tab) => (
          <button
            key={tab}
            aria-current={tab === current ? "page" : undefined}
            onClick={() => {
              setParams({ collection: tab });
            }}
          >
            {t(strings.folio[tab])}
          </button>
        ))}
      </nav>
      {current === "Examples" ? children : <Collection tab={current} />}
    </>
  );
}

function Collection({ tab }: { tab: string }) {
  const { t } = useTranslation();
  const resources = useResources();
  const trust = useTrust();
  const [role, setRole] = useState("cover");
  const [search, setSearch] = useState("");
  const [limit, setLimit] = useState(3);
  const [dimension, setDimension] = useState("review_facets");
  if (!resources.data || !trust.data)
    return (
      <p role="status">
        {resources.isError || trust.isError
          ? t(strings.folio.loadFailed)
          : t(strings.folio.loading)}
      </p>
    );
  const { skills, styles, routes } = resources.data;
  const report: Trust & { library_plan?: Study[] } = trust.data;
  const rows = (key: string) => report.dimensions[key]?.items ?? [];
  const filtered = styles.filter(
    (s) =>
      s.role === role &&
      [s.name, s.summary, ...s.book_types.map(humanizeId)]
        .join(" ")
        .toLowerCase()
        .includes(search.toLowerCase().trim()),
  );
  filtered.sort((a,b) => Number(Boolean(b.sample)) - Number(Boolean(a.sample)));
  if (tab === "Styles")
    return (
      <>
        <div className="folio-tools">
          {roles.map((key) => (
            <button
              key={key}
              aria-pressed={role === key}
              onClick={() => {
                setRole(key);
                setSearch("");
              }}
            >
              {t(strings.folio[key])}
            </button>
          ))}
          <input
            aria-label={t(strings.folio.find)}
            placeholder={t(strings.folio.search)}
            value={search}
            onChange={(e) => {
              setSearch(e.target.value);
            }}
          />
        </div>
        <p className="studio-muted">
          {t(strings.folio.directions, { total: filtered.length })}
        </p>
        <div className="folio-grid">
          {filtered.map((style) => (
            <article key={style.id}>
              {style.sample && (
                <img
                  loading="lazy"
                  alt={style.name}
                  src={proofAssetUrl(style.sample.edition, style.sample.asset)}
                />
              )}
              <h2>{style.name}</h2>
              <Evidence
                row={rows(role + "_styles").find((r) => r.id === style.id)}
              />
              <p>{style.summary}</p>
              {style.web && (
                <small>
                  {t(strings.folio.web, { name: humanizeId(style.web) })}
                </small>
              )}
              <Link
                className="studio-text-link"
                to={requestUrl({ [style.role]: style.id })}
              >
                {t(strings.folio.useStyle)}
              </Link>
            </article>
          ))}
        </div>
      </>
    );
  if (tab === "Skills")
    return (
      <div className="folio-list">
        {skills.map((s) => (
          <article key={s.id}>
            <h2>{skillName(s.id)}</h2>
            <Evidence
              row={rows("skills").find((r) => r.id === s.id + "@" + s.revision)}
            />
            <p>{s.summary}</p>
            <Link className="studio-text-link" to={requestUrl({ skill: s.id })}>
              {t(strings.folio.useSkill)}
            </Link>
            <details>
              <summary>
                {t(strings.folio.read)}
                <small> · {s.revision}</small>
              </summary>
              <pre>{s.body}</pre>
            </details>
          </article>
        ))}
      </div>
    );
  if (tab === "Methods")
    return (
      <div className="folio-grid">
        {Object.entries(routes).map(([key, r]) => (
          <article key={key}>
            <h2>{r.label}</h2>
            <p>{r.task}</p>
            <small>{r.skills.map(skillName).join(" · ")}</small>
            <Link className="studio-text-link" to={requestUrl({ route: key })}>
              {t(strings.folio.methodLink)}
            </Link>
          </article>
        ))}
      </div>
    );
  if (tab === "Practice") {
    const plans = report.library_plan ?? [];
    return (
      <div className="folio-list">
        <p>{t(strings.folio.practiceInfo)}</p>
        {plans.length > 0 ? (
          <label>
            {t(strings.folio.batch)}{" "}
            <select
              value={Math.min(limit, plans.length)}
              onChange={(e) => {
                setLimit(Number(e.target.value));
              }}
            >
              {plans.map((s, i) => (
                <option key={s.key}>{i + 1}</option>
              ))}
            </select>
          </label>
        ) : (
          <p>{t(strings.folio.none)}</p>
        )}
        {plans.slice(0, limit).map((s) => (
          <article key={s.key}>
            <small>
              {humanizeId(s.book_type)} · {humanizeId(s.cover_style)}
            </small>
            <h2>{s.title}</h2>
            <p>{s.task}</p>
            {s.gaps.map((g) => (
              <div key={g.id}>
                <small>
                  {humanizeId(g.id)} ·{" "}
                  {t(strings.folio.briefs, { total: g.briefs })}
                </small>
                {g.reviews.map((r) => (
                  <blockquote key={r.id}>{r.statement}</blockquote>
                ))}
              </div>
            ))}
            <Link
              className="studio-text-link"
              to={requestUrl({
                purpose: "study",
                type: s.book_type,
                cover: s.cover_style,
                brief: s.title + " — " + s.task,
              })}
            >
              {t(strings.folio.customize)}
            </Link>
            <details>
              <summary>{t(strings.folio.prompt)}</summary>
              <Prompt text={s.prompt} />
            </details>
          </article>
        ))}
      </div>
    );
  }
  return (
    <div className="folio-list">
      <p>{t(strings.folio.evidenceInfo)}</p>
      <select
        aria-label={t(strings.folio.group)}
        value={dimension}
        onChange={(e) => {
          setDimension(e.target.value);
        }}
      >
        {Object.keys(report.dimensions).map((key) => (
          <option key={key} value={key}>
            {humanizeId(key.replace(/_/g, " "))}
          </option>
        ))}
      </select>
      {rows(dimension).length === 0 && <p>{t(strings.folio.empty)}</p>}
      {rows(dimension).map((row) => (
        <article key={row.id}>
          <h2>{row.id}</h2>
          <Evidence row={row} />
          <p>
            {t(strings.folio.stats, {
              editions: row.editions,
              findings: row.open_findings,
              blockers: row.open_blockers,
            })}
          </p>
          <small>{row.reasons?.join(" · ")}</small>
        </article>
      ))}
    </div>
  );
}

export function RequestPage() {
  const { t } = useTranslation();
  const [params] = useSearchParams();
  const resources = useResources();
  const concepts = useConcepts();
  const saved = useQuery({
    queryKey: ["studio", "requests"],
    queryFn: ({ signal }) =>
      request<{ requests: Receipt[] }>("/quality/requests", { signal }),
  });
  const get = (key: string) => params.get(key) ?? "";
  const [form, setForm] = useState<Brief>(() => ({
    brief: get("brief"),
    reader: "",
    reference: "",
    type: get("type"),
    research: "first",
    posture: "adaptive",
    edition: get("edition"),
    route: get("route") || "auto",
    purpose: get("purpose") || "book",
    cover: get("cover"),
    illustration: get("illustration"),
    interactive: get("interactive"),
    skills: params.getAll("skill"),
  }));
  const [receipt, setReceipt] = useState<Receipt>();
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (receipt) {
      heading.current?.focus();
    }
  }, [receipt]);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const update = (patch: Partial<Brief>) => {
    setForm({ ...form, ...patch });
    setReceipt(undefined);
    setError("");
  };
  const compose = async (save: boolean) => {
    setPending(true);
    setError("");
    try {
      const result = await request<Receipt>(
        "/quality/requests?save=" + String(save),
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(form),
        },
      );
      setReceipt(result);
      if (save) void saved.refetch();
    } catch {
      setError(t(strings.folio.failed));
    } finally {
      setPending(false);
    }
  };
  const data = resources.data;
  if (!data)
    return (
      <div className="studio-page">
        {resources.isError
          ? t(strings.folio.optionsFailed)
          : t(strings.folio.wait)}
      </div>
    );
  const field = (key: keyof Omit<Brief, "skills">) => ({
    value: form[key],
    onChange: (e: { target: { value: string } }) => {
      update({ [key]: e.target.value });
    },
  });
  return (
    <div className="studio-page commission">
      <header>
        <h1 className="concept-title">{t(strings.folio.request)}</h1>
        <p className="concept-subtitle">{t(strings.folio.intro)}</p>
      </header>
      <div className="commission-grid">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void compose(false);
          }}
        >
          <fieldset disabled={pending}>
            <label>
              {t(strings.folio.destination)}
              <select {...field("purpose")}>
                <option value="book">{t(strings.folio.book)}</option>
                <option value="study">{t(strings.folio.study)}</option>
              </select>
            </label>
            <label>
              {t(strings.folio.start)}
              <select {...field("edition")}>
                <option value="">{t(strings.folio.newIdea)}</option>
                {concepts.data?.concepts.map((c) => (
                  <option key={c.key} value={c.featured_edition_id}>
                    {c.title} · {c.featured_version}
                  </option>
                ))}
                {form.edition &&
                  !concepts.data?.concepts.some(
                    (c) => c.featured_edition_id === form.edition,
                  ) && (
                    <option value={form.edition}>
                      {t(strings.folio.exact, { id: form.edition.slice(0, 8) })}
                    </option>
                  )}
              </select>
            </label>
            <label>
              {t(strings.folio.brief)}
              <textarea
                required
                rows={4}
                maxLength={8000}
                placeholder={t(strings.folio.briefHint)}
                {...field("brief")}
              />
            </label>
            <label>
              {t(strings.folio.reader)}
              <input
                {...field("reader")}
                placeholder={t(strings.folio.readerHint)}
              />
            </label>
            <label>
              {t(strings.folio.type)}
              <select {...field("type")}>
                <option value="">{t(strings.folio.choice)}</option>
                {data.types.map((t) => (
                  <option key={t} value={t}>
                    {humanizeId(t)}
                  </option>
                ))}
              </select>
            </label>
            <label>
              {t(strings.folio.method)}
              <select {...field("route")}>
                {Object.entries(data.routes).map(([key, r]) => (
                  <option key={key} value={key}>
                    {r.label}
                  </option>
                ))}
              </select>
            </label>
            <small>{data.routes[form.route]?.task}</small>
            <label>
              {t(strings.folio.researchScope)}
              <select {...field("research")}>
                {Object.entries(data.research).map(([key, label]) => (
                  <option key={key} value={key}>
                    {label}
                  </option>
                ))}
              </select>
            </label>
            <label>
              {t(strings.folio.guidance)}
              <select {...field("posture")}>
                {Object.entries(data.postures).map(([key, v]) => (
                  <option key={key} value={key}>
                    {v}
                  </option>
                ))}
              </select>
            </label>
            {roles.map((role) => {
              const style = data.styles.find((s) => s.id === form[role]);
              return (
                <div key={role}>
                  <label>
                    {t(strings.folio[`${role}Style` as const])}
                    <select {...field(role)}>
                      <option value="">{t(strings.folio.choice)}</option>
                      {data.styles
                        .filter((s) => s.role === role)
                        .map((s) => (
                          <option key={s.id} value={s.id}>
                            {s.name}
                          </option>
                        ))}
                    </select>
                  </label>
                  {style && (
                    <div className="style-selection">
                      {style.sample && (
                        <img
                          alt={style.name}
                          src={proofAssetUrl(
                            style.sample.edition,
                            style.sample.asset,
                          )}
                        />
                      )}
                      <small>{style.summary}</small>
                    </div>
                  )}
                </div>
              );
            })}
            <label>
              {t(strings.folio.references)}
              <input
                placeholder={t(strings.folio.referenceHint)}
                {...field("reference")}
              />
            </label>
            <details>
              <summary>
                {t(strings.folio.additional, { total: form.skills.length })}
              </summary>
              {data.skills.map((s) => (
                <label className="skill-choice" key={s.id}>
                  <input
                    type="checkbox"
                    checked={form.skills.includes(s.id)}
                    onChange={(e) => {
                      update({
                        skills: e.target.checked
                          ? [...form.skills, s.id]
                          : form.skills.filter((k) => k !== s.id),
                      });
                    }}
                  />
                  {skillName(s.id)}
                </label>
              ))}
            </details>
            <button className="compose" disabled={!form.brief.trim()}>
              {pending ? t(strings.folio.pending) : t(strings.folio.build)}
            </button>
          </fieldset>
          {error && <p role="alert">{error}</p>}
        </form>
        <aside aria-live="polite">
          {receipt ? (
            <>
              <h2 ref={heading} tabIndex={-1}>
                {receipt.created
                  ? t(strings.folio.saved)
                  : t(strings.folio.prompt)}
              </h2>
              {!receipt.created && (
                <button
                  className="compose"
                  disabled={pending}
                  onClick={() => {
                    void compose(true);
                  }}
                >
                  {t(strings.folio.save)}
                </button>
              )}
              {receipt.created && <code style={{ overflowWrap: "anywhere" }}>{receipt.id}</code>}
              <Prompt key={receipt.id} text={receipt.prompt} />
            </>
          ) : (
            <>
              <h2>{t(strings.folio.receives)}</h2>
              <p>{t(strings.folio.details)}</p>
              <Link
                className="studio-text-link"
                to="/library?collection=Styles"
              >
                {t(strings.folio.explore)}
              </Link>
            </>
          )}
          {saved.isError && <p>{t(strings.folio.unavailable)}</p>}
          {!!saved.data?.requests.length && (
            <>
              <h2>{t(strings.folio.history)}</h2>
              {saved.data.requests.map((r) => (
                <button
                  className="saved-brief"
                  key={r.id}
                  disabled={pending}
                  onClick={() => {
                    setReceipt(r);
                    setForm({ ...r.input, research: r.input.research ?? "first" });
                    setError("");
                  }}
                >
                  {r.input.brief.slice(0, 100)} · {r.created?.slice(0, 10)}
                </button>
              ))}
            </>
          )}
        </aside>
      </div>
    </div>
  );
}
