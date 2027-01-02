import { useState, useEffect } from "react";
import { loadWorkspace, writer } from "./workspace";
import { Workspace } from "./app";
import { Skeleton } from "./recovery";
import { B } from "./shared";
import "./style.css";
import "./profile.css";
import "./setup.css";
import "./outcomes.css";
import "./compose.css";
import "./improve.css";
import "./preferences.css";
import "./funding.css";
import "./connections.css";
import "./alerts.css";
import "./workspace.css";

export default function Root() {
  const [session, setSession] = useState(null);
  const [status, report] = useState({});
  const [attempt, retry] = useState(0);
  useEffect(() => {
    let active = true;
    report({});
    loadWorkspace()
      .then(({ revision, state }) => {
        if (active)
          setSession({ initial: state, queue: writer(revision, report) });
      })
      .catch((error) => {
        if (active) report({ error });
      });
    return () => {
      active = false;
    };
  }, [attempt]);
  useEffect(() => {
    const warn = (e) => {
      if (session?.queue.dirty()) {
        e.preventDefault();
        e.returnValue = true;
      }
    };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [session]);
  if (!session)
    return status.error ? (
      <div className="failure" role="alert">
        <h2>Couldn’t load your workspace</h2>
        <p>{status.error.message}</p>
        <B cls="primary" onClick={() => retry((n) => n + 1)}>
          Try again
        </B>
      </div>
    ) : (
      <Skeleton />
    );
  const { initial, queue } = session;
  return (
    <>
      <Workspace initial={initial} persist={queue.push} queue={queue} />
      {status.saving && (
        <small className="sync" role="status">
          Saving…
        </small>
      )}
      {status.error && (
        <section className="sync issue" role="alert">
          <strong>Changes haven’t been saved</strong>
          <p>
            {status.error.status === 409
              ? "Another tab changed this workspace. Save a private copy before reloading."
              : status.error.message}
          </p>
          <div className="actions">
            {status.error.status !== 409 && (
              <B cls="primary" onClick={queue.retry}>
                Retry
              </B>
            )}
            <B
              cls="line"
              onClick={() => {
                const a = document.createElement("a");
                a.href = URL.createObjectURL(
                  new Blob([JSON.stringify(queue.latest())], {
                    type: "application/json",
                  }),
                );
                a.download = "channel-workspace.json";
                a.click();
                setTimeout(() => URL.revokeObjectURL(a.href), 1000);
              }}
            >
              Save a copy
            </B>
            <B cls="link" onClick={() => location.reload()}>
              Reload saved version
            </B>
          </div>
        </section>
      )}
    </>
  );
}
