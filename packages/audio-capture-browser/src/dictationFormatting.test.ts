import { expect, it } from "vitest";
import { dictatedPathChoices, isDirectDictatedPath, dictionaryPrompt, suggestExplicitSpelling, suggestDictationEdit, suggestTime, tidyHesitation, applyDictationEdit } from "./dictationFormatting";

it.each([
  ["Move my appointment to 930.", "9:30"],
  ["Move my appointment to 5.20!", "5:20"],
  ["Please reschedule the meeting for nine thirty.", "9:30"],
  ["Meet me at 5 20", "5:20"],
  ["Call me at nine thirty am.", "9:30"],
  ["Call me at twelve forty-five pm.", "12:45"],
  ["Set an alarm for seven oh five.", "7:05"],
  ["Schedule my appointment for 1730.", "17:30"],
])("offers a reversible time in %s", (line, value) => {
  const source = "🍀 Keep  this.\r\n" + line + "\nDo not touch.";
  const edit = suggestTime(source)!;
  expect(edit.after).toBe(value);
  expect(edit.before).toBe(source.slice(edit.start,edit.end));
  expect(applyDictationEdit(source, edit)).toBe(source.replace(edit.before, value));
  expect(applyDictationEdit(source+"!", edit)).toBeNull();
  expect(applyDictationEdit(source, {...edit,after:"8:00"})).toBeNull();
});

it.each(["Meet me at 9:30.", "Meet me at 1260.", "Meet me at 2560.",
  "Meet me at 930, 520.", "Meet me at 930 or 520.", "Call me at 555-0129.",
  "Move my appointment to June 15.", "Pay 930.", "Meet me at 930 dollars.",
  "Set an alarm for 1700 pm.", "Do not meet me at 930.", "Meet me at 930 Main St.",
  "Meet me at 930.50", "Move my appointment to 9.3.", "Meet me at 123456.",
  '“Meet me at 930.”', "Say meet me at 930.", "Set an alarm for 10.99.",
  "Meet me at 930?", "Meet me at 930 and cancel it.", "Meet me at 9 3.",
  "Move my appointment to 9.30.\n From 9.20.",
  "Move my appointment to 9.30.\r\nActually, 5:20.",
  "From five twenty.\nMove my appointment to 930.",
  "Meet me at 930.\nOr 520.",
  "Meet me at 930.\nNo, ten oh five.",
  "Meet me at 930.\nMeet me at 520.", "Meet me at 9 65.",
  "A quote starts “\nMeet me at 930.\n”", "```\nMeet me at 930\n```",
])("leaves ambiguous or protected prose untouched in %s", source => {
  expect(suggestTime(source)).toBeNull();
});

it("keeps the original content and reports a specific cleanup span", () => {
  const source = "Um,  don't send $9.30.\n\n  Keep this.";
  const edit = tidyHesitation(source)!;
  expect(edit.before).toBe("Um,  ");
  expect(applyDictationEdit(source,edit)).toBe("don't send $9.30.\n\n  Keep this.");
  expect(tidyHesitation("UM, LLC")).toBeNull();
});
it.each([
  "Do you know where the grant went?",
  "I said, “um, wait.”",
  "Pay 50 um.\n\n  Keep  this spacing.",
  "UM, LLC",
  "Um,",
  "um-id",
])("preserves meaningful content in %s", (text) => {
  expect(tidyHesitation(text)).toBeNull();
});

it.each([
  ["Don't ship fifty units. Sorry, fifteen units.", [], "Don't ship fifteen units."],
  ["Please book thirty-four rooms, sorry forty-three rooms.", [], "Please book forty-three rooms."],
  ["Don’t send 60 boxes, sorry, 16 boxes.", [], "Don’t send 16 boxes."],
  ["We need forty copies. Make that fourteen copies.", [], "We need fourteen copies."],
  ["Order thirty packets, I mean thirteen packets.", [], "Order thirteen packets."],
  ["Do not remove 12 folders make that 20 folders.", [], "Do not remove 20 folders."],
  ["Reserve 72 places. Sorry. 27 places.", [], "Reserve 27 places."],
  ["We need fifteen tables, I mean. Fifty tables.", [], "We need fifty tables."],
  ["Ship fifty units. Sorry, fifteen units,", [], "Ship fifteen units."],
  ["Update for the team. Please print 34 copies, sorry, 43 copies.", [], "Update for the team. Please print 43 copies."],
  ["📝 Ready? Don’t send 60 boxes. Make that sixteen boxes.", [], "📝 Ready? Don’t send sixteen boxes."],
  ["Order 34 boxes. Sorry, 43 boxes.", [], "Order 43 boxes."],
  ["Use the rest API.", ["REST API"], "Use the REST API."],
  ["Open audio dash tools slash route underscore ops dot test dot T S.", ["audio-tools/route_ops.test.ts"], "Open audio-tools/route_ops.test.ts."],
  ["Read audio-tools slash route_ops.test.ts.", ["audio-tools/route_ops.test.ts"], "Read audio-tools/route_ops.test.ts."],
  ["Edit web hyphen ui slash main dot tsx.", ["web-ui/main.tsx"], "Edit web-ui/main.tsx."],
  ["Open audio-tools-route-ops.test.ts.", ["audio-tools/route_ops.test.ts"], "Open audio-tools/route_ops.test.ts."],
  ["🍀 Open src slash pan dot ts.", ["src/pan.ts"], "🍀 Open src/pan.ts."],
  ["Open src slash pan.ts.", ["src/pan.ts"], "Open src/pan.ts."],
  ["Open source slash index dot j s.", ["source/index.js"], "Open source/index.js."],
  ["Read a slash b slash page dot T S X", ["a/b/page.tsx"], "Read a/b/page.tsx"],
] as const)("rechecks suggestions for %s", (source, terms, result) => {
  const edit = suggestDictationEdit(source, terms)!;
  expect(applyDictationEdit(source, edit, terms)).toBe(result);
  expect(applyDictationEdit(source, {...edit, after: "other"}, terms)).toBeNull();
  if (terms.length) expect(applyDictationEdit(source, edit, [])).toBeNull();
});

