import React, { useEffect, useState } from "react";
import { ArrowRight, Copy, ExternalLink } from "lucide-react";
import { B, Blank, Field, Hint, Tabs } from "./shared";
import { integration } from "./connections";
import { request } from "./request";
import { Attachment, validMediaURL } from "./attachment";

export function StudioLink({ name, draftId, media }) {
  const [studio, setStudio] = useState(null);
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    let active = true;
    setStudio(null);
    integration(name)
      .then((result) => {
        if (!active) return;
        const url = new URL(result.url);
        if (
          url.username ||
          url.password ||
          !["http:", "https:"].includes(url.protocol)
        ) {
          setStudio({ ready: false });
          return;
        }
        if (media) {
          url.pathname = url.pathname.replace(/\/$/, "") + "/api/v1/assets/" + encodeURIComponent(media.assetId) + "/content";
          url.search = new URLSearchParams({release_version: media.releaseVersion, content_sha256: media.contentSha256}).toString();
          url.hash = "";
        }
        if (draftId) {
          url.pathname = url.pathname.replace(/\/$/, "") + "/content";
          url.search = new URLSearchParams({ draft: draftId }).toString();
          url.hash = "";
        }
        setStudio({ ready: result.ready === true, url: url.href });
      })
      .catch(() => {
        if (active) setStudio({ ready: false });
      });
    return () => {
      active = false;
    };
  }, [name, retry, draftId, media]);
  if (!studio) return <small role="status">Finding {name}…</small>;
  if (!studio.ready)
    return (
      <div>
        <small>{name} has no available workspace link.</small>
        <B cls="link" onClick={() => setRetry(retry + 1)}>
          Check again
        </B>
      </div>
    );
  return (
    <a
      className="btn line"
      href={studio.url}
      target="_blank"
      rel="noopener noreferrer"
    >
      {media ? "Open exact file in Asset Studio" : "Open " + name} <ExternalLink />
    </a>
  );
}

function CreativeHandoff({ name, post, apply, enabled, platform }) {
  const prose = name === "Prose Studio";
  const direct = name === "Media link";
  const [type, setType] = useState(platform === "YouTube" ? "Video" : "Image");
  const video = direct ? type === "Video" : name === "Video Studio";
  const [value, setValue] = useState(prose ? post.copy : "");
  const [message, setMessage] = useState("");
  const [preview, setPreview] = useState("");
  async function copy() {
    try {
      await navigator.clipboard.writeText(post.copy);
      setMessage("Caption copied. Paste it in " + name + ".");
    } catch {
      setMessage("Select and copy the caption manually.");
    }
  }
  return (
    <>
      {enabled && (
        <>
          <p>
            Take your caption to {name}. Return here to paste{" "}
            {prose ? "the revision" : "a public link to the exported file"}.
          </p>
          <div className="row cf-studios">
            {post.copy && (
              <B cls="line" onClick={copy}>
                <Copy />
                Copy caption
              </B>
            )}
            <StudioLink name={name} />
          </div>
          {message && <small role="status">{message}</small>}
        </>
      )}
      {prose ? (
        <>
          <Field label="Revised caption">
            <textarea
              rows={6}
              value={value}
              onChange={(e) => setValue(e.target.value)}
            />
          </Field>
          <B
            cls="primary"
            disabled={!value.trim() || value === post.copy}
            onClick={() => apply({ copy: value, source: "Pasted caption" })}
          >
            Use caption <ArrowRight />
          </B>
        </>
      ) : (
        <>
          {direct && platform !== "YouTube" && (
            <Tabs
              items={["Image", "Video"]}
              v={type}
              set={(value) => {
                setPreview("");
                setType(value);
              }}
            />
          )}
          <Field
            label={video ? "Video URL" : "Image URL"}
            type="url"
            placeholder="https://"
            value={value}
            onChange={(e) => {
              setValue(e.target.value.trim());
              setPreview("");
            }}
          />
          <small>
            Use a direct HTTPS link without credentials. Your browser will
            contact the host to preview it. Keep the original file for manual
            posting.
          </small>
          {value && !validMediaURL(value) && (
            <Hint warn>Enter a complete HTTPS address.</Hint>
          )}
          {preview && <Attachment big mediaURL={preview} art={video ? 2 : 1} />}
          <div className="row cf-studios">
            <B
              cls="line"
              disabled={!validMediaURL(value)}
              onClick={() => setPreview(value)}
            >
              Preview file
            </B>
            <B
              cls="primary"
              disabled={!validMediaURL(value)}
              onClick={() =>
                apply({
                  art: video ? 2 : 1,
                  format: video ? "Video" : "Post",
                  alt: "",
                  released: null,
                  mediaURL: value,
                  disclosure: "",
                })
              }
            >
              Attach {video ? "video" : "image"} <ArrowRight />
            </B>
          </div>
        </>
      )}
    </>
  );
}

