import { useState } from "react";
import {
  ArrowRight,
  ChevronLeft,
  ChevronRight,
  Copy,
  ExternalLink,
} from "lucide-react";
import {
  B,
  Blank,
  Field,
  Hint,
  LocalForm,
  Net,
  Tabs,
  Thumb,
  date,
  fmt,
} from "./shared";
import { isPermalink, receiptKey, cleanDestination } from "./links";
import { sortNew } from "./profilePosts";

function CopyPublicLink({ url }) {
  const [copied, copy] = useState(false);
  return (
    <B
      cls="line"
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(url);
          copy(true);
        } catch {
          copy("blocked");
        }
      }}
    >
      <Copy />
      {copied === "blocked"
        ? "Select the address above"
        : copied
          ? "Copied"
          : "Copy public link"}
    </B>
  );
}
export function PublicView({ s, i, postId, detail, open }) {
  const a = s.accounts[i],
    pub = s.posts
      .filter((x) => x.a === i && x.st === "Published")
      .sort(sortNew),
    p = pub.find((x) => x.id === postId);
  const url = p
    ? isPermalink(p.receipt, a)
      ? p.receipt
      : ""
    : a.url?.startsWith("https://")
      ? cleanDestination(a.url)
      : "";
  return (
    <>
      <div className="row">
        <Net p={a.p} />
        <strong>{a.h}</strong>
        <small className="end">{a.p} · Published only</small>
      </div>
      {p ? (
        <>
          <Thumb {...p} big />
          <p>{p.copy}</p>
          <small>
            {fmt(p.d)} ·{" "}
            {p.external ? "Posted directly on " + a.p : "Published manually"}
          </small>
        </>
      ) : (
        <>
          <div className={"publicGrid " + (a.p === "Instagram" ? "" : "other")}>
            {pub.map((x) => (
              <button
                key={x.id}
                onClick={() => open("public", i, x.id)}
                aria-label={x.name}
              >
                <Thumb {...x} />
                {(a.p !== "Instagram" || x.art === 4) && <b>{x.name}</b>}
              </button>
            ))}
          </div>
          {!pub.length && <Blank>No known public posts</Blank>}
        </>
      )}
      {url ? (
        <>
          <a
            className="url"
            href={url}
            rel="noopener noreferrer"
            target="_blank"
          >
            {url} <ExternalLink />
          </a>
          <CopyPublicLink key={url} url={url} />
        </>
      ) : (
        <small>
          No public address recorded. Scheduled posts and private notes stay
          hidden.
        </small>
      )}
      {p && (
        <B cls="line" onClick={() => detail(p)}>
          Post details
          <ArrowRight />
        </B>
      )}
    </>
  );
}

