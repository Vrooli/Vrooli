import { useEffect, useId, useState, type ReactNode } from "react";
import {
  AppWindow,
  ArrowLeft,
  ArrowRight,
  Check,
  Clock3,
  Copy,
  Download,
  FolderOpen,
  Globe,
  LoaderCircle,
  Puzzle,
  RefreshCw,
  Send,
  ShieldCheck,
} from "lucide-react";
import { ChromeArt } from "./ChromeArt";
import "./chrome-guide.css";

const address = "chrome://extensions";
type Picker = (options: { mode: "readwrite" }) => Promise<FileSystemDirectoryHandle>;
type Files = "saving" | "saved" | "saveError" | "exists" | "packing" | "extract" | "downloadError";
type Step = "address" | "paste" | "folder" | "finish";
type CopyTarget = "copyAddress" | "copyFolder";
type Phrase =
  | CopyTarget
  | "install"
  | "openExtensions"
  | "check"
  | "notFound"
  | "copied"
  | "manual"
  | "back"
  | "next"
  | "opened"
  | "newTab"
  | "paste"
  | "folderReady"
  | "getFolder"
  | "finish"
  | "load"
  | "developer"
  | "unpacked"
  | "pasteFolder"
  | "pasteMac"
  | "chooseFolder"
  | "return"
  | "permissionHint"
  | "guide"
  | "reload"
  | "save"
  | "saveHint"
  | "storeHint"
  | "storeUpdate"
  | "saved"
  | "saving"
  | "exists"
  | "saveError";

interface InstallProps {
  t: (key: Phrase) => string;
  folder?: string;
  copy: (value: string) => Promise<boolean>;
  check?: () => Promise<boolean>;
  update?: boolean;
  disabled?: boolean;
  storeUrl?: string;
  zip?: {
    download: () => Promise<void>;
    label: string;
    hint: string;
    packing: string;
    extract: string;
    downloadError: string;
  };
}

