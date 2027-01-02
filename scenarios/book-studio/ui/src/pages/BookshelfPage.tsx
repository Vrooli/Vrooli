import { useParams } from "react-router-dom";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { BookDetail } from "../features/bookshelf/BookDetail";
import { Bookshelf } from "../features/bookshelf/Bookshelf";
import { BookshelfIndex } from "../features/bookshelf/BookshelfIndex";
import { useTranslation } from "../i18n";
import { StudioFrame } from "../layout/StudioFrame";

/** Finished books. The shelf is its own list, so a phone opens straight onto it. */
export function BookshelfPage() {
  const { t } = useTranslation();
  const { key } = useParams();
  return (
    <div data-testid={selectors.pages.bookshelf} className="studio-route">
      <StudioFrame section="bookshelf" listLabel={t(strings.shelf.indexLabel)} hasDetail={Boolean(key)} phoneRoot="main" list={<BookshelfIndex selectedKey={key} />}>
        {key ? <BookDetail bookKey={key} /> : <Bookshelf />}
      </StudioFrame>
    </div>
  );
}
