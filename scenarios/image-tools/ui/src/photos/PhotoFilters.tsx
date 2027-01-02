import { Heart } from "lucide-react";
import { Sheet } from "../app/controls";
import { useWords } from "../app/words";
import { orders, searchCriteria, galleryQuery } from "./search";

export function PhotoFilters({
  query,
  apply,
  close,
}: {
  query: URLSearchParams;
  apply: (filters: Record<string, string>) => void;
  close: () => void;
}) {
  const w = useWords();
  const current = searchCriteria(query);
  return (
    <Sheet title={w("Filter")} onClose={close}>
      <form
        className="tz-form tz-photo-filters"
        onSubmit={(e) => {
          e.preventDefault();
          const data = new FormData(e.currentTarget);
          const params = new URLSearchParams();
          data.forEach((value, key) => {
            if (typeof value === "string") params.set(key, value);
          });
          apply(galleryQuery(searchCriteria(params)));
        }}
      >
        <label>
          <input type="checkbox" name="favorite" value="true" defaultChecked={current.review_filters.favorite} />
          <Heart size={18} />
          {w("Favourites")}
        </label>
        <label>
          {w("Show")}
          <select name="media_kind" defaultValue={current.structural_filters.media_kind || ""}>
            <option value="">{w("Photos and videos")}</option>
            <option value="image">{w("Photos")}</option>
            <option value="video">{w("Videos")}</option>
          </select>
        </label>
        <label>
          {w("Minimum rating")}
          <select name="min_rating" defaultValue={current.review_filters.min_rating || ""}>
            <option value="">{w("Any rating")}</option>
            {[1, 2, 3, 4, 5].map((n) => (
              <option key={n} value={n}>
                {n} ★
              </option>
            ))}
          </select>
        </label>
        <label>
          {w("Year")}
          <input
            type="number"
            inputMode="numeric"
            name="year"
            min="1"
            max="9999"
            defaultValue={current.structural_filters.year}
          />
        </label>
        <label>
          {w("Sort by")}
          <select name="sort" defaultValue={current.sort}>
            {orders.map(([value, label]) => (
              <option key={value} value={value}>
                {w(label)}
              </option>
            ))}
          </select>
        </label>
        <div className="chips">
          <button className="solid">{w("Apply")}</button>
          <button type="button" className="line" onClick={() => apply({})}>
            {w("Clear filters")}
          </button>
        </div>
      </form>
    </Sheet>
  );
}
