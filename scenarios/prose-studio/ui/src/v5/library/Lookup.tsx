import { selectors } from "../../consts/selectors";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { desk } from "../desk";
import { piecePath } from "./shared";

type Match = {
  projectId: string;
  pieceId: string;
  title: string;
  kind: "title" | "passage" | "note" | "version";
  text: string;
  revisionId?: string;
};
export function Lookup() {
  const { t } = useTranslation();

  const [params, setParams] = useSearchParams();
  const q = params.get("q") || "";
  const history = params.get("search") === "history";
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    input.current?.focus();
  }, [history]);
  const search = useQuery({
    queryKey: ["desk", "search", q],
    queryFn: () =>
      desk<{ matches: Match[] | null }>(
        "/search?" + new URLSearchParams({ q, limit: "100" }).toString(),
      ),
    enabled: !!q.trim(),
  });
  const matches =
    search.data?.matches?.filter((m) => history || m.kind !== "version") ?? [];
  return (
    <section className="page">
      <Link to="/">{t(strings.studioShelf.library)}</Link>
      <Link
        className="outline"
        to={
          "/?" +
          new URLSearchParams({
            q,
            search: history ? "1" : "history",
          }).toString()
        }
      >
        {history
          ? t(strings.studioShelf.currentdrafts)
          : t(strings.studioShelf.searchversions)}
      </Link>
      <h1 data-testid={selectors.studio.lookup}>
        {history
          ? t(strings.studioShelf.writinghistory)
          : t(strings.studioShelf.findaline)}
      </h1>
      <label>
        {history
          ? t(strings.studioShelf.searchsavedversionsandcurrentdrafts)
          : t(strings.studioShelf.searchprojectspassagesandnotes)}
        <input
          type="search"
          ref={input}
          value={q}
          onChange={(e) =>
            setParams(
              { q: e.target.value, search: history ? "history" : "1" },
              { replace: true },
            )
          }
        />
      </label>
      {search.isError ? (
        <p role="alert">
          {search.error.message}{" "}
          <button onClick={() => void search.refetch()}>
            {t(strings.studioShelf.retry)}
          </button>
        </p>
      ) : (
        <p role="status">
          {!q.trim()
            ? t(strings.studioShelf.enterawordorphrase)
            : search.isPending
              ? t(strings.studioShelf.searching)
              : matches.length
                ? String(matches.length) + " matches"
                : t(strings.studioShelf.nomatchesTryashorterphrase)}
        </p>
      )}
      {matches.map((m, i) => (
        <Link
          key={[m.pieceId, m.kind, m.revisionId, i].join("-")}
          className="list"
          to={
            m.kind === "version" && m.revisionId
              ? piecePath(m.pieceId, "versions") +
                "?revision=" +
                encodeURIComponent(m.revisionId)
              : piecePath(m.pieceId) + (m.kind === "note" ? "?tab=Notes" : "")
          }
        >
          <div>
            <small>{m.kind}</small>
            <h3>{m.title}</h3>
            <p className="quiet">{m.text}</p>
          </div>
        </Link>
      ))}
    </section>
  );
}
