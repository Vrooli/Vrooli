import { Link } from "react-router-dom";

import { Skeleton } from "@vrooli/react-component-library/Skeleton/1";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useBooks, usePortfolioConfig } from "../../hooks/useStudioData";
import { useTranslation } from "../../i18n";
import { coverSrc, humanizeId, initialOf } from "../../lib/bookFormat";
import "../concepts/concepts.css";
import "./bookshelf.css";

/** The sidebar index for the bookshelf: every finished book by where it stands. */
export function BookshelfIndex({ selectedKey }: { selectedKey?: string }) {
  const { t } = useTranslation();
  const books = useBooks();
  const config = usePortfolioConfig();
  const rows = books.data?.books ?? [];
  const order = config.data?.lifecycle.map((item) => item.id) ?? [];
  const lifecycles = [...new Set([...order.filter((id) => rows.some((book) => book.lifecycle === id)), ...rows.map((book) => book.lifecycle)])];

  return (
    <div className="shelf-index" data-testid={selectors.shelf.index}>
      {books.isPending && <Skeleton className="concept-row-skeleton" label={t(strings.shelf.loading)} />}
      {books.isError && <p className="shelf-index-note" role="alert">{t(strings.shelf.loadError)}</p>}
      {books.isSuccess && rows.length === 0 && <p className="shelf-index-note">{t(strings.shelf.indexEmpty)}</p>}
      {lifecycles.map((lifecycle) => {
        const members = rows.filter((book) => book.lifecycle === lifecycle).sort((a, b) => a.title.localeCompare(b.title));
        const label = config.data?.lifecycle.find((item) => item.id === lifecycle)?.label ?? humanizeId(lifecycle);
        return (
          <section key={lifecycle} className="concept-group" aria-label={label}>
            <h2 className="concept-group-label">{label}<span className="studio-tab-count">{members.length}</span></h2>
            <ul className="concept-rows">
              {members.map((book) => {
                const src = coverSrc(book.cover);
                return (
                  <li key={book.key}>
                    <Link to={`/bookshelf/${book.key}`} className="concept-row" aria-current={book.key === selectedKey ? "page" : undefined}>
                      <span className="concept-row-cover">
                        {src ? <img className="cover-object" src={src} alt="" loading="lazy" decoding="async" /> : <span className="cover-blank" aria-hidden="true">{initialOf(book.title)}</span>}
                      </span>
                      <span className="concept-row-copy">
                        <span className="concept-row-title">{book.title}</span>
                        <span className="concept-row-meta">{[humanizeId(book.book_type ?? book.template_id), book.category].filter(Boolean).join(" · ")}</span>
                        <span className="concept-row-meta">{t(strings.shelf.indexListings, { count: book.listing_count })}</span>
                      </span>
                    </Link>
                  </li>
                );
              })}
            </ul>
          </section>
        );
      })}
    </div>
  );
}