it.each([
  ["The sign says ship fifty units. Sorry, fifteen units.", []],
  ["Ship twenty-one units. Sorry, 21 units.", []],
  ["Ship two units, sorry, one units.", []],
  ["Pack ten bags. Sorry, 09 bags.", []],
  ["Send forty ten units. Sorry, twenty units.", []],
  ["Send thirty units. I mean, not thirteen units.", []],
  ["Book 20 seats. Make that 12 seats. Or 10.", []],
  ["Ship fifty units. Sorry, fifteen crates.", []],
  ["Bring 100 plates, sorry, 20 plates.", []],
  ["Bring 20 plates, sorry, 100 plates.", []],
  ["By 32 pens, I mean 23 pens.", []],
  ["Ship fifty units. Sorry. Fifteen units, or ten units.", []],
  ["Ship fifty units. Sorry. Fifteen units?", []],
  ["Ship fifty units. Sorry, fifteen units, but", []],
  ["Ship fifty units. Sorry. Not fifteen units.", []],
  ["She said. Ship fifty units. Sorry, fifteen units.", []],
  ["Read this. “Ship fifty units. Sorry, fifteen units.", []],
  ["Print 50 copies. Sorry, 15 copies. Order 20 boxes. Sorry, 12 boxes.", []],
  ["Do not ship fifty units. Sorry, send fifteen units.", []],
  ["Please order 60 cans. Order 60 candles, I mean 16 candles.", []],
  ["We need 12 seats. Book 8 seats, sorry 10 seats.", []],
  ["Ship one hundred units. Sorry, fifteen units.", []],
  ["Ship fifteen or fifty units. Sorry, twenty units.", []],
  ["Ship fifty units. Sorry, fifteen units. Or ten.", []],
  ["They ought to rest.", ["REST"]],
  ["Use rest API.", ["REST API", "Rest API"]],
  ["Use rest API or rest API.", ["REST API"]],
  ["Open audio dash tools slash main dot ts.", ["tools/main.ts"]],
  ["Open audio underscore tools slash main dot ts.", ["tools/main.ts"]],
  ["Open src slash pan dot ts dash old.", ["src/pan.ts"]],
  ["Open src slash pan dot ts underscore old.", ["src/pan.ts"]],
  ["Open src slash pan dot test dot ts.", ["src/pan.test"]],
  ["Open src slash pan dot test dot ts.", ["src/pan..test.ts"]],
  ["Open audio-tools-root-ops.test.ts.", ["audio-tools/route_ops.test.ts"]],
  ["Open audio-tools-route-ops.test.ts.", ["audio-tools/route_ops.test.ts", "audio/tools-route_ops.test.ts"]],
  ["Open audio-tools-route-ops.test.ts.", ["audio-tools/route_ops.test.ts", "audio-tools-route-ops.test.ts"]],
  ["Say audio-tools-route-ops.test.ts.", ["audio-tools/route_ops.test.ts"]],
  ["Open src slash pan dot ts.", []],
  ["Open src slash pan dot ts.bak", ["src/pan.ts"]],
  ["Open src slash pan dot ts.", ["../src/pan.ts"]],
  ["Open src slash pan.ts.bak", ["src/pan.ts"]],
  ["Open src slash pan.ts", ["src/pan.ts", "SRC/Pan.ts"]],
  ["Open src slash pan.ts and src slash pan dot ts", ["src/pan.ts"]],
  ["Open source slash index dot json", ["source/index.js"]],
  ["Open source slash index dot j s", ["source/index.js", "source/index.j"]],
  ["Open source slash index dot j s", []],
  ["Open-source-index.js", ["source/index.js"]],
  ["OpenSRC slash pan.ts", ["src/pan.ts"]],
  ["Open source slash index dot j s o n.", ["source/index.js"]],
  ["Open source slash index dot j s dot bak.", ["source/index.js"]],
  ["Open src slash pan.ts slash more", ["src/pan.ts"]],
  ["Open parent slash src slash pan.ts.", ["src/pan.ts"]],
  ["Open src slash pan dot ts dot bak", ["src/pan.ts"]],
] as const)("withholds ambiguous or unsupported edits for %s", (source, terms) => {
  expect(suggestDictationEdit(source, terms)).toBeNull();
});

const emptyField = { value: "", start: 0, end: 0 };

