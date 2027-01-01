import { useState } from "react";
import {
  B,
  Blank,
  Check,
  Field,
  Form,
  Hint,
  Sparkles,
  Tabs,
  post,
} from "./shared";
import { request } from "./request";
import { cleanDestination, commentKey } from "./links";

export const checkReplies = "Check replies and stats";
const followUp = "Find the next post";
const checkLink = "Check campaign link";

function assist(action, data) {
  return request("/assistance/" + action, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(data),
  });
}

export function Task({ p, m, patch, prefs, open }) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const [id, setID] = useState("");
  if (!prefs.apps?.["Agent Manager"])
    return (
      <B cls="line" onClick={() => open("integrate", "Agent Manager")}>
        Review Agent Manager access
      </B>
    );
  if (id)
    return (
      <Hint>
        Saved in Agent Manager · {id}
        <br />
        Open the task there to review and run it.
      </Hint>
    );
  async function save() {
    setPending(true);
    setError("");
    try {
      const result = await assist("task", {
        kind: m ? "reply" : "followup",
        post: p.copy,
        comment: m?.q,
      });
      if (!result?.id || typeof result.id !== "string") {
        throw new Error(
          "Agent Manager did not confirm a task ID. Check the task before retrying.",
        );
      }
      setID(result.id);
      patch({}, "Saved Agent Manager task", p.name + " · " + result.id);
    } catch (e) {
      setError(e.message);
    } finally {
      setPending(false);
    }
  }
  return (
    <details>
      <summary>Ask Agent Manager</summary>
      <p>
        Share the public post{m ? " and the comment above" : ""} to prepare a
        draft. You decide whether to run the task in Agent Manager.
      </p>
      <div className="bubble">{p.copy}</div>
      <B cls="line" disabled={pending || !p.copy?.trim()} onClick={save}>
        {pending ? "Saving…" : "Save task for review"}
      </B>
      {error && <p role="alert">{error}</p>}
    </details>
  );
}

