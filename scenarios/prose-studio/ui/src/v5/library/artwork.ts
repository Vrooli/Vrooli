export const shapes: Record<string, string> = {
  auto: "Follow format",
  book: "Hardcover",
  news: "Newspaper",
  mag: "Magazine",
  mail: "Envelope",
  field: "Field notebook",
  file: "Loose pages",
  script: "Screenplay",
  poem: "Poem",
  folder: "Folder",
};
export const motifs = [
  "Automatic",
  "Harbor",
  "Night train",
  "Blueprint",
  "Ridgeline",
  "Orbits",
  "City lights",
  "Initial",
];
export const palettes = [
  "Automatic",
  "Original",
  "Pine",
  "Iris",
  "Amber",
  "Rose",
  "Slate",
];
const formats: Record<string, string> = {
  novel: "book",
  chapter: "book",
  essay: "mag",
  "technical-article": "mag",
  "research-essay": "mag",
  "decision-memo": "file",
  "decision memo": "file",
  "social-post": "field",
  "social post": "field",
  "launch-video": "script",
  "educational-video": "script",
  "ai-ugc": "script",
  "directory-page": "news",
  "landing-page": "news",
  devlog: "field",
  workbook: "book",
  guide: "book",
  slides: "folder",
  book: "book",
  newsletter: "news",
  email: "mail",
  letter: "mail",
  "cover letter": "mail",
  "field notes": "field",
  note: "field",
  script: "script",
  poem: "poem",
  article: "mag",
  proposal: "folder",
};
export function readArtwork(artwork = "") {
  const [shape, motif, dye] = artwork.split(":");
  return {
    shape: shape && Object.hasOwnProperty.call(shapes, shape) ? shape : "auto",
    motif: motifs[Number(motif)] ? Number(motif) : 0,
    dye: palettes[Number(dye)] ? Number(dye) : 0,
  };
}
export function design(name: string, format: string, artwork?: string) {
  const { shape, motif, dye } = readArtwork(artwork);
  const kind =
    shape === "auto" ? (formats[format.toLowerCase()] ?? "file") : shape;
  const seed = Array.from(name).reduce(
    (n, c) => Math.imul(n ^ (c.codePointAt(0) ?? 0), 16777619) >>> 0,
    2166136261,
  );
  const choice =
    motif ||
    (/murder|detective|mystery|noir|train/i.test(name)
      ? 2
      : /software|programming|coding|guide|code|data|technical/i.test(name)
        ? 3
        : /house|bill|council|policy|city/i.test(name)
          ? 6
          : /sea|island|port|coast|bay|ferry|ocean|lake|salt/i.test(name)
            ? 1
            : /mountain|ridge|forest|trail|peak/i.test(name)
              ? 4
              : 4 + (seed % 4));
  const rotation =
    [0, 81, -72, 32, -23, 161][dye - 1] ??
    [0, 15, -23, 46, 86, -74, -117, -162, 182][(seed >>> 2) % 9];
  return { kind, choice, rotation, illustrated: !!motif };
}
