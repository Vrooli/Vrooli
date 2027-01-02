import { useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Waiting } from "./feedback";
import { FileUp } from "lucide-react";
import { request } from "./shops";

import { usePackageReport, type Shop, type Report } from "./usePackageReport";
interface Props {
  app: string;
  shop: Shop;
  version?: string;
  onReview?: () => void;
}

const fields = new Set([
  "schema",
  "app",
  "shop",
  "version",
  "status",
  "file",
  "architecture",
  "bytes",
  "sha256",
  "identity",
  "checks",
  "created_at",
]);
const labels: Record<string, string> = {
  pe_x64: "Windows executable",
  store_assets: "Store logos",
  makeappx: "MSIX packaging",
  bundle_identity: "Bundle identity",
  arm64: "Apple silicon",
  developer_id: "Developer ID signature",
  hardened_runtime: "Hardened runtime",
  stapled: "Notarization ticket",
  gatekeeper: "Gatekeeper",
};

function readFile(file: File) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === "string") resolve(reader.result);
      else reject(new Error("Expected text."));
    };
    reader.onerror = () => reject(new Error("Couldn’t read the report."));
    reader.readAsText(file);
  });
}

async function preview(file: File, target: Props): Promise<Report> {
  if (file.size > 8192)
    throw new Error("Choose the small JSON report from the build.");
  let data: unknown;
  try {
    data = JSON.parse(await readFile(file));
  } catch {
    throw new Error("Choose a readable JSON report.");
  }
  if (!isReport(data)) throw new Error("This isn’t a desktop package report.");
  if (
    data.app !== target.app ||
    data.shop !== target.shop ||
    (target.version && target.version !== data.version)
  )
    throw new Error("This report belongs to another app, shop or version.");
  return data;
}

function isRecord(input: unknown): input is Record<string, unknown> {
  return typeof input === "object" && input !== null && !Array.isArray(input);
}
function isRefusal(data: Record<string, unknown>) {
  const required = [
    "bundle_identity",
    "arm64",
    "developer_id",
    "hardened_runtime",
  ];
  return (
    data.status === "gatekeeper_refused" &&
    data.shop === "mac" &&
    data.file === "main-executable" &&
    [required, [...required, "stapled"]].some(
      (checks) => JSON.stringify(data.checks) === JSON.stringify(checks),
    )
  );
}
function isReport(data: unknown): data is Report {
  return !(
    !isRecord(data) ||
    typeof data.app !== "string" ||
    (data.shop !== "win" && data.shop !== "mac") ||
    typeof data.bytes !== "number" ||
    data.schema !== "vrooli.desktop-package.v1" ||
    (data.status !== "local_only" && !isRefusal(data)) ||
    Object.keys(data).some((key) => !fields.has(key)) ||
    Object.keys(data).length !== fields.size ||
    typeof data.version !== "string" ||
    !/^\d+\.\d+\.\d+$/.test(data.version) ||
    typeof data.identity !== "string" ||
    !/^[-.a-z0-9]{3,255}$/i.test(data.identity) ||
    !Number.isSafeInteger(data.bytes) ||
    data.bytes <= 0 ||
    typeof data.sha256 !== "string" ||
    !/^[a-f0-9]{64}$/.test(data.sha256) ||
    typeof data.created_at !== "string" ||
    Number.isNaN(Date.parse(data.created_at)) ||
    !Array.isArray(data.checks) ||
    data.checks.some(
      (key: unknown) =>
        typeof key !== "string" ||
        !Object.prototype.hasOwnProperty.call(labels, key),
    ) ||
    (data.status === "local_only" &&
      data.file !== (data.shop === "win" ? "package.msix" : "package.zip")) ||
    data.architecture !== (data.shop === "win" ? "x64" : "arm64")
  );
}

