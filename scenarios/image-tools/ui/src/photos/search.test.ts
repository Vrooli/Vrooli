import { describe, expect, it } from "vitest";
import { galleryQuery, searchCriteria } from "./search";

describe("Gallery filters", () => {
  it("round-trips the filters across search and a saved album", () => {
    const fields = {
      q: "picnic",
      favorite: "true",
      sort: "capture_asc",
      min_rating: "4",
      media_kind: "image",
      year: "2024",
    };
    const active = searchCriteria(new URLSearchParams(fields));
    expect(active.review_filters).toEqual({ favorite: true, min_rating: 4 });
    expect(active.structural_filters).toEqual({ media_kind: "image", year: 2024 });
    expect(galleryQuery(active)).toEqual(fields);
  });

  it("keeps an existing CLI album's subject, structural limits and explicit negative favourite", () => {
    expect(
      galleryQuery({
        query: "",
        sort: "path_asc",
        subject_id: "owner-saved-subject",
        review_filters: { favorite: false, review_state: "keep" },
        structural_filters: { format: "png", min_width: 500, month: 5 },
      }),
    ).toEqual({
      sort: "path_asc",
      subject_id: "owner-saved-subject",
      favorite: "false",
      review_state: "keep",
      format: "png",
      min_width: "500",
      month: "5",
    });
  });

  it("never lets the filter URL inject a private scope, a page cursor or invalid ranges", () => {
    const raw =
      "state=private&cursor=injected&limit=9999&favorite=foo&sort=custom&min_rating=7&year=-5&media_kind=raw";
    expect(galleryQuery(searchCriteria(new URLSearchParams(raw)))).toEqual({});
  });
});