// A reading stays local to the dialog until confirmed. Matching public
// permalinks preserve draft replies and resolution state across imports.
function ImportReplies({
  s,
  all = s,
  p,
  patch,
  done,
  prefs,
  open,
  manualDraft,
  rememberDraft,
}) {
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const [preview, setPreview] = useState(null);
  const [mode, setMode] = useState("Manual");

  const account = s.accounts[p.a];
  const existing = new Set(
    [
      ...all.posts.map((x) => x.receipt),
      ...all.msgs.flatMap((x) => [x.sourceURL, x.receipt]),
    ]
      .filter(Boolean)
      .map((x) => commentKey(x, account, p.receipt) || cleanDestination(x)),
  );
  function importData(comments, observation) {
    const now = Date.now();
    const nextID = all.msgs.reduce((id, m) => Math.max(id, m.id + 1), now);
    if (comments.some(c => !commentKey(c.url, account, p.receipt))) {
      setError("Check the comment link against the original public post. No changes made.");
      return;
    }
    const seen = new Set(existing);
    const fresh = comments
      .filter((c) => {
        const key = commentKey(c.url, account, p.receipt);
        if (!key || seen.has(key)) return false;
        seen.add(key);
        return true;
      })
      .map((c, i) => ({
        id: nextID + i,
        n: c.name.trim(),
        q: c.text.trim(),
        from: p.id,
        sourceURL: c.url.trim(),
        sourceId: commentKey(c.url, account, p.receipt),
        visibility: "public",
        provider: account.p === "Website" ? "site" : account.p.toLowerCase(),
        identityId: account.identityId || "manual-account/" + p.a,
        conversationId: p.releaseId || "workspace/post/" + p.id,
        origin: mode === "Manual" ? "operator_import" : "operator_reviewed_reading",
        readingRef: mode === "Manual" ? "" : preview.ref,
        importedAt: new Date(now).toISOString(),
      }));
    const checks =
      observation &&
      !all.checks.some(
        (c) =>
          c.id === p.id &&
          c.key === observation.key &&
          c.ref === observation.ref,
      )
        ? [...s.checks, observation]
        : s.checks;
    if (!fresh.length && checks === s.checks) {
      setError("Already recorded. No changes made.");
      return;
    }
    patch(
      { msgs: [...fresh, ...s.msgs], checks },
      "Imported public activity",
      p.name +
        " · " +
        fresh.length +
        " new replies" +
        (checks !== s.checks ? " · " + observation.value + " views" : ""),
    );
    done(
      fresh.length
        ? "Added " + fresh.length + (fresh.length === 1 ? " reply" : " replies")
        : "Views recorded",
    );
  }
  function manual({ name, text, url }) {
    if (
      !name.trim() ||
      !text.trim() ||
      !cleanDestination(url) ||
      !url.trim().startsWith("https://")
    )
      return setError("Enter a name, a comment and its public HTTPS link.");
    importData([{ name, text, url }]);
  }
  async function inspect({ id }) {
    setError("");
    setPreview(null);
    setPending(true);
    try {
      const reading = await assist("reading", {
        id: id.trim(),
        receipt: p.receipt,
      });
      setPreview({ ...reading, ref: "Device Control · " + id.trim() });
    } catch (e) {
      setError(e.message);
    } finally {
      setPending(false);
    }
  }
  return (
    <>
      <Tabs
        items={["Manual", "Device Control"]}
        v={mode}
        set={(value) => {
          setError("");
          setMode(value);
        }}
      />
      <div
        hidden={mode !== "Manual"}
        onChange={({ target }) =>
          rememberDraft({ ...manualDraft, [target.name]: target.value })
        }
      >
        <Form label="Import reply" onSubmit={manual}>
          <Field
            label="Public name"
            name="name"
            defaultValue={manualDraft?.name}
            maxLength={120}
            required
          />
          <small>Public replies only. Match the original post before importing. This is a partial reading.</small>
          <Field label="Comment">
            <textarea
              name="text"
              defaultValue={manualDraft?.text}
              maxLength={4000}
              required
            />
          </Field>
          <Field
            label="Comment link"
            name="url"
            defaultValue={manualDraft?.url}
            type="url"
            maxLength={2048}
            placeholder="https://"
            required
          />
        </Form>
        <B cls="link" onClick={() => open("measure", p.id)}>
          Add an observation
        </B>
      </div>
      {mode === "Device Control" &&
        (!prefs.apps?.["Device Control"] ? (
          <Hint warn>
            Enable Device Control to preview a reading.
            <B cls="link" onClick={() => open("integrate", "Device Control")}>
              Review access
            </B>
          </Hint>
        ) : !p.receipt?.startsWith("https://") ? (
          <Hint warn>
            A public post link is required to match a reading. Use manual import
            for a receipt ID.
          </Hint>
        ) : (
          <>
            <Hint>
              Read one completed Device Control execution for {account.h}. No
              browser will open. Only comments and views from this post can be
              imported.
            </Hint>
            <small>{p.receipt}</small>
            {pending ? (
              <p role="status">Checking execution…</p>
            ) : preview ? (
              <>
                <h3>Review activity</h3>
                {preview.views != null && (
                  <p>{preview.views.toLocaleString()} views</p>
                )}
                {preview.comments?.map((c) => (
                  <div className="bubble" key={c.url}>
                    <strong>{c.name}</strong>
                    {c.text}
                    <small>{c.url}</small>
                    {existing.has(commentKey(c.url, account, p.receipt)) && (
                      <small>Already imported</small>
                    )}
                  </div>
                ))}
                <B
                  cls="primary"
                  onClick={() =>
                    importData(
                      preview.comments || [],
                      preview.views != null
                        ? {
                            id: p.id,
                            key: "Views",
                            value: preview.views,
                            ref: preview.ref,
                          }
                        : null,
                    )
                  }
                >
                  Import new activity
                </B>
                <B
                  cls="line"
                  onClick={() => {
                    setPreview(null);
                    setError("");
                  }}
                >
                  Choose another reading
                </B>
              </>
            ) : (
              <Form label="Preview reading" onSubmit={inspect}>
                <Field label="Execution ID" name="id" required />
              </Form>
            )}
          </>
        ))}
      {error && <p role="alert">{error}</p>}
    </>
  );
}

