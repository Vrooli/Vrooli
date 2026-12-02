// Diff line for classic diff mode (no syntax highlighting on diff lines)
export function DiffLine({ line, lineNumber }: { line: string; lineNumber?: number }) {
  const isAddition = line.startsWith("+") && !line.startsWith("+++");
  const isDeletion = line.startsWith("-") && !line.startsWith("---");
  const isHeader = line.startsWith("@@");
  const isContext = !isAddition && !isDeletion && !isHeader;

  let bgColor = "";
  let textColor = "text-slate-300";
  let lineNumColor = "text-slate-600";

  if (isAddition) {
    bgColor = "bg-emerald-950/30";
    textColor = "text-emerald-300";
    lineNumColor = "text-emerald-700";
  } else if (isDeletion) {
    bgColor = "bg-red-950/30";
    textColor = "text-red-300";
    lineNumColor = "text-red-700";
  } else if (isHeader) {
    bgColor = "bg-blue-950/30";
    textColor = "text-blue-400";
    lineNumColor = "text-blue-700";
  }

  return (
    <div className={`flex font-mono ${bgColor}`} style={{ fontSize: "var(--code-font-size, 12px)" }} data-testid="diff-line">
      {lineNumber !== undefined && (
        <span
          className={`w-12 flex-shrink-0 px-2 py-0.5 text-right select-none border-r border-slate-800 ${lineNumColor}`}
        >
          {isContext ? lineNumber : ""}
        </span>
      )}
      <pre className={`flex-1 px-3 py-0.5 whitespace-pre ${textColor}`}>
        {line || " "}
      </pre>
    </div>
  );
}