it.each([
  ["OpenSRC slash pan dot ts.", "src/pan.ts", "Open src/pan.ts."],
  ["opensrc slash pan.ts.", "src/pan.ts", "Open src/pan.ts."],
  ["open-source-index.js.", "source/index.js", "Open source/index.js."],
  ["open-source-index.js", "source/index.js", "Open source/index.js"],
  ["readlib slash Test dot t s!", "lib/Test.ts", "Read lib/Test.ts!"],
  ["Checksrc slash web slash app dot test dot js.", "src/web/app.test.js", "Check src/web/app.test.js."],
  ["edit-docs-api-guide.md?", "docs/api-guide.md", "Edit docs/api-guide.md?"],
])("only offers %s to a reviewer with a destination and the exact saved path", (source, term, expected) => {
  const terms = [term, "Weather", "data/other.csv"];
  expect(suggestDictationEdit(source, terms)).toBeNull();
  const edit = suggestDictationEdit(source, terms, "en-US", emptyField)!;
  expect(edit).toMatchObject({ before: source, after: expected, rule: "en-file-request" });
  expect(isDirectDictatedPath(edit, terms)).toBe(false);
  expect(applyDictationEdit(source, edit, terms, "en-US", emptyField)).toBe(expected);
  expect(applyDictationEdit(source, edit, terms)).toBeNull();
  expect(applyDictationEdit(source, edit, [], "en-US", emptyField)).toBeNull();
  expect(applyDictationEdit(source, edit, terms, "ja", emptyField)).toBeNull();
  expect(applyDictationEdit(source, { ...edit, after: "Other" }, terms, "en-US", emptyField)).toBeNull();
});

it.each([
  ["open-source-index.js", ["source/index.js", "open-source-index.js"]],
  ["open-source-index.js", ["source/index.js", "source-index.js"]],
  ["open-source-index.js", ["source/index.js", "open-source/index.js"]],
  ["open-source-index.js", ["source/index.js", "source/indexes.js"]],
  ["open-source-index.js", ["source/index.js", "Source/index.js"]],
  ["open-my-app-index.js", ["my/app/index.js", "my-app/index.js"]],
  ["open-source-index.js.bak", ["source/index.js"]],
  ["open-source-index.js scratch that.", ["source/index.js"]],
  ["open-source-index.json", ["source/index.js"]],
  ["open-source-index.js", []],
  ["OpenSRC slash pan dot ts.", ["src/pan.ts", "src/pane.ts"]],
  ["OpenSRC slash pan dot ts.", ["../src/pan.ts"]],
  ["OpenSRC slash pan dot ts.", ["src/pan.ts", "SRC/Pan.ts"]],
  ["OpenSRC slash pan dot ts, then run the test.", ["src/pan.ts"]],
  ["OpenSRC slash pan dot ts before lunch.", ["src/pan.ts"]],
  ["Do not OpenSRC slash pan dot ts.", ["src/pan.ts"]],
  ["My filename is open-source-index.js", ["source/index.js"]],
  ["https://open-source-index.js", ["source/index.js"]],
  ["opensource.index.js", ["source/index.js"]],
  ["OpenSRC.Pan.ts", ["src/pan.ts"]],
  ["Read open-source-index.js.", ["source/index.js"]],
  ["Open-source-index.js or the other file.", ["source/index.js"]],
] as const)("does not split an uncertain verb in %s", (source, terms) => {
  expect(suggestDictationEdit(source, terms, "en", emptyField)).toBeNull();
});

it("does not suggest a file inside another token or from ambient text", () => {
  const source = "open-source-index.js";
  const field = { value: "https://example.com", start: 8, end: 19 };
  expect(suggestDictationEdit(source, ["source/index.js"], "en", field)).toBeNull();
  expect(suggestDictationEdit(source, [], "en", { value: "source/index.js ", start: 16, end: 16 })).toBeNull();
});

it("shows both meanings of a joined filename without treating a hyphen as proof of a directory", () => {
  const terms = ["source/cache.js"];
  const edit = suggestDictationEdit("open-source-cache.js", terms, "en", emptyField)!;
  expect(dictatedPathChoices(edit, terms)).toEqual(["Open source-cache.js", "Open source/cache.js"]);
  expect(dictatedPathChoices(edit, [])).toEqual([]);
  const explicit = suggestDictationEdit("Opensource slash cache dot js.", terms, "en", emptyField)!;
  expect(dictatedPathChoices(explicit, terms)).toEqual([]);
  expect(suggestDictationEdit("Open-source slash cache dot js.", terms, "en", emptyField)).toBeNull();
});

it("offers the dictated letters ahead of vocabulary and preserves the evidence", () => {
  const source = "🌿 Ask Clare, spelled C-L-A-I-R-E.";
  const edit = suggestDictationEdit(source, ["ASK CLARE"])!;
  expect(edit.rule).toBe("en-explicit-spelling");
  expect(applyDictationEdit(source, edit)).toBe("🌿 Ask Claire, spelled C-L-A-I-R-E.");
  expect(applyDictationEdit(source, {...edit,after:"Clair"})).toBeNull();
});

it.each([
  "Call Clare, spelled C-L-A-R-E.",
  "Call Clare, spelled C-L-A-I-.",
  "Call Clare, spelled C-L-4.",
  "Call Clare, spelled C-L-A or C-L-E.",
  "Call Clare, spelled C-L-A. Call Jon, spelled J-O-H-N.",
  "Call Clare, spelled C-L.A.",
  "“Clare, spelled C-L-A-I-R-E.”",
])("does not guess an ambiguous spelling in %s", source => {
  expect(suggestExplicitSpelling(source)).toBeNull();
});

it.each([
  ["Open git hub.", "GitHub", "Open GitHub."],
  ["🌱 Ask open ai!", "OpenAI", "🌱 Ask OpenAI!"],
  ["Test github, please.", "GitHub", "Test GitHub, please."],
  ["Don't replace typescript.", "TypeScript", "Don't replace TypeScript."],
  ["My iphone works.", "iPhone", "My iPhone works."],
  ["Use web gl2.", "WebGL2", "Use WebGL2."],
])("previews only the listed mixed-case spelling in %s", (source, term, expected) => {
  const edit = suggestDictationEdit(source, [term])!;
  expect(edit?.rule).toBe("dictionary");
  expect(applyDictationEdit(source, edit, [term])).toBe(expected);
  expect(applyDictationEdit(source, edit, [])).toBeNull();
  expect(applyDictationEdit(source, edit, [term, edit.before])).toBeNull();
});

