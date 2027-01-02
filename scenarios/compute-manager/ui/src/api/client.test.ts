import { describe, expect, it } from "vitest";

import { setLocale } from "../i18n";
import { readerLanguage } from "./client";

describe("what the server is told about the reader", () => {
  it.each([["en", /^en(-\w+)*-u-nu-latn$/], ["ja", /^ja(-\w+)*-u-nu-latn$/], ["ar", /^ar(-\w+)*-u-nu-(latn|arab)$/]] as const)(
    "names the language and the digits (%s)",
    async (locale, tag) => {
      await setLocale(locale);
      expect(readerLanguage()).toMatch(tag);
    },
  );
});
