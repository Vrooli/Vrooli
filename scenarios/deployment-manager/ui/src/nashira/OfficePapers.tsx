import { useEffect, useRef, useState } from "react";
import {
  BadgeCheck,
  Building2,
  Check,
  FileBadge,
  Globe,
  Landmark,
  PenLine,
  Store,
  X,
} from "lucide-react";
import { type Paper } from "./officeState";

const paperIcons: Record<string, typeof Globe> = {
  site: Globe,
  biz: Building2,
  bank: Landmark,
  signature: PenLine,
  "Developer ID": BadgeCheck,
  "Partner Center": Store,
};
export function Seal({ id }: { id: string }) {
  const Icon = paperIcons[id] ?? FileBadge;
  return (
    <span className="seal">
      <Icon size={26} />
    </span>
  );
}
const providers = new Map([
  [
    "biz",
    [
      "Find or request a D‑U‑N‑S Number",
      "https://www.dnb.com/duns/get-a-duns.html",
    ],
  ],
  [
    "Apple Developer Program",
    ["Check Apple enrollment", "https://developer.apple.com/programs/enroll/"],
  ],
  [
    "Chrome Web Store developer",
    [
      "Register with Chrome",
      "https://developer.chrome.com/docs/webstore/register",
    ],
  ],
  [
    "Partner Center",
    [
      "Register with Microsoft",
      "https://developer.microsoft.com/en-us/microsoft-store/register/",
    ],
  ],
  [
    "Google Play Console",
    [
      "Check Play Console registration",
      "https://support.google.com/googleplay/android-developer/answer/6112435",
    ],
  ],
  [
    "applepay",
    [
      "Check Apple agreements",
      "https://developer.apple.com/help/app-store-connect/manage-agreements/sign-and-update-agreements/",
    ],
  ],
  [
    "googlepay",
    [
      "Check Google payments",
      "https://support.google.com/googleplay/android-developer/answer/7161426",
    ],
  ],
  [
    "Developer ID",
    ["Check your Mac certificate", "https://developer.apple.com/developer-id/"],
  ],
]);
export function PaperCard({
  paper,
  shops,
  save,
  busy,
}: {
  paper: Paper;
  shops: string;
  save: (edit: {
    kind: "paper";
    id: string;
    record: { status: string; ends: string };
  }) => void;
  busy: boolean;
}) {
  const [status, setStatus] = useState(
    paper.state === "waiting" || paper.state === "missing" ? paper.state : "ok",
  );
  const [ends, setEnds] = useState(paper.ends);
  const provider = providers.get(paper.id);
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        save({
          kind: "paper",
          id: paper.id,
          record: { status, ends: status === "ok" ? ends : "" },
        });
      }}
    >
      <p>
        For {shops}. {paper.blocked_by && <>Waiting for {paper.blocked_by}. </>}
        {paper.id === "signature"
          ? "Direct Windows downloads may need a signature."
          : "Missing or expired papers block new openings that need them."}
      </p>
      <ol className="line tl">
        <li className="now">
          <b>
            {provider ? (
              <a href={provider[1]} target="_blank" rel="noreferrer">
                {provider[0]} ↗
              </a>
            ) : (
              "Check with the provider"
            )}
          </b>
          <small>
            Only you can sign, pay or renew.
            {paper.state === "waiting"
              ? paper.due
                ? " Check progress now."
                : paper.follow_up && " Check again on " + paper.follow_up + "."
              : paper.estimate_days && (
                  <>
                    {" "}
                    Allow about {paper.estimate_days}{" "}
                    {paper.estimate_days === 1 ? "day" : "days"}.
                  </>
                )}
          </small>
        </li>
        <li>
          <b>Record what you checked</b>
          <small>Keep keys, tax forms and bank details out of Nashira.</small>
        </li>
      </ol>
      <label className="field">
        <span>Status</span>
        <select value={status} onChange={(e) => setStatus(e.target.value)}>
          <option value="ok">In place</option>
          <option value="waiting">On its way</option>
          <option value="missing">Missing</option>
        </select>
      </label>
      {status === "ok" && (
        <label className="field">
          <span>Ends on · leave blank if it doesn’t expire</span>
          <input
            type="date"
            value={ends}
            onChange={(e) => setEnds(e.target.value)}
          />
        </label>
      )}
      <button className="b pri" disabled={busy}>
        <Check size={18} />
        Save paper
      </button>
    </form>
  );
}
export function PaperDialog({
  paper,
  close,
  children,
}: {
  paper: Paper;
  close: () => void;
  children: React.ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const d = ref.current;
    d?.showModal();
    return () => d?.close();
  }, []);
  return (
    <dialog
      className="sheet office-dialog"
      aria-label={paper.name}
      ref={ref}
      onCancel={close}
    >
      <button className="x" aria-label="Close" onClick={close}>
        <X />
      </button>
      <Seal id={paper.id} />
      <h2>{paper.name}</h2>
      {children}
    </dialog>
  );
}