export function Agent({
  initialTask,
  startAccount,
  s,
  visit,
  edit,
  open,
  ...props
}) {
  const [task, setTask] = useState(initialTask || followUp);
  const [drafts, setDrafts] = useState({});
  const dirty = Object.values(drafts).some((draft) =>
    Object.values(draft).some(Boolean),
  );
  const published = s.posts.filter((p) => p.st === "Published");
  const [selected, setSelected] = useState(
    published.find((p) => p.a === startAccount)?.id,
  );
  const p = published.find((p) => p.id === selected) || published[0];
  const counts = new Map();
  for (const { from } of s.msgs) counts.set(from, (counts.get(from) || 0) + 1);
  const best = published
    .map((post) => ({ post, count: counts.get(post.id) || 0 }))
    .sort(
      (a, b) =>
        b.count - a.count ||
        b.post.d?.localeCompare(a.post.d) ||
        b.post.id - a.post.id,
    )[0];
  return (
    <>
      <div className="row blue" data-unsaved={dirty ? "" : undefined}>
        <Sparkles />
        {s.name}
      </div>
      <h3>What should I work on?</h3>
      {[followUp, checkReplies, checkLink].map((x) => (
        <B
          cls={"line " + (x === task ? "picked" : "")}
          key={x}
          aria-pressed={task === x}
          onClick={() => setTask(x)}
        >
          {x}
          {task === x && <Check />}
        </B>
      ))}
      {task === checkLink ? (
        <>
          <p>Review the destination and see every post using it.</p>
          <B cls="primary" onClick={() => open("change")}>
            View linked posts
          </B>
        </>
      ) : !p ? (
        <Blank>
          Publish or import a post to start.
          <B cls="line" onClick={() => visit("Accounts")}>
            Open Accounts
          </B>
        </Blank>
      ) : task === checkReplies ? (
        <>
          <Field label="Published post">
            <select
              value={p.id}
              onChange={(e) => setSelected(Number(e.target.value))}
            >
              {published.map((x) => (
                <option value={x.id} key={x.id}>
                  {s.accounts[x.a].p} · {s.accounts[x.a].h} · {x.name}
                </option>
              ))}
            </select>
          </Field>
          <ImportReplies
            key={p.id}
            s={s}
            p={p}
            open={open}
            manualDraft={drafts[p.id]}
            rememberDraft={(draft) => setDrafts({ ...drafts, [p.id]: draft })}
            {...props}
          />
        </>
      ) : (
        <>
          <h3>
            {best.count
              ? "Answer a reader question"
              : "Build on your last post"}
          </h3>
          <p>
            “{best.post.name}”{" "}
            {best.count
              ? "has " +
                best.count +
                " imported " +
                (best.count === 1 ? "reply" : "replies") +
                ". Try a public follow-up without identifying the reader."
              : "has no imported replies yet. Try a concrete example and invite questions."}
          </p>
          <B cls="line" onClick={() => visit(best.count ? "Inbox" : "Results")}>
            See evidence
          </B>
          <B
            cls="primary"
            onClick={() =>
              edit({
                ...post(
                  Date.now(),
                  "Follow-up · " + best.post.name,
                  best.post.a,
                  4,
                  "10:00",
                  "Draft",
                  4,
                  "",
                  best.post.link,
                ),
                source: "Follow-up · " + best.post.name,
              })
            }
          >
            Prepare draft
          </B>
          <Task p={best.post} open={open} {...props} />
        </>
      )}
    </>
  );
}
