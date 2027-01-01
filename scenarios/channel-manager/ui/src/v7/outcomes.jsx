import React, { useState, useEffect } from "react";
import { B, sky } from "./shared";
import {
  ChevronRight,
  Flag,
  ArrowRight,
  Plus,
  RefreshCw,
  ShoppingBag,
} from "lucide-react";
import { request } from "./request";
import { ResultSources } from "./resultSources";
import { resultReport } from "./resultReport";
import { Dashboard } from "./resultDashboard";
import { RecordEvent } from "./recordEvent";

function useResults() {
  const [report, setReport] = useState(null),
    [revision, reload] = useState(0),
    [error, fail] = useState(""),
    [loading, setLoading] = useState(true);

  useEffect(() => {
    let active = true;
    setLoading(true);
    fail("");
    request("/results")
      .then((data) => {
        if (active) setReport(data);
      })
      .catch((e) => {
        if (active) fail(e.message);
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [revision]);
  const refresh = () => reload((x) => x + 1);
  return { report, error, loading, refresh };
}

export function HeroTotals({ s, posts, visit }) {
  const { report, error, loading, refresh } = useResults();
  const results = report && resultReport(report, posts, 7, s.goal);
  const measured = results?.data.length > 0;
  return (
    <section className="hero" style={{ "--art": "url(" + sky + ")" }}>
      <div className="overline">
        <Flag />
        {measured ? "Last 7 days · UTC" : "Campaign goal"}
      </div>
      <h2>{s.name}</h2>
      {error ? (
        <B cls="link" onClick={refresh}>
          Results unavailable · Retry
        </B>
      ) : loading ? (
        <p role="status">Loading results…</p>
      ) : measured ? (
        <div className="funnel">
          {results.totals.map((n, i) => (
            <React.Fragment key={i}>
              {i > 0 && <ChevronRight />}
              <button onClick={() => visit("Results", i)}>
                {n.toLocaleString("en-US")}
                <small>{results.names[i]}</small>
              </button>
            </React.Fragment>
          ))}
        </div>
      ) : (
        <p>{s.goal}</p>
      )}
      <B cls="link" onClick={() => visit("Results")}>
        View results <ArrowRight />
      </B>
    </section>
  );
}

export function Outcomes(props) {
  const { report, error, loading, refresh } = useResults();
  const [checking, check] = useState(false);
  const [recording, record] = useState(false),
    [notice, setNotice] = useState("");
  const published = props.posts.filter((p) => p.st === "Published");
  const actions = (
    <>
      {(published.length > 0 || props.prefs?.apps?.["Site analytics"]) && (
        <B cls="line" onClick={() => check(true)}>
          <ShoppingBag />
          Check sales
        </B>
      )}
      {published.length > 0 && (
        <B cls="line" onClick={() => record(true)}>
          <Plus />
          Record event
        </B>
      )}
      <B
        cls="line end"
        aria-label="Refresh"
        disabled={loading}
        onClick={refresh}
      >
        <RefreshCw />
        <span>{loading ? "Refreshing" : "Refresh"}</span>
      </B>
    </>
  );
  return (
    <>
      {error && (
        <div className="row" role="alert">
          {report ? "Showing previous results. " : ""}
          {error}
          <B cls="line" onClick={refresh}>
            Retry
          </B>
        </div>
      )}
      {notice && <div role="status">{notice}</div>}
      {!report && loading && (
        <section className="paper oc-loading" role="status">
          Loading results…
        </section>
      )}
      {report && <Dashboard {...props} report={report} actions={actions} />}
      {checking && (
        <ResultSources {...props} close={() => check(false)} manual={report} />
      )}
      {recording && (
        <RecordEvent
          posts={published}
          goal={props.s.goal}
          close={() => record(false)}
          saved={(created) => {
            record(false);
            setNotice(
              created ? "Recorded event." : "This event was already counted.",
            );
            refresh();
          }}
        />
      )}
    </>
  );
}
