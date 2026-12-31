import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { Download, RefreshCw, X } from "lucide-react";
import { getRepoStats } from "../../lib/api-repo-stats";
import { openModalDialog } from "../../lib/openModalDialog";
import { StatsPoster } from "./StatsPoster";

async function downloadPoster(svg: SVGSVGElement, revision: string) {
  const source = new Blob([new XMLSerializer().serializeToString(svg)], { type: "image/svg+xml" });
  const url = URL.createObjectURL(source);
  try {
    const image = new Image();
    image.src = url;
    await image.decode();
    const canvas = document.createElement("canvas");
    canvas.width = image.naturalWidth * 3;
    canvas.height = image.naturalHeight * 3;
    const context = canvas.getContext("2d");
    if (!context) throw new Error("Canvas unavailable");
    context.drawImage(image, 0, 0, canvas.width, canvas.height);
    const png = await new Promise<Blob | null>(resolve => canvas.toBlob(resolve));
    if (!png) throw new Error("PNG unavailable");
    const link = document.createElement("a");
    link.href = URL.createObjectURL(png);
    link.download = `repository-${revision.slice(0, 9)}.png`;
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(link.href), 30000);
  } finally {
    URL.revokeObjectURL(url);
  }
}

interface Props {
  repoId: string;
  name: string;
  revision?: string;
  onClose: () => void;
}

const action = "inline-flex min-h-10 items-center justify-center gap-2 rounded-lg px-2.5 hover:bg-slate-700 disabled:opacity-50";

export default function RepositoryStats({ repoId, name, revision, onClose }: Props) {
  const poster = useRef<SVGSVGElement>(null);
  const portrait = useMediaQuery("(max-width: 700px)");
  const [exportFailed, setExportFailed] = useState(false);
  const { data, dataUpdatedAt, isFetching, isError, refetch } = useQuery({
    queryKey: ["repository-stats", repoId, revision],
    queryFn: ({ signal }) => getRepoStats(repoId, signal),
    staleTime: 5 * 60 * 1000,
    refetchOnWindowFocus: false,
    retry: false,
  });

  return (
    <dialog ref={openModalDialog} onClose={onClose} aria-labelledby="stats-heading"
      onKeyDown={event => event.stopPropagation()}
      className="m-auto max-h-[94dvh] w-[960px] max-w-[96vw] overflow-y-auto overscroll-contain rounded-2xl border border-slate-700 bg-slate-900 p-0 text-sm text-slate-100 shadow-2xl backdrop:bg-slate-950/85">
      <header className="sticky top-0 flex items-center gap-1 border-b border-slate-700 bg-slate-900 px-2 py-2 sm:px-5">
        <h2 id="stats-heading" className="mr-auto font-semibold">Repository stats</h2>
        <button className={action} disabled={isFetching} onClick={() => void refetch()} aria-label="Refresh stats">
          <RefreshCw size={16} className={isFetching ? "animate-spin" : ""} />
        </button>
        {data && <button className={action + " text-cyan-200"} onClick={() => {
          setExportFailed(false);
          if (poster.current) void downloadPoster(poster.current, data.revision).catch(() => setExportFailed(true));
        }} aria-label="Download PNG"><Download size={17} /> PNG</button>}
        <button className={action} aria-label="Close repository stats" onClick={event => event.currentTarget.closest("dialog")?.close()}>
          <X size={19} />
        </button>
      </header>
      {exportFailed && <p role="alert" className="p-4">Couldn’t save the image. Try downloading again.</p>}
      {isError && <p role="alert" className="p-6">
        {data ? "Refresh failed. Showing the previous snapshot." : "Couldn’t read the repository. Check that it has a commit and refresh."}
      </p>}
      {!data && isFetching && <p role="status" className="p-12 text-center">Counting source lines and weekly commits…</p>}
      {data && <>
        <StatsPoster stats={data} name={name} portrait={portrait} posterRef={poster}
          date={new Date(dataUpdatedAt).toISOString().slice(0, 10)} />
        <details className="border-t border-slate-700 px-5 py-4 text-slate-300">
          <summary className="cursor-pointer">All languages and counting method</summary>
          <p className="my-4">
            Counted at {new Date(dataUpdatedAt).toLocaleString()} from committed source, including tests.
            The count skips blank and comment-only lines, documentation, binaries, symlinks, files over 16 MiB
            and recognized generated, build and vendored files. Each percentage shows a share of source lines.
            Weeks start Monday in UTC and include the current partial week.
          </p>
          <table className="w-full text-right tabular-nums">
            <thead><tr><th className="text-left">Language</th><th>Files</th><th>Lines of code</th></tr></thead>
            <tbody>{data.languages.map(item => (
              <tr key={item.language} className="border-t border-slate-800">
                <th className="py-1.5 text-left font-normal">{item.language}</th>
                <td>{item.files.toLocaleString()}</td><td>{item.lines.toLocaleString()}</td>
              </tr>
            ))}</tbody>
          </table>
        </details>
      </>}
    </dialog>
  );
}
