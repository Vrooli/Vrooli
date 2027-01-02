import { expect, it } from "vitest";

import { editionId, makeVersion } from "../../test-utils/studioFixtures";
import { referenceRatings } from "./reference";

const newest = editionId("a");
const middle = editionId("b");
const oldest = editionId("c");

it("takes each aspect's score from the nearest earlier version that has one", () => {
  const versions = [
    makeVersion(newest, { version: "0.3.0" }),
    makeVersion(middle, { version: "0.2.0", ratings: { overall: { value: 6, assessor: "ai" } } }),
    makeVersion(oldest, { version: "0.1.0", ratings: { overall: { value: 3, assessor: "operator" }, cover: { value: 4, assessor: "operator" } } }),
  ];
  expect(referenceRatings(versions, newest)).toEqual({
    overall: { value: 6, assessor: "ai", version: "0.2.0" },
    cover: { value: 4, assessor: "operator", version: "0.1.0" },
  });
  expect(referenceRatings(versions, oldest)).toEqual({});
});

it("never scores a book against a different kind of book or against a later version", () => {
  const versions = [
    makeVersion(newest, { version: "0.3.0", ratings: { overall: { value: 9, assessor: "operator" } } }),
    makeVersion(middle, { version: "0.2.0", book_type: "picture-book" }),
    makeVersion(oldest, { version: "0.1.0", book_type: "board-book", ratings: { overall: { value: 3, assessor: "operator" } } }),
  ];
  expect(referenceRatings(versions, middle)).toEqual({});
});
