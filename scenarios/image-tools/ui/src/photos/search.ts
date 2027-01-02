import type { PhotoSavedSearch } from "../api/photoLibrary";

type Criteria = Pick<PhotoSavedSearch, "query" | "sort" | "subject_id" | "review_filters" | "structural_filters">;
export const orders = [
  ["capture_desc", "Newest first"],
  ["capture_asc", "Oldest first"],
  ["newest", "Recently added"],
  ["largest", "Largest file first"],
] as const;

// Only these controls can enter Photos via the URL. In particular a shared
// link cannot change the scope to Private or Trash or choose a page cursor.
export function searchCriteria(query: URLSearchParams): Criteria {
  const rating = Number(query.get("min_rating"));
  const year = Number(query.get("year"));
  const media = query.get("media_kind");
  const sort = orders.find(([value]) => value === query.get("sort"))?.[0] ?? "capture_desc";
  return {
    query: query.get("q") || "",
    sort,
    review_filters: {
      favorite: query.get("favorite") === "true" ? true : undefined,
      min_rating: Number.isInteger(rating) && rating >= 1 && rating <= 5 ? rating : undefined,
    },
    structural_filters: {
      media_kind: media === "video" || media === "image" ? media : undefined,
      year: Number.isInteger(year) && year > 0 && year < 10000 ? year : undefined,
    },
  };
}

// Covers and the album they open must use the same saved criteria, including
// a negative favourite filter and views made with the CLI.
export function galleryQuery(criteria: Criteria) {
  const query: Record<string, string> = {};
  if (criteria.query) query.q = criteria.query;
  if (criteria.sort !== "capture_desc") query.sort = criteria.sort;
  const review = criteria.review_filters;
  const dimensions = criteria.structural_filters;
  for (const k of ["favorite", "min_rating", "review_state"] as const) {
    if (review[k] !== undefined) query[k] = String(review[k]);
  }
  for (const k of [
    "subject_id",
    "album_id",
    "year",
    "month",
    "media_kind",
    "media_type",
    "min_width",
    "max_width",
    "min_height",
    "max_height",
    "format",
    "orientation_state",
  ] as const) {
    if (dimensions[k] !== undefined) query[k] = String(dimensions[k]);
  }
  if (criteria.subject_id) query.subject_id = criteria.subject_id;
  return query;
}