export function StorePackage(props: Props) {
  const { app, shop, version } = props;
  const input = useRef<HTMLInputElement>(null);
  const client = useQueryClient();
  const [pending, setPending] = useState<Report>();
  const [problem, setProblem] = useState("");
  const { path, packageKey, query } = usePackageReport(app, shop, version);
  const save = useMutation({
    mutationFn: (report: Report) =>
      request<Report>(path(report.version), report),
    retry: false,
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: packageKey });
      setPending(undefined);
    },
  });
  const read = useMutation({
    mutationFn: (file: File) => preview(file, props),
    retry: false,
    onSuccess: (report) => setPending(report),
    onError: (error) => setProblem(error.message),
  });
  const report =
    pending ??
    (!query.isError && query.data?.status !== "unverified"
      ? query.data
      : undefined);
  const refused = report?.status === "gatekeeper_refused";
  return (
    <section
      id="desktop-package"
      tabIndex={-1}
      aria-label="Desktop package"
      className="package-report"
    >
      <h2>
        {shop === "win"
          ? "Microsoft Store package"
          : refused
            ? "Gatekeeper refused the local build"
            : "Mac download"}
      </h2>
      {report ? (
        <>
          <p role="status">
            {pending ? "Review before importing" : "Local report"} ·{" "}
            {report.version} · {report.architecture} ·{" "}
            {report.bytes.toLocaleString()} bytes
          </p>
          {refused && (
            <>
              <p>
                {report.checks.includes("stapled")
                  ? "The ticket was attached. Check the app’s signing identity and Gatekeeper assessment on the build Mac."
                  : "The build did not confirm a notarization ticket. Check Apple’s notarization result and attach the approved ticket."}
              </p>
              <p>
                Run packaging again and import the new report. No ZIP was
                produced. The fingerprint identifies the main executable.
              </p>
            </>
          )}
          <details open={!!pending}>
            <summary>Package checks</summary>
            <dl className="terms">
              <div>
                <dt>Package identity</dt>
                <dd style={{ overflowWrap: "anywhere" }}>{report.identity}</dd>
              </div>
              <div>
                <dt>Reported checks</dt>
                <dd>{report.checks.map((k) => labels[k]).join(", ")}</dd>
              </div>
              <div>
                <dt>SHA-256</dt>
                <dd style={{ overflowWrap: "anywhere", minWidth: 0 }}>
                  {report.sha256}
                </dd>
              </div>
              <div>
                <dt>Checked</dt>
                <dd>{new Date(report.created_at).toLocaleString()}</dd>
              </div>
            </dl>
          </details>
        </>
      ) : query.isPending ? (
        <Waiting>Checking package history…</Waiting>
      ) : (
        !query.error && (
          <p>
            No package report yet. Choose receipt.json
            {shop === "mac" && " or refusal.json"} from the desktop build.
          </p>
        )
      )}
      <p className="mut">
        {shop === "win"
          ? "Use Partner Center for MSIX submission. Check the Store installation on a fresh PC."
          : "A fresh Mac still needs to open the public download."}
      </p>
      {save.isSuccess && (
        <p role="status">
          {query.isError
            ? "Imported. Refresh package history to check the current report."
            : report?.sha256 === save.data.sha256
              ? "Report imported. It stays local to this workspace."
              : "Report imported. A newer result is still shown."}
        </p>
      )}
      {query.error && (
        <p role="alert">
          Couldn’t read package history.{" "}
          <button className="lnk" onClick={() => void query.refetch()}>
            Try again
          </button>
        </p>
      )}
      {(problem || save.error) && (
        <p role="alert">{problem || save.error?.message}</p>
      )}
      <input
        type="file"
        accept=".json,application/json"
        ref={input}
        hidden
        aria-label="Desktop package report"
        onChange={(e) => {
          const file = e.currentTarget.files?.[0];
          e.currentTarget.value = "";
          if (file) {
            save.reset();
            setPending(undefined);
            setProblem("");
            read.mutate(file);
          }
        }}
      />
      <div className="row">
        {props.onReview && report && !pending && (
          <button className="b pri" onClick={props.onReview}>
            Back to store review ↑
          </button>
        )}
        {pending ? (
          <>
            <button
              className="b pri"
              disabled={save.isPending}
              onClick={() => save.mutate(pending)}
            >
              {save.isPending ? (
                <Waiting since={save.submittedAt}>Importing report…</Waiting>
              ) : (
                "Import report"
              )}
            </button>
            <button
              className="b"
              disabled={save.isPending}
              onClick={() => {
                save.reset();
                setPending(undefined);
              }}
            >
              Cancel
            </button>
          </>
        ) : (
          <button
            className="b"
            disabled={read.isPending}
            onClick={() => input.current?.click()}
          >
            <FileUp size={18} />
            {read.isPending ? "Reading report…" : "Choose report"}
          </button>
        )}
      </div>
    </section>
  );
}
