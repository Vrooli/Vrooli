import React, { useEffect, useState } from "react";

export function modelCredits(models) {
  return Object.entries(models || {}).map(([task, model]) => task + " · " + model).join(", ") || "Model unrecorded";
}

export default function ShowcasePlan({ api }) {
  const [plan, setPlan] = useState(null);
  const [count, setCount] = useState(3);
  const [selected, setSelected] = useState("");
  const [error, setError] = useState("");
  useEffect(() => {
    let active = true;
    api("/api/v1/quality/showcases").then((data) => {
      if (active) setPlan(data.items);
    }).catch((err) => { if (active) setError(err.message); });
    return () => { active = false; };
  }, [api]);
  if (error) return <div className="error-banner">{error}</div>;
  if (!plan?.length) return null;
  const routes = selected ? plan.filter((r) => r.format === selected) : plan.slice(0, count);
  return (
    <section aria-label="Showcase planner">
      <div className="controls">
        <div className="field">
          <label htmlFor="route">Showcase evidence</label>
          <select id="route" value={selected} onChange={(e) => setSelected(e.target.value)}>
            <option value="">Next batch · least coverage first</option>
            {plan.map((r) => <option key={r.format} value={r.format}>{r.name} · {r.rated}/{r.examples.length} rated</option>)}
          </select>
        </div>
        {!selected && <div className="field">
          <label htmlFor="batch">Batch size</label>
          <select id="batch" value={count} onChange={(e) => setCount(Number(e.target.value))}>
            {[1, 3, 5, 10].map((n) => <option key={n} value={n}>{n}</option>)}
          </select>
        </div>}
      </div>
      <div className="formats-grid">
        {routes.map((r) => <article className="format-card" key={r.format}>
          <span className="pill">{r.action}</span> <span className="pill">{r.trust_state}</span>
          <h3>{r.name}</h3>
          <p>{r.rated} of {r.examples.length} showcase cuts rated · {r.approved} approved</p>
          {r.examples.map((x) => <details key={x.version_id}>
            <summary>{x.title} · {x.review ? x.review.rating + "/" + x.review.scale : "unrated"}</summary>
            <p style={{overflowWrap:"anywhere"}}>{x.version_id} · {x.style_key || "Style unrecorded"} · {modelCredits(x.models)}</p>
            {x.review && <p>{x.review.reviewer} · {x.review.decision} · {x.review.feedback}</p>}
          </details>)}
          <details><summary>Next brief</summary><p style={{whiteSpace:"pre-wrap",overflowWrap:"anywhere"}}>{r.prompt}</p></details>
        </article>)}
      </div>
      <h2>Format catalog</h2>
    </section>
  );
}