function Library({ assets, post, apply }) {
  const [query, setQuery] = useState("");
  const [selection, setSelection] = useState({ query: "" });
  const [response, setResponse] = useState(null);
  const [error, setError] = useState("");
  function select(next) {
    setResponse(null);
    setError("");
    setSelection(next);
  }
  const endpoint = assets ? "/released-asset" : "/content-drafts";
  useEffect(() => {
    let active = true;
    const path = selection.id
      ? "?id=" + encodeURIComponent(selection.id)
      : assets
        ? "?q=" + encodeURIComponent(selection.query)
        : "";
    setResponse(null);
    setError("");
    request(endpoint + path)
      .then((data) => {
        if (!active) return;
        if (selection.id && assets) {
          if (data?.id !== selection.id || typeof data.mediaType !== "string")
            throw new Error(
              "Could not verify this release. Choose another or try again.",
            );
        } else if (!Array.isArray(data?.items)) {
          throw new Error("The library is unavailable. Try again.");
        } else if (selection.id) {
          const draft = data.items[0];
          if (
            draft?.id !== selection.id ||
            !draft.revision ||
            typeof draft.body !== "string"
          )
            throw new Error(
              "This saved revision is unavailable. Choose another draft.",
            );
        }
        setResponse(data);
      })
      .catch((err) => {
        if (active)
          setError(err?.message || "Check your connection and try again.");
      });
    return () => {
      active = false;
    };
  }, [endpoint, selection]);

  if (selection.id && response) {
    if (!assets) {
      const draft = response.items[0];
      return (
        <>
          <B cls="link" onClick={() => select({ query })}>
            Choose another draft
          </B>
          <small>
            {draft.id} · revision {draft.revision}
          </small>
          <p className="cf-excerpt">{draft.body}</p>
          <B
            cls="primary"
            disabled={!draft.body.trim()}
            onClick={() =>
              apply({
                copy: draft.body,
                source: "Content Desk · " + draft.id + " · " + draft.revision,
                draftId: draft.id,
                draftRevision: draft.revision,
              })
            }
          >
            Use this caption <ArrowRight />
          </B>
        </>
      );
    }
    const { id, alt, mediaType, ai, disclosure: notice } = response;
    const video = mediaType.startsWith("video/");
    const disclosure = notice || (ai ? "AI-generated" : "");
    if (!video && mediaType && !mediaType.startsWith("image/"))
      return (
        <Hint warn>
          Choose a released image or video.{" "}
          <B cls="link" onClick={() => select({ query })}>
            Back to releases
          </B>
        </Hint>
      );
    return (
      <>
        <B cls="link" onClick={() => select({ query })}>
          Choose another release
        </B>
        <p>{alt || "No description yet"}</p>
        <small>
          {id} · {mediaType || "Image"} · Reference only. Attach the original
          file when posting.
        </small>
        {disclosure && <Hint>The caption will include “{disclosure}”.</Hint>}
        <B
          cls="primary"
          onClick={() =>
            apply({
              art: video ? 2 : 1,
              format: video ? "Video" : "Post",
              released: id,
              mediaURL: "",
              alt,
              disclosure,
              copy:
                disclosure && !post.copy.includes(disclosure)
                  ? [post.copy, disclosure].filter(Boolean).join("\n\n")
                  : post.copy,
            })
          }
        >
          Attach release <ArrowRight />
        </B>
      </>
    );
  }
  const items = (response?.items || []).filter(
    (item) =>
      assets ||
      [item.id, item.body, item.channel]
        .join(" ")
        .toLowerCase()
        .includes(query.toLowerCase()),
  );
  return (
    <>
      <p>
        {assets
          ? "Find released media by description or enter a release ID."
          : "Choose a saved revision to replace the caption. This post gets its own review."}
      </p>
      <div className="row cf-studios">
        <Field
          label={assets ? "Description or release ID" : "Search drafts"}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              select({ query });
            }
          }}
        />
        {assets && (
          <>
            <B cls="line" onClick={() => select({ query })}>
              Search
            </B>
            <B
              cls="line"
              disabled={!query.trim()}
              onClick={() => select({ id: query.trim() })}
            >
              Verify ID
            </B>
          </>
        )}
      </div>
      {error ? (
        <div role="alert">
          <Hint warn>{error}</Hint>
          {selection.id && (
            <B cls="link" onClick={() => select({ query })}>
              Back to results
            </B>
          )}
          <B cls="link" onClick={() => select({ ...selection })}>
            Try again
          </B>
        </div>
      ) : !response ? (
        <small role="status">Loading…</small>
      ) : !items.length ? (
        <Blank>{assets ? "No releases found" : "No matching drafts"}</Blank>
      ) : (
        items.map((item) => (
          <button
            className="origin"
            key={item.id}
            onClick={() => select({ id: item.id })}
          >
            <div className="grow">
              <strong>{item.body || item.alt || "Untitled release"}</strong>
              <small>
                {[item.channel, item.id].filter(Boolean).join(" · ")}
              </small>
            </div>
            <ArrowRight />
          </button>
        ))
      )}
    </>
  );
}

export function Studio({ name, post, enabled, configure, apply, platform }) {
  if (name === "Media link")
    return (
      <CreativeHandoff
        name={name}
        post={post}
        apply={apply}
        enabled={false}
        platform={platform}
      />
    );
  const library = name === "Content Desk" || name === "Asset Studio";
  return (
    <>
      {!enabled && (
        <Hint warn>
          {name} is disabled.{" "}
          <B cls="link" onClick={configure}>
            Review integration
          </B>
        </Hint>
      )}
      {enabled &&
        (library ? (
          <Library assets={name === "Asset Studio"} post={post} apply={apply} />
        ) : (
          <CreativeHandoff
            name={name}
            post={post}
            apply={apply}
            enabled={enabled}
            platform={platform}
          />
        ))}
    </>
  );
}