export function BringIn({ s, all = s, i, patch, done, detail }) {
  const account = s.accounts[i];
  const [url, setUrl] = useState("");
  const [copy, setCopy] = useState("");
  const [posted, setPosted] = useState("");
  const [media, setMedia] = useState("");
  const [alt, setAlt] = useState("");
  const [error, setError] = useState("");
  const [checked, setChecked] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  const key = receiptKey(url);
  const matchesReceipt = (item) =>
    item.receipt && key && receiptKey(item.receipt) === key;
  const found = s.posts.find(matchesReceipt);
  const usedByReply = all.msgs.some(matchesReceipt);
  const foreign = !found && all.posts.find(matchesReceipt);
  if (account.mode !== "Ready")
    return (
      <Hint warn>
        Finish account setup or resume the account before importing a post.
      </Hint>
    );
  function submit() {
    if (found) return detail(found);
    if (foreign)
      return setError(
        "This link is already saved in " +
          foreign.campaign +
          ". Switch campaigns to view the post.",
      );
    if (usedByReply)
      return setError("This link is already recorded for a reply.");
    if (!isPermalink(url, account))
      return setError(
        "Use the complete public HTTPS address of this " + account.p + " post.",
      );
    if (!checked) {
      setChecked(true);
      setError("");
      return;
    }
    if (!copy.trim())
      return setError("Add the caption or a short description.");
    if (!posted || posted > date)
      return setError("Choose a publication date up to today.");
    if (
      media.trim() &&
      (!/^https:\/\//.test(media.trim()) ||
        !cleanDestination(media) ||
        !alt.trim())
    )
      return setError(
        "Add a secure image link and a description, or remove the image link.",
      );
    if (!confirmed)
      return setError("Confirm that this post belongs to " + account.h + ".");
    const record = {
      id: Date.now(),
      name: Array.from(copy.trim()).slice(0, 40).join(""),
      a: i,
      d: posted,
      t: "",
      st: "Published",
      art: media.trim() ? 1 : 4,
      copy: copy.trim(),
      link: "",
      external: true,
      receipt: url.trim(),
      source: "Manual import",
      rev: 1,
      approx: true,
      ...(media.trim() ? { mediaURL: media.trim(), alt: alt.trim() } : {}),
      ...(account.p === "Instagram" &&
      new URL(url).pathname.startsWith("/reel/")
        ? { format: "Reel" }
        : {}),
    };
    patch(
      { posts: [...s.posts, record] },
      "Imported published post",
      account.p + " · " + account.h,
    );
    done("Added to " + account.p + " · No new publication");
  }
  return (
    <LocalForm
      className="manualImport"
      onSubmit={submit}
      onChange={() => setError("")}
      data-unsaved={url || copy ? "" : undefined}
    >
      <div className="origin">
        <Net p={account.p} />
        <div>
          <b>{account.h}</b>
          <small>Already live on {account.p}</small>
        </div>
      </div>
      {!checked ? (
        <>
          <Field
            label="Public post link"
            required
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            placeholder="https://…"
          />
          <small>
            We check the address format and look for duplicates. You’ll confirm
            the author and caption.
          </small>
          {found ? (
            <B cls="line" onClick={() => detail(found)}>
              Already saved · View post <ChevronRight />
            </B>
          ) : (
            <B cls="primary" type="submit">
              Check link
              <ArrowRight />
            </B>
          )}
        </>
      ) : (
        <>
          <B
            cls="link"
            onClick={() => {
              setChecked(false);
              setConfirmed(false);
              setError("");
            }}
          >
            <ChevronLeft />
            Change link
          </B>
          <a
            href={url}
            rel="noopener noreferrer"
            target="_blank"
            className="url"
          >
            {url} <ExternalLink />
          </a>
          <Field label="What did you publish?">
            <textarea
              required
              value={copy}
              onChange={(e) => setCopy(e.target.value)}
              placeholder="Paste the original caption or a short description"
            />
          </Field>
          <Field
            label="Posted on"
            type="date"
            required
            max={date}
            value={posted}
            onChange={(e) => setPosted(e.target.value)}
          />
          <Field
            label="Public cover image (optional)"
            value={media}
            type="url"
            placeholder="https://…"
            onChange={(e) => setMedia(e.target.value)}
          />
          {media.trim() && (
            <Field
              label="Describe the cover"
              required
              value={alt}
              onChange={(e) => setAlt(e.target.value)}
            />
          )}
          <label className="row">
            <input
              type="checkbox"
              checked={confirmed}
              onChange={(e) => setConfirmed(e.target.checked)}
            />
            I checked this post belongs to {account.h} on {account.p}.
          </label>
          <small>
            This saves a record only. You can add measurements later.
          </small>
          <B cls="primary" type="submit">
            Add to profile
          </B>
        </>
      )}
      {error && <span role="alert">{error}</span>}
    </LocalForm>
  );
}

export function Reading({ p, a, onSubmit }) {
  const [key, setMetric] = useState("Views"),
    [value, setValue] = useState(""),
    [source, setSource] = useState(""),
    [err, setError] = useState("");
  return (
    <LocalForm
      onSubmit={() => {
        if (!value || !Number.isSafeInteger(Number(value)) || Number(value) < 0)
          return setError("Enter a whole number of zero or more.");
        if (!source.trim())
          return setError("Add a record you can check later.");
        onSubmit({ key, value: String(Number(value)), ref: source.trim() });
      }}
      data-unsaved={value || source ? "" : undefined}
    >
      <div className="origin">
        <Net p={a.p} />
        <div>
          <b>{p.name}</b>
          <small>
            {a.h} · {a.p}
          </small>
        </div>
      </div>
      <h2>What did you measure?</h2>
      <div className="readingMetric">
        <Tabs
          items={["Views", "Comments", "Link clicks"]}
          v={key}
          set={(k) => {
            setMetric(k);
            setValue("");
          }}
        />
      </div>
      <Field
        label={"Total " + key.toLowerCase()}
        required
        min="0"
        max="9007199254740991"
        step="1"
        type="number"
        value={value}
        onChange={(e) => setValue(e.target.value)}
      />
      <Field
        label="Where did you see it?"
        required
        value={source}
        onChange={(e) => {
          setSource(e.target.value);
          setError("");
        }}
        placeholder="Report name or screenshot reference"
      />

      {err && <span role="alert">{err}</span>}
      <Hint>
        Manual readings appear separately in Results. Reusing the same source
        and metric updates the previous reading.
      </Hint>
      <B cls="primary" type="submit">
        Record reading
        <ArrowRight />
      </B>
    </LocalForm>
  );
}