it.each([
  ["Keep github.com", ["GitHub"]],
  ["Use github/cli", ["GitHub"]],
  ["The apple is ripe.", ["Apple"]],
  ["They should rest.", ["REST"]],
  ["Send a message.", ["aMessage"]],
  ["Use git hub.", ["GitHub", "Git Hub"]],
  ["Use github.", ["GitHub", "Github"]],
  ["Use github and git hub.", ["GitHub"]],
  ["Use GitHub.", ["GitHub"]],
  ["She said “use git hub please.”", ["GitHub"]],
  ["Write 'use rest API here' exactly.", ["REST API"]],
  ["Keep `the rest API here`.", ["REST API"]],
] as const)("keeps literal or ambiguous dictionary uses untouched in %s", (source, terms) => {
  expect(suggestDictationEdit(source, terms)).toBeNull();
});

it("does not let an unrelated dictionary entry suppress a unique phrase", () => {
  const source = "Ask Sam to use git hub.";
  const terms = ["Sam", "GitHub"];
  const edit = suggestDictationEdit(source, terms)!;
  expect(edit?.after).toBe("GitHub");
  expect(applyDictationEdit(source, edit, terms)).toBe("Ask Sam to use GitHub.");
});

it("reviews distinct spellings in reading order and recomputes against the updated draft", () => {
  const terms = ["REST API", "OpenAI", "GitHub"];
  const source = "🌱 Open git hub. Ask open ai about the rest API.";
  const first = suggestDictationEdit(source, terms)!;
  expect(first?.before).toBe("git hub");
  expect(suggestDictationEdit(source, [...terms].reverse())).toEqual(first);
  const next = applyDictationEdit(source, first, terms)!;
  expect(next).toBe("🌱 Open GitHub. Ask open ai about the rest API.");
  expect(applyDictationEdit(next, first, terms)).toBeNull();
  const second = suggestDictationEdit(next, terms)!;
  expect(second.before).toBe("open ai");
  expect(applyDictationEdit(next, second, ["REST API", "GitHub"])).toBeNull();
  const last = applyDictationEdit(next, second, terms)!;
  const third = suggestDictationEdit(last, terms)!;
  const done = applyDictationEdit(last, third, terms)!;
  expect(done).toBe("🌱 Open GitHub. Ask OpenAI about the REST API.");
  expect(suggestDictationEdit(done, terms)).toBeNull();
});

it.each([
  ["Open git hub actions.", ["GitHub", "Git Hub Actions"]],
  ["Open Git Hub Actions.", ["GitHub", "Git Hub Actions"]],
  ["Use the rest API client.", ["REST API", "API Client"]],
  ["Use github, github and open ai.", ["GitHub", "OpenAI"]],
] as const)("withholds ambiguous dictionary sequences in %s", (source, terms) => {
  expect(suggestDictationEdit(source, terms)).toBeNull();
});

it.each(["Ana -> Anna", "Ana → Anna"])("requires explicit approval of a spelling pair %s", rule => {
  const source = "Do not send the budget to Ana.";
  const edit = suggestDictationEdit(source, [rule])!;
  expect(edit?.before).toBe("Ana");
  expect(applyDictationEdit(source, edit, [rule])).toBe("Do not send the budget to Anna.");
  expect(applyDictationEdit(source, edit, [])).toBeNull();
  expect(applyDictationEdit(source, edit, [rule, "Ana"])).toBeNull();
  expect(applyDictationEdit(source, edit, [rule, "Ana -> Anne"])).toBeNull();
});

it.each([
  ["Ask Ana.", ["Anna"]],
  ["Ask Ana.", ["Ana -> Anna", "Anna -> Ana"]],
  ["Ask Ana.", ["Ana -> Anna", "Anna -> Anne"]],
  ["Ask Ana.", ["Ana -> Anna", "Ana -> Anne"]],
  ["Ask Ana.", ["Ana -> Anna -> Anne"]],
  ["Ask Ana Maria.", ["Ana -> Anna", "Ana Maria"]],
  ["Ask Ana and Ana.", ["Ana -> Anna"]],
  ["Ask Anabel.", ["Ana -> Anna"]],
  ["Use Ana@example.org.", ["Ana -> Anna"]],
  ["Keep “Ana”.", ["Ana -> Anna"]],
  ["I may arrive.", ["May -> Mae"]],
  ["Ask Ana.", ["Ana -> Anna", "Ana"]],
] as const)("declines an unsafe or ambiguous alias in %s", (source, terms) => {
  expect(suggestDictationEdit(source, terms)).toBeNull();
});

it.each([
  ["Ask anna.", "anna -> Anna", "Ask Anna."],
  ["Call José.", "José → Josué", "Call Josué."],
  ["I may ask git hub.", "May -> Mae", "I may ask GitHub."],
] as const)("keeps exact alias boundaries in %s", (source, pair, expected) => {
  const terms = [pair, "GitHub"];
  const edit = suggestDictationEdit(source, terms)!;
  expect(applyDictationEdit(source, edit, terms)).toBe(expected);
});