export function ChromeInstall({ t, folder, copy, check, update, disabled, storeUrl, zip }: InstallProps) {
  const picker = (window as Window & { showDirectoryPicker?: Picker }).showDirectoryPicker;
  const [files, setFiles] = useState<Files>();
  const [step, setStep] = useState<Step>("address");
  const [manual, setManual] = useState<CopyTarget>();
  const [copied, setCopied] = useState<CopyTarget>();
  const [checking, setChecking] = useState(false);
  const [notFound, setNotFound] = useState(false);
  const preparing = files === "saving" || files === "packing";
  const store = Boolean(storeUrl);
  const storeAction = store && (
    <div className="vc-actions">
      <a
        className="vc-button"
        data-main
        href={storeUrl}
        target="_blank"
        rel="noopener noreferrer"
        aria-disabled={disabled || undefined}
      >
        <Download size={16} aria-hidden />
        {t("install")}
      </a>
    </div>
  );
  const path = store || files === "saved" || files === "extract" ? undefined : folder;
  const needFiles = !update && !path && files !== "saved" && files !== "extract";

  // Some Chrome windows signal only blur/focus when switching tabs.
  // A folder picker closing before the address was copied is not a step.
  useEffect(() => {
    if (step !== "paste") return;
    let left = false;
    const advance = () => {
      if (!document.hidden) setStep(path ? "folder" : "finish");
    };
    const leave = () => {
      left = true;
    };
    const resume = () => {
      if (left) advance();
    };
    window.addEventListener("blur", leave);
    window.addEventListener("focus", resume);
    document.addEventListener("visibilitychange", advance);
    return () => {
      window.removeEventListener("blur", leave);
      window.removeEventListener("focus", resume);
      document.removeEventListener("visibilitychange", advance);
    };
  }, [step, path]);

  async function save() {
    if (!picker) return;
    setFiles("saving");
    try {
      const parent = await picker.call(window, { mode: "readwrite" });
      const { saveChromeBridge } = await import("./files");
      setFiles(await saveChromeBridge(parent));
    } catch (error) {
      setFiles(error instanceof DOMException && error.name === "AbortError" ? undefined : "saveError");
    }
  }

  async function download() {
    if (!zip) return;
    setFiles("packing");
    try {
      await zip.download();
      setFiles("extract");
    } catch {
      setFiles("downloadError");
    }
  }

  async function verify() {
    if (!check) return;
    setChecking(true);
    try {
      setNotFound(!(await check()));
    } finally {
      setChecking(false);
    }
  }

  function move(next: Step) {
    setManual(undefined);
    setCopied(undefined);
    setNotFound(false);
    setStep(next);
  }

  function copyControl(target: CopyTarget, value: string, next: Step) {
    return (
      <div className="vc-copy">
        {manual === target ? (
          <>
            <code dir="ltr">{value}</code>
            <p role="status">{t("manual")}</p>
            <button type="button" className="vc-button" data-main disabled={disabled} onClick={() => move(next)}>
              {t("next")} <ArrowRight size={16} className="vc-arrow" aria-hidden />
            </button>
          </>
        ) : (
          <button
            type="button"
            className="vc-button"
            data-main
            disabled={disabled || preparing}
            aria-description={target === "copyAddress" ? address : undefined}
            onClick={async () => {
              if (!(await copy(value).catch(() => false))) return setManual(target);
              move(next);
              setCopied(target);
            }}
          >
            <Copy size={16} aria-hidden />
            {t(target)}
          </button>
        )}
      </div>
    );
  }

  const actions = !store && (
    <div className="vc-actions">
      {zip && files !== "extract" && (
        <button
          type="button"
          disabled={disabled || preparing}
          className="vc-button"
          data-main={needFiles}
          onClick={() => void download()}
        >
          <Download size={16} aria-hidden />
          {files === "packing" ? zip.packing : zip.label}
        </button>
      )}
      {picker && files !== "saved" && (!folder || !zip) && (
        <button
          type="button"
          disabled={disabled || preparing}
          className="vc-button"
          data-main={needFiles && !zip}
          onClick={() => void save()}
        >
          <FolderOpen size={16} aria-hidden />
          {t(files === "saving" ? "saving" : "save")}
        </button>
      )}
    </div>
  );
  const message =
    files === "saveError" || files === "exists"
      ? t(files)
      : files === "downloadError"
        ? zip?.downloadError
        : undefined;
  const back: Step = step === "finish" && path ? "folder" : "address";
  const scene =
    needFiles || step === "folder"
      ? "save"
      : step === "address"
        ? "address"
        : step === "paste"
          ? "developer"
          : "load";
  const heading =
    needFiles || step === "address"
      ? "install"
      : step === "paste"
        ? "newTab"
        : step === "folder"
          ? "folderReady"
          : "finish";
  return (
    <div className="vc-guide">
      {!update && <ChromeArt key={scene} scene={scene} developer={t("developer")} unpacked={t("unpacked")} />}
      {!update && (
        <div className="vc-heading" aria-live="polite">
          <h3>{t(heading)}</h3>
          {((step === "paste" && copied === "copyAddress") || (step === "finish" && copied === "copyFolder")) && (
            <span className="vc-copied">
              <Check size={16} aria-hidden />
              {t("copied")}
            </span>
          )}
        </div>
      )}
      {needFiles ? (
        <>
          <p>{store ? t("storeHint") : !picker && zip ? zip.hint : t("saveHint")}</p>
          {store ? storeAction : actions}
        </>
      ) : step === "address" ? (
        <>
          {files === "extract" && <p role="status">{zip?.extract}</p>}
          <p>{store ? t("storeUpdate") : t(update ? "reload" : "openExtensions")}</p>
          {update && path && !store && <code dir="ltr">{path}</code>}
          {store ? storeAction : copyControl("copyAddress", address, "paste")}
        </>
      ) : step === "paste" ? (
        <>
          <p>{t("paste")}</p>
          <button
            type="button"
            className="vc-button"
            data-main
            disabled={disabled}
            onClick={() => move(path ? "folder" : "finish")}
          >
            {t("opened")} <ArrowRight size={16} className="vc-arrow" aria-hidden />
          </button>
        </>
      ) : step === "folder" && path ? (
        <>
          <p>{t("getFolder")}</p>
          {copyControl("copyFolder", path, "finish")}
        </>
      ) : (
        <>
          <ol className="vc-steps">
            <li>{t("load")}</li>
            <li>
              {t(
                path
                  ? /Macintosh/.test(navigator.userAgent)
                    ? "pasteMac"
                    : "pasteFolder"
                  : files === "saved"
                    ? "saved"
                    : "chooseFolder",
              )}
            </li>
            <li>{t("return")}</li>
          </ol>
        </>
      )}
      {message && <p role="alert">{message}</p>}
      {!update && step === "address" && (
        <p className="vc-note">
          <ShieldCheck size={17} aria-hidden />
          {t("permissionHint")}
        </p>
      )}
      {notFound && <p role="status">{t("notFound")}</p>}
      <div className="vc-footer">
        {step !== "address" && (
          <button className="vc-button vc-quiet" type="button" disabled={disabled} onClick={() => move(back)}>
            <ArrowLeft size={16} className="vc-arrow" aria-hidden />
            {t("back")}
          </button>
        )}
        {check && (
          <button
            type="button"
            className="vc-button vc-quiet"
            disabled={disabled || preparing || checking}
            onClick={() => void verify()}
          >
            {checking ? <LoaderCircle size={16} aria-hidden /> : <RefreshCw size={15} aria-hidden />}
            {t("check")}
          </button>
        )}
        {!needFiles && step === "address" && actions}
        {needFiles && (
          <a
            target="_blank"
            rel="noopener noreferrer"
            href="https://developer.chrome.com/docs/extensions/get-started/tutorial/hello-world#load-unpacked"
          >
            {t("guide")}
          </a>
        )}
      </div>
    </div>
  );
}

