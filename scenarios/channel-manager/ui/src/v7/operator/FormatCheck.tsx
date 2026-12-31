import { useState } from "react";
import { request } from "../request";
import { describe, display, input, isPreview, path, type Platform } from "./ledger";
import { Commit } from "./Commit";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";

export function FormatCheck({ platform }: { platform: Platform }) {
  const [result, setResult] = useState("");
  const [busy, setBusy] = useState(false);
  return (
    <details>
      <summary>{i18n.t(strings.operations.checkAPostAgainstPlatformRules)}</summary>
      <Commit
        label={i18n.t(strings.operations.checkPost)}
        submit={async (d) => {
          const type = platform.post_types?.find((t) => t.id === input(d, "type"));
          if (busy || !type) return;
          setBusy(true);
          setResult("");
          try {
            const response: unknown = await request(path + "/releases/preview", {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({
                platform_id: platform.id,
                caption: input(d, "caption"),
                post_type: type.id,
                format_kind: type.format_kind,
                media_width: Number(d.get("width")),
                media_height: Number(d.get("height")),
                disclosure_visible: d.has("visible"),
                disclosure_in_visible_region: d.has("visible"),
                first_comment: input(d, "comment"),
              }),
            });
            if (!isPreview(response)) throw new Error(i18n.t(strings.operations.unableToReachChannelManager));
            setResult(
              [
                response.ReleaseAllowed
                  ? i18n.t(strings.operations.formatChecksPassed)
                  : response.BlockingErrors.join(" · "),
                response.CaptionTruncated ? i18n.t(strings.operations.captionShortened) : "",
                response.Caption,
                response.MediaPresentation,
              ]
                .filter(Boolean)
                .join(" · "),
            );
          } catch (e) {
            setResult(describe(e));
          } finally {
            setBusy(false);
          }
        }}
      >
        <label>
          {" "}
          {i18n.t(strings.operations.postType)}{" "}
          <select name="type">
            {platform.post_types?.map((t) => (
              <option key={t.id} value={t.id}>
                {display(t.id)}
              </option>
            ))}
          </select>
        </label>
        <label>
          {" "}
          {i18n.t(strings.operations.caption)} <textarea name="caption" required />
        </label>
        <label>
          {" "}
          {i18n.t(strings.operations.firstComment)} <input name="comment" />
        </label>
        <div className="op-grid">
          <label>
            {" "}
            {i18n.t(strings.operations.widthInPixels)} <input type="number" name="width" min="0" />
          </label>
          <label>
            {" "}
            {i18n.t(strings.operations.heightInPixels)} <input type="number" name="height" min="0" />
          </label>
        </div>
        <label className="op-check">
          <input name="visible" type="checkbox" />{" "}
          {i18n.t(strings.operations.disclosureIsVisibleOnThePost)}{" "}
        </label>
      </Commit>
      <p role="status">{busy ? i18n.t(strings.operations.checking) : result}</p>
    </details>
  );
}