it.each([
  ["New Castle", "Newcastle"],
  ["Mary Jane", "Mary-Jane"],
  ["Joanne", "Jo Ann"],
  ["José Louis", "José Luis"],
  ["open ai", "OpenAI"],
  ["node jay ess", "Node.js"],
  ["dot net", ".NET"],
  ["C plus plus", "C++"],
  ["see sharp", "C#"],
  ["F sharp", "F#"],
  ["oh auth two", "OAuth2"],
  ["gee pee tee four", "GPT-4"],
])("keeps the exact phrase %s local and rechecks approval", (heard, preferred) => {
  const terms = [heard + " → " + preferred, "TypeScript"];
  const source = "🌱 Ask " + heard + " tomorrow.";
  expect(dictionaryPrompt(terms)).toBe("TypeScript.");
  const edit = suggestDictationEdit(source, terms);
  expect(edit?.before).toBe(heard);
  expect(applyDictationEdit(source, edit!, terms)).toBe("🌱 Ask " + preferred + " tomorrow.");
  expect(applyDictationEdit(source, edit!, [])).toBeNull();
});

it.each([
  ["Ask Mary Jane.", ["Mary Jane -> Mary-Jane", "Jane -> Jayne"]],
  ["Ask Mary Jane.", ["Mary Jane -> Mary-Jane", "Mary Jane -> Marie Jane"]],
  ["Ask Mary Jane.", ["Mary Jane -> Marie Jane", "Marie -> Maria"]],
  ["Ask Mary Jane.", ["Mary Jane -> Marie Jane", "Marie Jane -> Mary Jane"]],
  ["Ask Mary Jane twice, Mary Jane.", ["Mary Jane -> Mary-Jane"]],
  ["Ask mary Jane.", ["Mary Jane -> Mary-Jane"]],
  ["Ask Mary Jane@example.com.", ["Mary Jane -> Mary-Jane"]],
  ["Ask Mary Jane.", ["Mary Jane -> Mary\nJane"]],
  ["Ask Mary Jane.", ["Mary Jane -> Mary-Jane", "Mary Jane"]],
  ["Ask Mary Jane.", ["Mary Jane -> Mary-Jane", "Mary Jane -> Mary Jane Smith"]],
  ["Use node jay ess.", ["node jay ess → Node.js", "node jay ess → Next.js"]],
  ["Use node jay ess.", ["node jay ess → Node.js", "node jay ess"]],
  ["Use Node jay ess.", ["node jay ess → Node.js"]],
  ["Use node jay ess.org.", ["node jay ess → Node.js"]],
  ["Use node jay ess literally.", ["node jay ess → Node.js"]],
  ["Use node jay ess.", ["node jay ess → https://node.js"]],
  ["Use node jay ess.", ["node jay ess → src/node.js"]],
  ["Use node jay ess.", ["node jay ess → node..js"]],
  ["Use C plus plus.", ["C plus plus → C#"]],
  ["Use C.", ["C → C++"]],
  ["Use a message.", ["a message → OAuth2"]],
  ["Use dot net.", ["dot net → .env"]],
  ["Use dot net.", ["dot net → 0.5"]],
  ["Use see sharp.", ["see sharp → C#\nNext"]],
] as const)("declines conflicting or unsafe phrase %s", (source, terms) => {
  expect(suggestDictationEdit(source, terms)).toBeNull();
});

it.each([
  ["Ask Ann Lee.", ["Ann -> Anna", "Anna Lee -> Annie Lee"]],
  ["Ask Mary Jane.", ["Jane -> Jayne", "Mary Jayne -> Marie Jayne"]],
  ["Open git hub actions.", ["GitHub", "GitHub actions -> Workflows"]],
  ["Open git hub.", ["GitHub", "Tool -> git hub"]],
  ["Ask mary Jane.", ["Mary Jane -> Mary-Jane", "Jane -> Jayne"]],
])("does not offer a correction across a conflicting phrase boundary in %s", (source, terms) => {
  expect(suggestDictationEdit(source, terms)).toBeNull();
});

it("protects the preferred full name only where it occurs", () => {
  const terms = ["Molly -> Mary Jane", "Jane -> Jayne"];
  const source = "Call Mary Jane and Jane.";
  const edit = suggestDictationEdit(source, terms);
  expect(edit?.start).toBe(source.lastIndexOf("Jane"));
  expect(applyDictationEdit(source, edit!, terms)).toBe("Call Mary Jane and Jayne.");
});

it("rechecks a newly conflicting neighbor on approval", () => {
  const source = "Ask Ann Lee.";
  const edit = suggestDictationEdit(source, ["Ann -> Anna"])!;
  expect(applyDictationEdit(source, edit, ["Ann -> Anna", "Anna Lee -> Annie Lee"])).toBeNull();
});

it("allows an explicit shortening that contains its preferred spelling", () => {
  const source = "Visit New York City.";
  const terms = ["New York City -> New York"];
  const edit = suggestDictationEdit(source, terms);
  expect(edit?.after).toBe("New York");
  expect(applyDictationEdit(source, edit!, terms)).toBe("Visit New York.");
});

it.each([
  ["Jose\u0301", "José → Josué", "Josué"],
  ["José", "Jose\u0301 -> Josué", "Josué"],
  ["Jose\u0301 Luis", "José Luis -> José Luís", "José Luís"],
  ["\u1100\u1161\u1102\u1161", "가나 → 다라", "다라"],
  ["git hub", "GitHub", "GitHub"],
])("anchors canonical spelling %s in the unmodified draft", (heard, rule, preferred) => {
  const prefix = "🌱 Cafe\u0301: ask ";
  const suffix = ", then visit Zu\u0308rich.";
  const source = prefix + heard + suffix;
  const edit = suggestDictationEdit(source, [rule])!;
  expect(edit).toMatchObject({ source, start: prefix.length, end: prefix.length + heard.length,
    before: heard, after: preferred, rule: "dictionary" });
  expect(applyDictationEdit(source, edit, [rule])).toBe(prefix + preferred + suffix);
  expect(applyDictationEdit(source.normalize(), edit, [rule])).toBeNull();
  expect(applyDictationEdit(source, edit, [])).toBeNull();
});

