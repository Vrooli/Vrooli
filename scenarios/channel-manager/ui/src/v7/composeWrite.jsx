import { useId } from "react";
import {
  B,
  Field,
  Thumb,
  Net,
  PenLine,
  Image,
  Video,
  FileText,
  FileCheck2,
  Sparkles,
  ChevronsUpDown,
} from "./shared";

function CampaignMedia({ posts, post, videoOnly, change }) {
  const recent = new Map();
  for (const item of [...posts].reverse()) {
    const key = item.released || item.mediaURL;
    if (
      !key ||
      item.id === post.id ||
      item.external ||
      (videoOnly && item.art !== 2)
    )
      continue;
    if (!recent.has(key)) recent.set(key, item);
    if (recent.size === 6) break;
  }
  if (!recent.size) return null;

  function reuse({ art, mediaURL, released, alt, disclosure }) {
    change({
      art,
      mediaURL,
      released,
      alt,
      disclosure,
      format: art === 2 ? "Video" : "Post",
      copy:
        disclosure && !post.copy.includes(disclosure)
          ? [post.copy, disclosure].filter(Boolean).join("\n\n")
          : post.copy,
    });
  }
  return (
    <div role="group" aria-label="Recent campaign media">
      <small>Recent campaign media</small>
      <div className="cf-quick">
        {[...recent.values()].map((item) => (
          <button
            key={item.id}
            title={item.alt || item.name}
            aria-label={"Reuse media from " + item.name}
            onClick={() => reuse(item)}
          >
            <Thumb {...item} />
          </button>
        ))}
      </div>
    </div>
  );
}

export function WriteStep({
  s,
  p,
  tip,
  title,
  change,
  bind,
  launch,
  changeChannel,
  heading,
}) {
  const captionId = useId();
  const a = s.accounts[p.a];
  const platform = a.p;
  const ig = platform === "Instagram",
    video = platform === "YouTube",
    tweet = platform === "X";
  const length = p.copy.length + (tweet && p.link ? 24 : 0);
  const starter = "What would you like to know about " + s.name + "?";
  function studioButton(name, Icon) {
    return (
      <B cls="link" onClick={() => launch(name)}>
        <Icon />
        {name}
      </B>
    );
  }

  return (
    <>
      <div className="cf-title">
        {heading}
        <B
          cls="line"
          onClick={changeChannel}
          aria-label={"Change channel, " + platform + " · " + a.h}
        >
          <Net p={platform} />
          <span>{a.h}</span>
          <ChevronsUpDown />
        </B>
      </div>
      <div className="cf-columns">
        <div className="cf-copy">
          <div className="cf-field">
            <label htmlFor={captionId}>Caption</label>
            <div className="cf-text">
              <textarea
                id={captionId}
                placeholder={"What should readers know about " + s.name + "?"}
                {...bind("copy")}
              />
              <div className="row">
                {studioButton("Prose Studio", PenLine)}
                <small
                  className={"end" + (tweet && length > 280 ? " cf-over" : "")}
                >
                  {tweet ? length + " / 280" : length + " characters"}
                </small>
              </div>
            </div>
            <div className="row cf-prompt">
              {!p.copy.trim() && (
                <B
                  cls="link"
                  onClick={() => {
                    change({ copy: starter });
                    document.getElementById(captionId)?.focus();
                  }}
                >
                  <Sparkles />
                  Try an opening
                </B>
              )}
              {studioButton("Content Desk", FileText)}
            </div>
          </div>
          <div className="cf-link">
            <Field
              label={ig ? "Link in bio" : "Destination link"}
              type="url"
              placeholder="https://"
              {...bind("link")}
            />
            {!p.link && s.url ? (
              <B cls="link" onClick={() => change({ link: s.url })}>
                Use campaign link
              </B>
            ) : (
              p.link && (
                <small>
                  {ig
                    ? "Set this link in your Instagram bio before posting."
                    : "Preview shows the link with campaign tracking."}
                </small>
              )
            )}
          </div>
          <div className="cf-name">
            <Field label="Post title">
              <textarea
                aria-label="Post title"
                rows={1}
                {...bind("name")}
                placeholder={title || "Use the first line of your caption"}
              />
            </Field>
            <small>Private title. Leave blank to use the caption.</small>
          </div>
        </div>
        <div className="cf-media">
          <div className="row">
            <b>{video ? "Video" : "Media"}</b>
            <small>{ig || video ? "Required" : "Optional"}</small>
            {p.art !== 4 && (
              <B
                cls="link end"
                onClick={() =>
                  change({
                    art: 4,
                    format: "Post",
                    mediaURL: "",
                    released: null,
                    alt: "",
                    disclosure: "",
                  })
                }
              >
                Remove
              </B>
            )}
          </div>
          {p.art !== 4 ? (
            <Thumb {...p} big />
          ) : (
            <button className="cf-add" onClick={() => launch("Media link")}>
              {video ? <Video /> : <Image />}Add {video ? "video" : "media"}{" "}
              from a link
            </button>
          )}
          {p.art === 4 && (
            <CampaignMedia
              posts={s.posts}
              post={p}
              videoOnly={video}
              change={change}
            />
          )}
          <div className="row cf-studios">
            {!video && studioButton("Graphics Studio", Image)}
            {studioButton("Video Studio", Video)}
            {studioButton("Asset Studio", FileCheck2)}
          </div>
          {p.art !== 4 && (
            <Field label="Media description">
              <textarea
                aria-label="Media description"
                rows={2}
                {...bind("alt")}
              />
            </Field>
          )}
          {p.disclosure && !p.copy.includes(p.disclosure) && (
            <B
              cls="link"
              onClick={() =>
                change({
                  copy: [p.copy, p.disclosure].filter(Boolean).join("\n\n"),
                })
              }
            >
              Include “{p.disclosure}”
            </B>
          )}
          {p.source && <small>{p.source}</small>}
          {(ig || video) && p.art === 4 && (
            <small>
              {ig ? "Add an image or video to post on Instagram." : tip}
            </small>
          )}
        </div>
      </div>
    </>
  );
}
