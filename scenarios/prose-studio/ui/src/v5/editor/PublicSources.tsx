import { publicInput } from "./publicInput";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import type { Run } from "../../api/studio";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { desk } from "../desk";
import { SourceText } from "./Sources";

type Evidence = NonNullable<Run["evidence"]>;

export function PublicSources({
  value,
  change,
}: {
  value: string;
  change: (text: string) => void;
}) {
  const { t } = useTranslation();
  const label = strings.studioEditor;
  const [input, setInput] = useState("");
  const lookup = useMutation({
    mutationFn: (entry: string) =>
      desk<Evidence>("/sources", "POST", publicInput(entry)),
    retry: false,
  });
  return (
    <details>
      <summary>{t(label.findPublicSources)}</summary>
      <p className="quiet">{t(label.publicBoundary)}</p>
      <label>
        {t(label.publicInput)}
        <textarea
          rows={3}
          disabled={lookup.isPending}
          value={input}
          onChange={(e) => {
            lookup.reset();
            setInput(e.target.value);
          }}
        />
      </label>
      <button
        type="button"
        className="outline"
        disabled={!input.trim() || lookup.isPending}
        aria-busy={lookup.isPending}
        onClick={() => lookup.mutate(input)}
      >
        {t(label.lookup)}
      </button>
      {lookup.error && <p role="alert">{lookup.error.message}</p>}
      {lookup.data?.citations?.map((c, i) => {
        const note = [
          c.title,
          c.url,
          c.retrievedAt,
          c.receiptId,
          c.passageId,
          c.truncated ? t(label.partialExcerpt) : "",
          c.excerpt,
        ]
          .filter(Boolean)
          .join("\n");
        const refs = [...value.matchAll(/^[ \t]*\[(\d+)\][ \t]/gm)];
        const next = refs.length + 1;
        const prefix = c.excerpt ? note.slice(0, -c.excerpt.length) : "";
        const attached =
          value.includes(note) ||
          refs.some((m) =>
            value.includes(
              prefix + "[" + (m[1] ?? "") + "] " + (c.excerpt ?? ""),
            ),
          );
        const numbered =
          c.excerpt &&
          next <= 64 &&
          refs.every((m, j) => m[1] === String(j + 1))
            ? prefix + "[" + String(next) + "] " + c.excerpt
            : note;
        return (
          <div className="edSource" key={i}>
            <SourceText text={note} />
            <button
              type="button"
              className="outline"
              disabled={attached || !c.excerpt}
              onClick={() =>
                change([value, numbered].filter(Boolean).join("\n\n"))
              }
            >
              {t(attached ? label.attached : label.attachExcerpt)}
            </button>
          </div>
        );
      })}
      {lookup.data?.gaps?.map((gap, i) => (
        <p key={i}>{gap}</p>
      ))}
    </details>
  );
}
