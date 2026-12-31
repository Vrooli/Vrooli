"use strict";
const mdOf = (b) => {
  const lk = Object.keys(b.lock).filter((k) => b.lock[k]);
  return `# ${b.name}

> ${b.line || "(one line missing)"}

${isDraft(b) ? (b.ver ? "Draft based on version " + b.ver : "Draft") : "Version " + b.ver}. Managed by Brand Manager. Edit the original in the library.

## Voice
${b.voice.say || "Not written yet."}
${b.voice.words?.length ? "Words that fit: " + b.voice.words.join(", ") + ".\n" : ""}${b.voice.yes ? `Yes: "${b.voice.yes}"\nNo: "${b.voice.no}"\n` : ""}
## Colours
${b.cols.map((x) => `- ${x.n} ${x.h}: ${x.r.toLowerCase()}`).join("\n") || "None yet."}

## Type
- Headings: ${FACES[b.type.h]}
- Text: ${FACES[b.type.b]}

## Logo
${
  look(b)
    ? `- Use logo/icon.png on its own.
- Use logo/symbol.png only over a brand colour.
- At 32 px and under, use the files made for that size.
- Keep a quarter of the symbol's width clear all round.
- Never stretch, tilt or recolour it.`
    : "No logo has been chosen yet."
}

${
  b.m?.layers?.length
    ? `## Layers, bottom to top
- Background
${b.m.layers
  .filter((l) => !l.hide)
  .map((l) => "- " + l.name)
  .join("\n")}
Move or recolour a layer only in Brand Manager.

`
    : ""
}## You may change
Page layout, pictures, and any wording not locked.

## Ask first
Name, logo${lk.length ? ", " + lk.join(", ") : ""}.
`;
};
const tokOf = (b) =>
  JSON.stringify(
    {
      $description: `${b.name}, ${isDraft(b) ? "draft" : "version " + b.ver}`,
      color: Object.fromEntries(
        b.cols.map((c) => [
          c.n.toLowerCase().replace(/[^a-z0-9]+/g, "-"),
          {
            $type: "color",
            $value: {
              colorSpace: "srgb",
              components: Engine.rgb(c.h).map((v) => +(v / 255).toFixed(4)),
              hex: c.h,
            },
            $description: c.r,
          },
        ]),
      ),
      font: {
        heading: { $type: "fontFamily", $value: FACES[b.type.h] },
        body: { $type: "fontFamily", $value: FACES[b.type.b] },
      },
    },
    null,
    2,
  );
