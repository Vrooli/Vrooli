import { useEffect, useRef, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { ArrowLeft, FileText, Volume2 } from "lucide-react";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { getStudioFile } from "./studioFileStore";
import { SPEAK_TEXT_KEY, formatBytes } from "./studioState";

const TEXT_LIKE = /\.(txt|md|markdown|json|csv|rtf|odt)$/i;

export function StudioDocumentPage() {
  const { t } = useTranslation();
  const { id } = useParams<{ id: string }>();
  const navigate = useNavigate();
  const [state, setState] = useState<"loading" | "missing" | "ready">("loading");
  const [file, setFile] = useState<File | null>(null);
  const [text, setText] = useState<string>("");
  const [previewUrl, setPreviewUrl] = useState<string>("");
  const previewRef = useRef<string>("");
  const aliveRef = useRef(true);

  useEffect(() => {
    aliveRef.current = true;
    const isAlive = () => aliveRef.current;
    async function load() {
      if (!id) {
        setState("missing");
        return;
      }
      const found = await getStudioFile(id);
      if (!isAlive()) return;
      if (!found) {
        setState("missing");
        return;
      }
      setFile(found);
      setState("ready");
      const isText = found.type.startsWith("text/") || TEXT_LIKE.test(found.name);
      if (isText && found.size <= 512_000) {
        try {
          const content = await found.text();
          if (isAlive()) setText(content);
        } catch {
          if (isAlive()) setText("");
        }
      }
      if (found.type === "application/pdf" || /\.pdf$/i.test(found.name)) {
        if (previewRef.current) URL.revokeObjectURL(previewRef.current);
        const url = URL.createObjectURL(found);
        previewRef.current = url;
        if (isAlive()) setPreviewUrl(url);
      }
    }
    void load();
    return () => {
      aliveRef.current = false;
      if (previewRef.current) URL.revokeObjectURL(previewRef.current);
    };
  }, [id]);

  const readAloud = () => {
    if (!text.trim()) return;
    try {
      window.localStorage.setItem(SPEAK_TEXT_KEY, text.slice(0, 20_000));
    } catch {
      /* ignore */
    }
    navigate("/studio/speak");
  };

  return (
    <div className="st-job-page">
      <div>
        <Link to="/" className="st-nav-link" style={{ paddingLeft: 0, marginLeft: -4 }}>
          <ArrowLeft size={16} aria-hidden="true" /> {t(strings.studio.common.allJobs)}
        </Link>
        <p className="st-eyebrow" style={{ marginTop: 12 }}>{t(strings.studio.batch.documentTitle)}</p>
        <h1 className="st-title">{file ? file.name : t(strings.studio.batch.documentTitle)}</h1>
        {file ? <p className="st-subtitle">{formatBytes(file.size)}</p> : null}
      </div>
      <div className="st-workspace" data-testid="workspace-document">
        {state === "loading" ? <p className="st-note" role="status">{t(strings.studio.batch.documentLoading)}</p> : null}
        {state === "missing" ? <p className="st-note st-note--warn" role="status">{t(strings.studio.batch.documentMissing)}</p> : null}
        {state === "ready" && file ? (
          <>
            {text ? (
              <div className="st-result" data-testid="document-text">
                <h2 className="st-result-title"><FileText size={16} aria-hidden="true" style={{ verticalAlign: "middle", marginRight: 6 }} />{t(strings.studio.batch.documentTitle)}</h2>
                <pre className="st-document-text">{text.slice(0, 12_000)}</pre>
                <div className="st-row">
                  <button type="button" className="st-btn" onClick={readAloud}>
                    <Volume2 size={16} aria-hidden="true" /> {t(strings.studio.batch.documentReadAloud)}
                  </button>
                </div>
              </div>
            ) : null}
            {previewUrl ? (
              <iframe className="st-document-frame" src={previewUrl} title={t(strings.studio.batch.documentPreviewTitle)} />
            ) : null}
            {!text && !previewUrl ? (
              <p className="st-note">{t(strings.studio.batch.documentUnsupported)}</p>
            ) : null}
            {previewUrl ? (
              <div className="st-row">
                <a href={previewUrl} target="_blank" rel="noreferrer" className="st-btn st-btn--secondary">
                  {t(strings.studio.batch.documentOpen)}
                </a>
              </div>
            ) : null}
          </>
        ) : null}
      </div>
      <div className="st-foot">
        <Link to="/" className="st-link">{t(strings.studio.batch.documentBack)}</Link>
      </div>
    </div>
  );
}
