import { useState } from "react";
import { Star } from "lucide-react";
import { photoLibraryClient as library, type PhotoAssetReview } from "../api/photoLibrary";
import { PHOTO_CATEGORIES } from "../api/photoLibraryDecoders";
import { IconButton, Problem } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { useWords } from "../app/words";
import { useChange, useLibraryData } from "./data";

export function Review({ asset }: { asset: string }) {
  const { libraryId: id } = useWorkspace();
  const [open, setOpen] = useState(false);
  const w = useWords();
  const categories = useLibraryData("categories/" + asset, (k) => library.getCategoryOverride(k, asset), open);
  const review = useLibraryData("review/" + asset, (k) => library.getAssetReview(k, asset), open);
  const override = categories.data?.override;
  const change = useChange();
  const [pending, setPending] = useState(false);
  const run = async (operation: () => Promise<unknown>) => {
    setPending(true);
    await change(operation);
    setPending(false);
  };
  const update = (patch: Partial<Pick<PhotoAssetReview, "note" | "rating" | "review_state">>) => {
    void run(async () => {
      const { note, rating, review_state, favorite } = await library.getAssetReview(id, asset);
      return library.saveAssetReview(id, asset, { note, rating, review_state, favorite, ...patch });
    });
  };
  return (
    <details className="tz-review" onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary>{w("Notes, rating and categories")}</summary>
      {review.error || categories.error ? <Problem error={review.error || categories.error} /> : null}
      {review.data && (
        <fieldset disabled={pending}>
          <label>
            {w("Note")}
            <textarea
              key={review.data.note}
              rows={3}
              defaultValue={review.data.note}
              onBlur={(e) => {
                if (e.target.value !== review.data.note) update({ note: e.target.value });
              }}
            />
          </label>
          <div className="chips">
            {[1, 2, 3, 4, 5].map((star) => (
              <IconButton
                key={star}
                aria-pressed={star <= (review.data.rating || 0)}
                label={w("Rating") + " " + String(star)}
                onClick={() => update({ rating: review.data.rating === star ? 0 : star })}
              >
                <Star size={18} />
              </IconButton>
            ))}
          </div>
          <label>
            {w("Review")}
            <select
              value={review.data.review_state}
              onChange={(e) => {
                const state = e.target.value;
                if (state === "keep" || state === "unreviewed" || state === "reject")
                  update({ review_state: state });
              }}
            >
              <option value="unreviewed">{w("Not reviewed")}</option>
              <option value="keep">{w("Keep")}</option>
              <option value="reject">{w("Reject")}</option>
            </select>
          </label>
          <h3>{w("Categories")}</h3>
          {override && (
            <div className="chips">
              {PHOTO_CATEGORIES.map((c) => {
                const active = override.categories.includes(c);
                const next = active ? override.categories.filter((k) => k !== c) : [...override.categories, c];
                return (
                  <button
                    className="chip"
                    key={c}
                    aria-pressed={active}
                    onClick={() => void run(() => library.setCategoryOverride(id, asset, next))}
                  >
                    {w(c)}
                  </button>
                );
              })}
            </div>
          )}
          {override?.override_set && (
            <button className="line" onClick={() => void run(() => library.clearCategoryOverride(id, asset))}>
              {w("Use automatic categories")}
            </button>
          )}
        </fieldset>
      )}
    </details>
  );
}