interface ChooserProps {
  scene?: "ready" | "desktop" | "agent-tabs";
  title: string;
  lead?: string;
  startLabel: string;
  startHint: string;
  existingLabel: string;
  existingHint: string;
  onStart: () => void;
  onExisting: () => void;
  disabled?: boolean;
  offline?: boolean;
  offlineHint?: string;
  children?: ReactNode;
}

/** One shared Chrome choice view for Web Console and Device Control. */
export function ChromeChooser({
  scene = "ready",
  title,
  lead,
  startLabel,
  startHint,
  existingLabel,
  existingHint,
  onStart,
  onExisting,
  disabled,
  offline,
  offlineHint,
  children,
}: ChooserProps) {
  const unavailable = disabled || offline;
  const id = useId();
  const startId = id + "-start-hint";
  const existingId = id + "-existing-hint";
  return (
    <div className="vc-guide">
      <ChromeArt scene={scene} />
      <div className="vc-heading">
        <h3>{title}</h3>
      </div>
      {lead && <p>{lead}</p>}
      <div className="vc-choices">
        <button type="button" className="vc-choice" aria-label={startLabel} aria-describedby={startId}
          disabled={unavailable} onClick={onStart}>
          <span className="vc-choice-icon" aria-hidden="true"><AppWindow size={19} /></span>
          <span>
            <strong>{startLabel}</strong>
            <small id={startId}>{startHint}</small>
          </span>
        </button>
        <button type="button" className="vc-choice" aria-label={existingLabel} aria-describedby={existingId}
          disabled={unavailable} onClick={onExisting}>
          <span className="vc-choice-icon" aria-hidden="true"><Globe size={19} /></span>
          <span>
            <strong>{existingLabel}</strong>
            <small id={existingId}>{existingHint}</small>
          </span>
        </button>
      </div>
      {offline && offlineHint && <p className="vc-note">{offlineHint}</p>}
      {children}
    </div>
  );
}

interface AgentTabsProps {
  title: string;
  lead: string;
  steps: string[];
  privacy: string;
  actions?: ReactNode;
}

