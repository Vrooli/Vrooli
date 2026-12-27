import { useId, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Star } from "lucide-react";
import { photoLibraryClient as library, type PhotoAssetReview } from "../api/photoLibrary";
import { PHOTO_CATEGORIES } from "../api/photoLibraryDecoders";
import { IconButton, Problem } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { useWords } from "../app/words";
import { useChange, useLibraryData } from "./data";
import "./review.css";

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
  const noteId = useId();
  const [draft, edit] = useState<string>();
  const [failed, remember] = useState<string>();
  const update = useMutation({
    scope: { id: "review/" + id + "/" + asset },
    mutationFn: (patch: Partial<Pick<PhotoAssetReview, "note" | "rating" | "review_state">>) =>
      change(() => library.updateReviews(id, [asset], patch)),
    onSuccess: (saved, patch) => {
      if (patch.note === undefined) return;
      remember(saved ? undefined : patch.note);
      if (saved) edit((current) => (current === patch.note ? undefined : current));
    },
  });
  return (
    <details className="tz-review" onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary>{w("Notes, rating and categories")}</summary>
      {(review.isLoading || categories.isLoading) && <p role="status">{w("Opening…")}</p>}
      {review.error || categories.error ? (
        <Problem
          error={review.error || categories.error}
          retry={() => {
            if (review.error) void review.refetch();
            if (categories.error) void categories.refetch();
          }}
        />
      ) : null}
      {review.data && (
        <fieldset disabled={pending}>
          <div className="tz-review-note">
            <label htmlFor={noteId}>{w("Note")}</label>
            <textarea
              id={noteId}
              rows={3}
              maxLength={2000}
              value={draft ?? review.data.note}
              onChange={(e) => edit(e.currentTarget.value)}
              onBlur={(e) => {
                if (e.target.value !== review.data.note) update.mutate({ note: e.target.value });
              }}
            />
          </div>
          {draft !== undefined && failed === draft && !update.isPending && (
            <div role="alert">
              {w("Your note has not been saved.")}
              <button className="line" type="button" onClick={() => update.mutate({ note: draft })}>
                {w("Try again")}
              </button>
            </div>
          )}
          <div className="chips">
            {[1, 2, 3, 4, 5].map((star) => (
              <IconButton
                key={star}
                aria-pressed={star <= (review.data.rating || 0)}
                label={w("Rating") + " " + String(star)}
                onClick={() => update.mutate({ rating: review.data.rating === star ? 0 : star })}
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
                  update.mutate({ review_state: state });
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
      {(pending || update.isPending) && <p role="status">{w("Saving…")}</p>}
    </details>
  );
}
