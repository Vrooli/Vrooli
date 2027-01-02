import { test } from "node:test";
import assert from "node:assert/strict";
import { fold, hostOf, registrableDomain, looksLikeKnownSite } from "./lookalike.js";

const KNOWN = ["https://github.com", "https://paypal.com", "https://google.com"];

// [REQ:SEC-EXT-002]
test("the site itself, and a subdomain of it, are never look-alikes", () => {
  assert.equal(looksLikeKnownSite("https://github.com", KNOWN).lookalike, false);
  assert.equal(looksLikeKnownSite("https://gist.github.com", KNOWN).lookalike, false);
  assert.equal(looksLikeKnownSite("https://www.paypal.com", KNOWN).lookalike, false);
});

// [REQ:SEC-EXT-002]
test("a known name buried in someone else's address is caught", () => {
  const verdict = looksLikeKnownSite("https://github.com.attacker.net", KNOWN);
  assert.equal(verdict.lookalike, true);
  assert.equal(verdict.reason, "buried");
  assert.equal(verdict.resembles, "github.com");
});

// [REQ:SEC-EXT-002]
test("the same name with a different ending is caught", () => {
  const verdict = looksLikeKnownSite("https://paypal.net", KNOWN);
  assert.equal(verdict.lookalike, true);
  assert.equal(verdict.reason, "wrong-ending");
});

// [REQ:SEC-EXT-002]
test("swapped look-alike letters are caught", () => {
  assert.equal(looksLikeKnownSite("https://g00gle.com", KNOWN).reason, "confusable");
  assert.equal(looksLikeKnownSite("https://paypa1.com", KNOWN).lookalike, true);
});

// [REQ:SEC-EXT-002]
test("a single changed letter on the same ending is caught", () => {
  const verdict = looksLikeKnownSite("https://gooogle.com", KNOWN);
  assert.equal(verdict.lookalike, true);
  assert.equal(verdict.reason, "near-miss");
});

// [REQ:SEC-EXT-002]
test("an unrelated site is left alone", () => {
  assert.equal(looksLikeKnownSite("https://stripe.com", KNOWN).lookalike, false);
  assert.equal(looksLikeKnownSite("https://example.org", KNOWN).lookalike, false);
});

// [REQ:SEC-EXT-002]
test("a real site that merely contains a known word is not a look-alike", () => {
  // pineapple.com contains "apple.com" as letters but is a different site.
  assert.equal(looksLikeKnownSite("https://pineapple.com", ["https://apple.com"]).lookalike, false);
});

// [REQ:SEC-EXT-002]
test("with nothing known, nothing is a look-alike", () => {
  assert.equal(looksLikeKnownSite("https://github.com.evil.net", []).lookalike, false);
});

// [REQ:SEC-EXT-002]
test("a bare host is accepted; a non-web address is refused", () => {
  assert.equal(looksLikeKnownSite("github.com", ["github.com"]).reason, "same-site");
  assert.equal(looksLikeKnownSite("ftp://github.com", ["github.com"]).reason, "unreadable");
  assert.equal(looksLikeKnownSite("not a url", ["github.com"]).reason, "unreadable");
  assert.equal(looksLikeKnownSite(null, KNOWN).lookalike, false);
});

// [REQ:SEC-EXT-002]
test("the resembling known site is named", () => {
  const verdict = looksLikeKnownSite("https://gooogle.com", KNOWN);
  assert.equal(verdict.resembles, "google.com");
});

// [REQ:SEC-EXT-002]
test("fold and host helpers behave", () => {
  assert.equal(fold("G00GLE"), "google");
  assert.equal(fold("rn"), "m");
  assert.equal(hostOf("https://GitHub.com/"), "github.com");
  assert.equal(registrableDomain("gist.github.com"), "github.com");
  assert.equal(registrableDomain("github.com"), "github.com");
});
