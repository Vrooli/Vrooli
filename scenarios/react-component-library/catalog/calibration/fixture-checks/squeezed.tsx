/** Its label may break anywhere, so a squeezed row shrinks it to one letter per line. */
export function CalibrationSqueezedLabel({ label }: { label: string }) {
  return <span style={{ overflowWrap: "anywhere", wordBreak: "break-all" }}>{label}</span>;
}