it.each([
  ["Ask José and Jose\u0301.", ["José -> Josué"]],
  ["Ask José.", ["José -> Josué", "Jose\u0301 -> Joseph"]],
  ["Ask jose\u0301.", ["José -> Josué"]],
  ["Ask Jose\u0301@example.com.", ["José -> Josué"]],
  ["Keep Jose\u0301 Luis.", ["Juan -> José Luis", "Luis -> Louis"]],
])("preserves ambiguity and preferred phrase protection in %s", (source, rules) => {
  expect(suggestDictationEdit(source, rules)).toBeNull();
});

it("keeps competing path choices local to the same directory, extension and spoken request", () => {
  const source = "Open lib slash write dot ts.";
  const terms = ["lib/write.ts", "lib/right.ts", "lib/read.ts", "lib/write.js", "src/write.ts"];
  const edit = suggestDictationEdit(source, terms)!;
  expect(isDirectDictatedPath(edit, [terms[0]])).toBe(false);
  expect(dictatedPathChoices(edit, terms)).toEqual(["Open lib/right.ts.", "Open lib/write.ts."]);
  expect(dictatedPathChoices(edit, terms.slice(1))).toEqual([]);
  const quoted = suggestDictationEdit("Say lib slash write dot ts.", terms)!;
  expect(dictatedPathChoices(quoted, terms)).toEqual([]);
});

it("withholds automatic formatting when only a plural ending distinguishes two files", () => {
  const terms = ["lib/view.ts", "lib/views.ts"];
  const edit = suggestDictationEdit("Read lib slash view dot ts.", terms)!;
  expect(isDirectDictatedPath(edit, terms)).toBe(false);
  expect(isDirectDictatedPath(edit, [terms[0]])).toBe(true);
  expect(dictatedPathChoices(edit, terms)).toEqual(["Read lib/view.ts.", "Read lib/views.ts."]);
});

it("uses spoken hints only for reviewable pairs and keeps unrelated terms intact", () => {
  const terms = ["Vrooli", "mail/draft.ts", "cash -> cache", "mail/drafts.ts", "lib/view.ts"];
  expect(dictionaryPrompt(terms)).toBe("Vrooli, mail/draft.ts, mail/drafts.ts, lib/view.ts.");
  expect(dictionaryPrompt(terms, true)).toBe("Vrooli, mail slash draft dot ts, mail slash drafts dot ts, lib/view.ts.");
  expect(dictionaryPrompt(["mail/draft.ts"], true)).toBe("mail/draft.ts.");
  const long = [...terms, "x".repeat(460)];
  expect(dictionaryPrompt(long, true)).toBe(dictionaryPrompt(long));
});

it.each([
  ["Use G R P C.", "gRPC", "Use gRPC."],
  ["Enable G RPC.", "gRPC", "Enable gRPC."],
  ["Install I OS.", "iOS", "Install iOS."],
  ["🌱 Install i o s!", "iOS", "🌱 Install iOS!"],
  ["Use A-P-I now.", "API", "Use API now."],
  ["Use the R.E.S.T.", "REST", "Use the REST."],
  ["Check A. P. I.", "API", "Check API."],
  ["Update V R O O L I.", "Vrooli", "Update Vrooli."],
])("offers complete spelled dictionary terms for review in %s", (source, term, expected) => {
  const edit = suggestDictationEdit(source, [term]);
  expect(edit?.rule).toBe("dictionary");
  expect(applyDictationEdit(source, edit!, [term])).toBe(expected);
  expect(applyDictationEdit(source, edit!, [])).toBeNull();
  expect(applyDictationEdit(source, edit!, [term, term.toLowerCase()])).toBeNull();
});

it.each([
  ["Try X A P I.", ["API"]],
  ["Try A P I Z.", ["API"]],
  ["Try X. A. P. I.", ["API"]],
  ["Try A P I. Z.", ["API"]],
  ["Try A P I.", ["API", "A P I"]],
  ["Try A-P-I.", ["API", "A-P-I"]],
  ["Try A.P.I.", ["API", "A.P.I."]],
  ["Try A P I.", ["API", "A.P.I."]],
  ["Try X  A P I.", ["API"]],
  ["Try A P I   Z.", ["API"]],
  ["Try API today.", ["Api"]],
  ["Try api today.", ["API"]],
  ["Open main dot T S X.", ["TSX"]],
  ["Open lib slash A P I dot ts.", ["API"]],
  ["Type A P I literally.", ["API"]],
  ["Install NOVA in all caps.", ["Install NOVA -> Install Nova"]],
  ["Write Install NOVA literally.", ["Install NOVA → Install Nova"]],
  ["Keep GITHUB uppercase.", ["GitHub"]],
  ["Keep NASA uppercase.", ["NASA -> Nasa"]],
  ["Keep REST API lowercase.", ["Rest API"]],
  ["Spell Ana letter by letter.", ["Ana -> Anna"]],
  ["Keep N A S A uppercase.", ["Nasa"]],
  ["Write N O V A in all caps.", ["Nova"]],
  ["Keep O R I O N capitalized.", ["Orion"]],
  ["Use lower case G R P C.", ["gRPC"]],
  ["Type A P I in lower-case.", ["API"]],
  ["Capitalise V R O O L I.", ["Vrooli"]],
  ["Use A P I and A P I.", ["API"]],
  ["Say “A P I”.", ["API"]],
  ["Try A P I.com.", ["API"]],
] as const)("leaves ambiguous or literal spellings alone in %s", (source, terms) => {
  expect(suggestDictationEdit(source, terms)).toBeNull();
});