export function ChromeAgentTabs({ title, lead, steps, privacy, actions }: AgentTabsProps) {
  return (
    <div className="vc-agent-tabs">
      <h3>{title}</h3>
      <p>{lead}</p>
      <ol className="vc-steps">
        {steps.map((step, index) => <li key={index}>{step}</li>)}
      </ol>
      <p className="vc-note">
        <ShieldCheck size={17} aria-hidden />
        {privacy}
      </p>
      {actions && <div className="vc-actions">{actions}</div>}
    </div>
  );
}

export function ChromeTimer({ until, label }: { until: number; label: string }) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, []);
  const left = Math.max(0, Math.ceil((until - now) / 1000));
  return (
    <span role="timer" aria-label={label} className="vc-timer">
      <Clock3 size={16} aria-hidden />
      <bdi dir="ltr">
        {Math.floor(left / 60)}:{String(left % 60).padStart(2, "0")}
      </bdi>
    </span>
  );
}

type ShareKey =
  | "shareTitleExisting"
  | "shareTitleNew"
  | "shareStep1Existing"
  | "shareStep1New"
  | "shareStep2"
  | "shareStep3"
  | "shareStatus"
  | "sharePrivacy"
  | "expires";

interface ShareProps {
  t: (key: ShareKey) => string;
  until: number;
  variant?: "existing" | "new";
}

export function ChromeShare({ t, until, variant = "existing" }: ShareProps) {
  return (
    <div className="vc-guide">
      <ChromeArt scene="share" />
      <div className="vc-heading">
        <span className="vc-share-status" role="status">{t("shareStatus")}</span>
        <ChromeTimer until={until} label={t("expires")} />
      </div>
      <h3>{t(variant === "new" ? "shareTitleNew" : "shareTitleExisting")}</h3>
      <ol className="vc-steps vc-share-steps">
        <li>{t(variant === "new" ? "shareStep1New" : "shareStep1Existing")}</li>
        <li>
          <span>
            <Puzzle size={16} className="vc-puzzle" aria-hidden />
            {t("shareStep2")}
          </span>
        </li>
        <li>{t("shareStep3")}</li>
      </ol>
      <p className="vc-note">
        <ShieldCheck size={17} aria-hidden />
        {t("sharePrivacy")}
      </p>
    </div>
  );
}

export interface ChromeAgentPromptProps {
  title: string;
  lead: string;
  prompt: string;
  copyLabel: string;
  copiedLabel: string;
  handoffLabel?: string;
  onHandoff?: () => void;
  copy: (value: string) => Promise<boolean>;
  until?: number;
  timerLabel?: string;
}

/** A compact, copyable prompt that starts the agent after a tab is ready. */
export function ChromeAgentPrompt({
  title, lead, prompt, copyLabel, copiedLabel, handoffLabel, onHandoff, copy, until, timerLabel,
}: ChromeAgentPromptProps) {
  const [copied, setCopied] = useState(false);
  useEffect(() => { setCopied(false); }, [prompt]);
  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(false), 1800);
    return () => window.clearTimeout(timer);
  }, [copied]);
  return (
    <div className="vc-guide">
      <div className="vc-heading">
        <span className="vc-share-status" role="status">{title}</span>
        {until && timerLabel ? <ChromeTimer until={until} label={timerLabel} /> : null}
      </div>
      <p>{lead}</p>
      <div className="vc-prompt">
        <p className="vc-prompt-text" title={prompt}>{prompt}</p>
        <div className="vc-prompt-actions">
          <button
            type="button"
            className="vc-icon-button"
            data-copied={copied ? "true" : "false"}
            aria-label={copied ? copiedLabel : copyLabel}
            title={copied ? copiedLabel : copyLabel}
            onClick={() => { void copy(prompt).then(ok => { if (ok) setCopied(true); }).catch(() => undefined); }}
          >
            {copied ? <Check size={17} aria-hidden /> : <Copy size={17} aria-hidden />}
          </button>
          {onHandoff && handoffLabel && (
            <button type="button" className="vc-button" onClick={onHandoff}>
              <Send size={16} aria-hidden />
              {handoffLabel}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
