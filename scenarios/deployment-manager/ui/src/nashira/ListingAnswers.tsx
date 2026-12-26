import type { Shop } from "./shops";
import { questionDeadline } from "./questionDeadline";
import { Copy } from "lucide-react";
import type { Draft, ContactReview } from "./listingTypes";
function ContactNotes({
  review,
  shops,
}: {
  review: ContactReview;
  shops: Shop[];
}) {
  if (review.contacts_error)
    return (
      <p role="status">
        Couldn’t read the shopper’s network log. Check the app before answering.
      </p>
    );
  if (!review.contacts?.length)
    return (
      <p className="mut">
        No recent network log is available to check these answers.
      </p>
    );
  return (
    <details className="contact-notes">
      <summary>Addresses seen during the walk</summary>
      <p>
        Use these to check who receives data. An address alone cannot tell you
        what was sent. Only your answers go to the listing.
      </p>
      {review.contacts.map((c) => (
        <section key={JSON.stringify([c.shop, c.platform])}>
          <b>
            {shops.find((s) => s.id === c.shop)?.name ?? c.shop} · {c.version}
          </b>
          <small>
            {c.platform} · {new Date(c.checked).toLocaleString()}
          </small>
          {c.destinations_incomplete && (
            <p role="status">
              Some addresses couldn’t be verified. Check the app before answering.
            </p>
          )}
          {c.app_hosts?.length ? (
            <>
              <strong>Contacted by the app</strong>
              <ul>
                {c.app_hosts.map((h) => (
                  <li key={h}>{h}</li>
                ))}
              </ul>
            </>
          ) : (
            <p>No addresses could be attributed to the app.</p>
          )}
          {c.other_hosts?.length ? (
            <>
              <strong>Other device traffic</strong>
              <ul>
                {c.other_hosts.map((h) => (
                  <li key={h}>{h}</li>
                ))}
              </ul>
              <small>This may include the browser, checkout or updater.</small>
            </>
          ) : null}
          <details>
            <summary>Downloaded file</summary>
            <code>{c.digest}</code>
          </details>
        </section>
      ))}
    </details>
  );
}

export function Answers({
  saved,
  review,
  draft: d,
  edit,
  notify,
  shops,
}: {
  draft: Draft;
  saved: Draft;
  edit: (p: Partial<Draft>) => void;
  review: ContactReview;
  notify: (text: string) => void;
  shops: Shop[];
}) {
  const questions: Record<string, string> = {
    collect: "What information does the app collect?",
    sharing: "Who receives it?",
    deletion: "How do people delete their account?",
    age: "Who is the app for?",
    ai: "Does the app use AI?",
    conditions: "What terms apply to this app?",
    support: "How can someone get help?",
  };
  for (const shop of shops) Object.assign(questions, shop.questions);
  // Keep the order fixed while editing. Only a successful save retires
  // the notice, even when the last blank answer has just been filled.
  const changes = shops
    .flatMap((shop) =>
      (shop.changes ?? []).map((c) => ({
        ...c,
        name: shop.name,
        keys: Object.keys(c.questions).filter(
          (key) => !saved.facts?.[key]?.value.trim(),
        ),
      })),
    )
    .filter((c) => c.keys.length)
    .sort((a, b) => a.due.localeCompare(b.due));
  const priority = new Set(changes.flatMap((c) => c.keys));
  const ordered = [
    ...priority,
    ...Object.keys(questions).filter((k) => !priority.has(k)),
  ];

  const pages = ["help", "privacy", "terms", "leaving"] as const;
  async function copy(pairs: [string, string][]) {
    const text = pairs
      .map(
        ([key, question]) =>
          question + "\n" + (d.facts[key]?.value.trim() ?? ""),
      )
      .join("\n\n");
    try {
      await navigator.clipboard.writeText(text);
      notify("Copied answers");
    } catch {
      notify("Could not copy the answers. Select the text above.");
    }
  }
  return (
    <>
      <p className="mut wd">
        Written once, for every store. Your name goes under them, so read them.
      </p>
      {changes.map((c) => {
        const pending = c.keys.filter(
          (k) => !d.facts?.[k]?.value.trim(),
        ).length;
        return (
          <div className="leak calm store-notice" key={c.shop + c.source}>
            <div>
              <b>
                {c.name} ·{" "}
                {pending
                  ? String(pending) +
                    (pending === 1 ? " new question" : " new questions")
                  : "Ready to save"}{" "}
                · {questionDeadline(c.due)}
              </b>
              <small>
                Save your answers here, then submit them to the store.
              </small>
              <small>
                <a href={c.source} target="_blank" rel="noreferrer">
                  Read the store notice
                </a>
              </small>
            </div>
          </div>
        );
      })}
      <ContactNotes review={review} shops={shops} />
      <div className="qa">
        {ordered.map((key) => (
          <div key={key}>
            <span>{questions[key]}</span>
            <textarea
              rows={1}
              aria-label={questions[key]}
              value={d.facts?.[key]?.value ?? ""}
              onChange={(e) =>
                edit({
                  facts: {
                    ...d.facts,
                    [key]: { source: "operator", value: e.target.value },
                  },
                })
              }
            />
            <small>
              {d.facts?.[key]?.value.trim()
                ? d.facts[key]?.value === saved.facts?.[key]?.value
                  ? "Your answer"
                  : "Unsaved answer"
                : "Not checked yet"}
            </small>
          </div>
        ))}
      </div>
      <h2 className="gh2">Stores that want them typed in</h2>
      <div className="rows gh3">
        {shops
          .filter((s) => s.questions && Object.keys(s.questions).length)
          .map((s) => {
            const pairs = Object.entries(s.questions ?? {});
            const filled = pairs.filter(([key]) =>
              d.facts?.[key]?.value.trim(),
            );
            return (
              <div className="arow" key={s.id}>
                <span>
                  <b>{s.name}</b>
                  <small>
                    {filled.length === pairs.length
                      ? "Review these answers before submitting"
                      : String(filled.length) +
                        " of " +
                        String(pairs.length) +
                        " answered"}
                  </small>
                </span>
                <button
                  className="b"
                  disabled={!filled.length}
                  aria-label={"Copy answered questions for " + s.name}
                  onClick={() => copy(filled)}
                >
                  <Copy size={18} />
                  {filled.length && filled.length < pairs.length
                    ? "Copy answered"
                    : "Copy"}
                </button>
              </div>
            );
          })}
      </div>
      <h2>Public pages</h2>
      {pages.map((key) => (
        <label key={key} className="field">
          <span>
            {
              {
                help: "Help",
                privacy: "Privacy",
                terms: "Terms",
                leaving: "Leaving",
              }[key]
            }
          </span>
          <input
            type="url"
            placeholder="https://"
            value={d[key]}
            onChange={(e) => edit({ [key]: e.target.value })}
          />
        </label>
      ))}
    </>
  );
}