it.each([
  ["Use NumPy, Olama, and SQLite.", "Ollama", "NumPy", "Use NumPy, Ollama, and SQLite."],
  ["Try PyTorch and fmpeg today.", "ffmpeg", "PyTorch", "Try PyTorch and ffmpeg today."],
  ["Use Redis, then run rabitMQ.", "RabbitMQ", "Redis", "Use Redis, then run rabitMQ."],
  ["Try RabitMQ and Redis.", "RabbitMQ", "Redis", "Try RabbitMQ and Redis."],
])("reviews a dropped repeated letter next to a listed term in %s", (source, term, peer, expected) => {
  const terms = [term, peer];
  const edit = suggestDictationEdit(source, terms);
  if (source === expected) {
    expect(edit).toBeNull();
    return;
  }
  expect(edit?.rule).toBe("dictionary");
  expect(applyDictationEdit(source, edit!, terms)).toBe(expected);
  expect(applyDictationEdit(source, edit!, [term])).toBeNull();
});

it.each([
  ["Ask Olama tomorrow.", ["Ollama", "NumPy"]],
  ["Ask Olama, then call NumPy.", ["Ollama", "NumPy"]],
  ["NumPy and Olama.", ["Ollama", "NumPy", "Olama"]],
  ["NumPy and Olama.", ["Ollama", "NumPy", "Olamma"]],
  ["Ollama and Olama.", ["Ollama"]],
  ["NumPy and Olama.com", ["Ollama", "NumPy"]],
  ["NumPy and Olama and Olama.", ["Ollama", "NumPy"]],
  ["NumPy and grant.", ["Qdrant", "NumPy"]],
  ["NumPy and literal Olama.", ["Ollama", "NumPy"]],
  ["NumPy and Olama.", ["Ollama"]],
] as const)("does not guess a spelling in %s", (source, terms) => {
  expect(suggestDictationEdit(source, terms)).toBeNull();
});

it("prefers a saved alias to an inferred list spelling", () => {
  const source = "NumPy and Olama.";
  const terms = ["Ollama", "NumPy", "Olama → Alma"];
  expect(suggestDictationEdit(source, terms)?.after).toBe("Alma");
});

it.each([
  ["Meet me at nine thirty, sorry, ten fifteen.", "Meet me at 10:15."],
  ["Call me at 9:30 am. I mean 5:20 PM!", "Call me at 5:20 PM!"],
  ["Set an alarm for 730 make that seven forty-five", "Set an alarm for 7:45"],
  ["Move my meeting to 9:30 am, make that 9:30 pm.", "Move my meeting to 9:30 pm."],
])("reviews one explicit time correction in %s", (source, result) => {
  const edit = suggestDictationEdit(source)!;
  expect(applyDictationEdit(source, edit)).toBe(result);
  expect(applyDictationEdit(source + " Cancel.", edit)).toBeNull();
  expect(applyDictationEdit(source, { ...edit, after: "8:30" })).toBeNull();
});

it.each([
  "Meet me at 930 am, sorry, 1030.",
  "Meet me at 930, sorry, 25:30.",
  "Meet me at 930, sorry, 930.",
  "Meet me at 930, sorry, 1030 or 1130.",
  "Meet me at 930, sorry, 1030, sorry, 1130.",
  "Do not meet me at 930, sorry, 1030.",
  "Meet me at 930, sorry, 1030?",
  "Meet me at 930, sorry, 1030. Cancel it.",
])("declines unsafe time correction in %s", source => {
  expect(suggestDictationEdit(source)).toBeNull();
});

it("restricts saved split prefixes to one complete spelling in context", () => {
  const pair = ["I OS → iOS"];
  const text = "Install I OS.";
  const edit = suggestDictationEdit(text, pair)!;
  expect(applyDictationEdit(text, edit, pair)).toBe("Install iOS.");
  expect(dictionaryPrompt(pair)).toBeUndefined();
  for (const source of ["Try X I OS.", "Try I OS Z.", "Try I OS and I OS.", "Try i os."]) {
    expect(suggestDictationEdit(source, pair)).toBeNull();
  }
  expect(suggestDictationEdit("Send a message.", ["a message → aMessage"])).toBeNull();
  expect(suggestDictationEdit("Install I OS.", ["I OS → iOPS"])).toBeNull();
});

it.each([
  ["Meet me on Tuesday, sorry, Thursday.", "Meet me on Thursday."],
  ["Let's meet on monday. I mean friday at three!", "Let's meet on Friday at three!"],
  ["Please move my meeting to Sunday make that Saturday at 9:30 PM.", "Please move my meeting to Saturday at 9:30 PM."],
  ["Schedule the meeting for Tuesday.\nI mean Wednesday at nine thirty.", "Schedule the meeting for Wednesday at nine thirty."],
])("proposes only the corrected weekday in %s", (source, expected) => {
  const edit = suggestDictationEdit(source)!;
  expect(edit?.rule).toBe("en-weekday-repair");
  expect(applyDictationEdit(source, edit)).toBe(expected);
  expect(applyDictationEdit(source + " Cancel.", edit)).toBeNull();
  expect(applyDictationEdit(source, { ...edit, after: "Monday" })).toBeNull();
});

