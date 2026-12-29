import { describe, expect, it } from "vitest";
import { applyDictationEdit, suggestDictationEdit } from "./dictationFormatting";

const narrow = "\u202f";

describe("local writing preferences", () => {
  it.each([
    ["en-GB", "The color of the center changed.", "The colour of the centre changed."],
    ["en-US", "The colour of the centre changed.", "The color of the center changed."],
    ["en-CA", "Please organize the neighborhood theater.", "Please organize the neighbourhood theatre."],
    ["en-GB", "Please organize the neighborhood theater.", "Please organise the neighbourhood theatre."],
    ["en-GB", "Color Center uses myColor and colors.", "Color Center uses myColor and colours."],
    ["en-GB", "Check https://sample.org/color and ./center.ts for color.", "Check https://sample.org/color and ./center.ts for colour."],
    ["de-CH", "Die Straße ist groß.", "Die Strasse ist gross."],
    ["fr", "Bonjour! Tu viens ?! «Oui!»", "Bonjour ! Tu viens ?! « Oui ! »"],
    ["fr", "Dites : «  bonjour  » ; merci!", "Dites : « bonjour » ; merci !"],
    ["fr", "À 12:30, ratio 1:2 : oui?", "À 12:30, ratio 1:2 : oui ?"],
    ["fr", "Voir https://pan.test/a?q=oui; non!", "Voir https://pan.test/a?q=oui; non !"],
    ["fr", "Lire pan.test/a?x=1; puis confirmer!", "Lire pan.test/a?x=1; puis confirmer !"],
    ["fr", "Bonjour !\nDéjà ? Oui.", "Bonjour !\nDéjà ? Oui."],
    ["fr", "🌸 Café? C'est OK!", "🌸 Café ? C'est OK !"],
    ["zh-Hant", "他說：“本週‘重點’會議。”", "他說：「本週『重點』會議。」"],
    ["zh-Hant", "“Welcome”, he said. 他說“你好”！", "“Welcome”, he said. 他說「你好」！"],
    ["zh-Hant", "我們一起練習“don’t”吧。", "我們一起練習「don’t」吧。"],
  ])("offers reviewed, idempotent %s output for %s", (locale, source, expected) => {
    const edit = suggestDictationEdit(source, [], locale);
    expect(edit?.rule).toBe("locale");
    expect(edit?.after).toBe(expected);
    expect(applyDictationEdit(source, edit!, [], locale)).toBe(expected);
    expect(suggestDictationEdit(expected, [], locale)).toBeNull();
    expect(applyDictationEdit(source + "!", edit!, [], locale)).toBeNull();
    expect(applyDictationEdit(source, { ...edit!, after: "injected" }, [], locale)).toBeNull();
    expect(applyDictationEdit(source, edit!, [], "en")).toBeNull();
  });

  it.each([
    ["en", "The color of the centre changed."],
    ["en-GB", "Send Color Center and ColorLab to color@example.com."],
    ["en-CA", "Use color.html, data-color, color_code, #color, @center and /color."],
    ["en-GB", "Please spell color."],
    ["en-GB", "The word “color”."],
    ["en-GB", "The CSS is `color: red;`"],
    ["fr", "À 10:45, dans un rapport de 1:2."],
    ["fr", "https://host.test/path?query=yes!"],
    ["fr", "const clé = ready ? 1 : 2;"],
    ["fr", "x=1;"],
    ["fr", "invoke(value);"],
    ["fr", "if (ok) { alert('Salut!'); }"],
    ["fr", "Tapez `color: red;`"],
    ["fr", "foo::bar();"],
    ["fr", "Bonjour" + narrow + "?! «" + narrow + "Bien" + narrow + "»"],
    ["fr", "Meet me at five thirty."],
    ["fr", "Call me Monday, sorry, Friday."],
    ["de", "Die Straße ist groß."],
    ["de-CH", "Bitte Frau Weiß und Herr Groß anrufen."],
    ["zh", "他說“你好”。"],
    ["zh-Hant", "他說“你好。"],
    ["zh-Hant", "他說「你好」。"],
    ["zh-Hant", "他說\"你好\"。"],
    ["zh-Hant", "I can’t find “你好” here."],
    ["zh-Hant", "他說“中國‘語言”測試’。"],
    ["zh-Hant", "他說‘別改這段”內容。"],
    ["ja", "他說“你好”。"],
    ["ja", "color centre!"],
    ["fr", "a".repeat(4096) + "?"],
  ])("preserves protected or unrelated %s text %#", (locale, source) => {
    expect(suggestDictationEdit(source, [], locale)).toBeNull();
  });

  it("reserves project names and aliases, even when they change while reviewing", () => {
    const source = "Use color and center.";
    const before = suggestDictationEdit(source, [], "en-GB")!;
    const terms = ["Color Systems", "harbour → harbor"];
    expect(applyDictationEdit(source, before, terms, "en-GB")).toBeNull();
    expect(suggestDictationEdit(source, terms, "en-GB")?.after).toBe("Use color and centre.");
    expect(suggestDictationEdit("At the harbor.", terms, "en-GB")).toBeNull();
    expect(suggestDictationEdit("Say color.", ["color → palette"], "en-GB")?.rule).toBe("dictionary");
  });
});
