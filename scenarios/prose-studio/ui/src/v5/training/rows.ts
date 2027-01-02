import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
export type Row = Record<string, unknown>;
export const bytes = (value: unknown) =>
  new TextEncoder().encode(JSON.stringify(value)).length;
export async function read(file: File) {
  const text = new TextDecoder("utf-8", { fatal: true }).decode(
    await file.arrayBuffer(),
  );
  if (text.includes("\0"))
    throw new Error(i18n.t(strings.studioTraining.binary));
  if (/\.jsonl$/i.test(file.name)) {
    return text
      .split(/\r?\n/)
      .filter((s) => s.trim())
      .map((line, i): Row => {
        let row: Row | null;
        try {
          row = JSON.parse(line) as Row | null;
        } catch {
          throw new Error(
            i18n.t(strings.studioTraining.invalidJSON) + String(i + 1),
          );
        }
        if (
          !row ||
          typeof row.text !== "string" ||
          typeof row.sourceKind !== "string" ||
          typeof row.sourceId !== "string" ||
          !row.sourceId
        )
          throw new Error(
            i18n.t(strings.studioTraining.lineNumber) +
              String(i + 1) +
              i18n.t(strings.studioTraining.missingFields),
          );
        return {
          ...row,
          title: row.title || row.sourceId,
          rights: "unknown",
          use: "exclude",
          localInference: false,
          evidence: "",
        };
      });
  }
  if (!/\.(txt|md)$/i.test(file.name))
    throw new Error(i18n.t(strings.studioTraining.chooseText));
  return [
    {
      title: file.name,
      text,
      sourceKind: "file",
      sourceId: file.name,
      use: "exclude",
    } satisfies Row,
  ];
}