it.each([
  "Do not meet me on Tuesday, sorry, Thursday.",
  "Meet me on Tuesday, sorry, Thursday or Friday.",
  "Meet me on Tuesday, sorry, Tuesday!",
  "Meet me on Tuesday, sorry, Thursday, sorry, Friday.",
  "Meet me on Tuesday, sorry, next Thursday.",
  "Meet me on Tuesday, sorry, Thursday at 25:00.",
  "Meet me on Tuesday, sorry, Thursday?",
  "Meet me on Tuesday, sorry, Thursday. Cancel it.",
])("leaves ambiguous or unsupported dates alone in %s", source => {
  expect(suggestDictationEdit(source)).toBeNull();
});

it.each([
  ["Let's get lunch at 2, actually 3.", "Let's get lunch at 3."],
  ["Let's meet at two. Actually, three!", "Let's meet at three!"],
  ["Call me at 4 pm, make that 5 PM.", "Call me at 5 PM."],
  ["Meet me at 9:15 am, actually 10:45 AM.", "Meet me at 10:45 AM."],
  ["Please reserve sixty places, actually sixteen places.", "Please reserve sixteen places."],
  ["Don't ship fifty units. Scratch that, fifteen units.", "Don't ship fifteen units."],
  ["Meet me on Friday, actually Saturday at noon.", "Meet me on Saturday at noon."],
  ["Use the red folder. Scratch that. Use the blue folder.", "Use the blue folder."],
  ["Use the red folder, scratch that, use the blue folder.", "Use the blue folder."],
  ["📝 Keep $12.50. Send the note to Jo. Never mind. Send the note to Kim.", "📝 Keep $12.50. Send the note to Kim."],
  ["I will book Friday. Actually, I will book Monday.", "I will book Monday."],
  ["Don't ship the red boxes. Scratch that. Don't ship the blue boxes.", "Don't ship the blue boxes."],
])("proposes an explicit self-correction in %s", (source, expected) => {
  const edit = suggestDictationEdit(source);
  expect(edit).not.toBeNull();
  expect(applyDictationEdit(source, edit!)).toBe(expected);
  expect(applyDictationEdit(source + " Wait.", edit!)).toBeNull();
  expect(applyDictationEdit(source, { ...edit!, after: "wrong" })).toBeNull();
});

it.each([
  "I actually enjoyed the movie.", "I said never mind at lunch.", "Scratch that itch.",
  "Keep this. Scratch that.", "Let's meet at two, actually.", "Meet me at 2 actually 18.",
  "Meet me at 3 pm actually 4.", "Let's meet at 2 actually 3 or 4.",
  "Use the red folder. Scratch that. Use the blue folder or the green one.",
  "Use the red folder. Scratch that. Never mind, use the green folder.",
  "Use the red folder. Scratch that. Use the green folder?",
  "Do not send the note. Scratch that. Do send the note.",
  "Do not ship red boxes. Scratch that. Please ship blue boxes.",
  "Send the red folder. Scratch that. Delete the red folder.",
  "Use the red folder if ready. Scratch that. Use the blue folder if ready.",
  "Use the red folder. Scratch that. Use the blue folder. Send another.",
  "Do not send $10. Scratch that. Send $15.", "Change x_id to RED. Actually, change x_id to BLUE.",
  "Use the red folder. Scratch that. Use the red folder.",
  "She said, use the red folder. Scratch that. Use the blue folder.",
  "«Use the red folder. Scratch that. Use the blue folder.»",
  "Spell red. Scratch that. Spell blue.", "The phrase scratch that means stop.",
  "They said to meet at 2, actually 3.", "Let's meet at 2, actually 2.",
  "Let's meet at 2, actually 4, actually 6.", "Call me at 2, actually 5 if possible.",
  "Tell me the time at 3, actually 5.", "Meet me at two actually three dollars.",
])("keeps incomplete, literal, conflicting and protected speech in %s", source => {
  expect(suggestDictationEdit(source)).toBeNull();
});

it.each([
  ["Don't ship 50 units.\n Sorry, 15 units.", "en-quantity-repair", "Don't ship 15 units."],
  ["📝 Ready? Please print 40 copies. Make that,\r\n\t14 copies.", "en-quantity-repair", "📝 Ready? Please print 14 copies."],
  ["Meet me on Monday.\r\n I mean Friday at noon.", "en-weekday-repair", "Meet me on Friday at noon."],
  ["We should meet tomorrow.\n Actually, we should meet Friday.", "en-restart", "We should meet Friday."],
  ["📂 Ready? Use the red folder. Scratch that.\r\nUse the blue folder.", "en-restart", "📂 Ready? Use the blue folder."],
])("preserves the original span around a wrapped correction in %s", (source, rule, result) => {
  const edit = suggestDictationEdit(source)!;
  expect(edit?.rule).toBe(rule);
  expect(edit.before).toBe(source.slice(edit.start, edit.end));
  expect(applyDictationEdit(source, edit)).toBe(result);
  expect(applyDictationEdit(source.replace("\n", " "), edit)).toBeNull();
});

it.each([
  "Please print 40 copies.\n \nSorry, 14 copies.",
  "Please print 40 copies.\nSorry,\n14 copies.",
  "Please print 40 copies.\nSorry, 14 pages.",
  "Please print 40 copies.\nSorry, not 14 copies.",
  "She said. Print 40 copies.\nSorry, 14 copies.",
  "Meet me on Monday. I mean Friday\nat noon.",
  "Meet me at 930.\nSorry, 10.",
  "Use the red folder.\nScratch that. Use the blue folder or the green folder.",
  "Use the red folder.\nScratch that. Actually, use the blue folder.",
  "Do not send the note.\nActually, do send the note.",
  "I can send it.\nActually, I cannot send it.",
  "“Use the red folder.\nActually, use the blue folder.”",
])("declines a partial or ambiguous correction in %s", source => {
  expect(suggestDictationEdit(source)).toBeNull();
});
