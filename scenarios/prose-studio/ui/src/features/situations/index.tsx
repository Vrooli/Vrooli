import { useState } from "react";
import {
  Plus,
  Check,
  Copy,
  BookOpen,
  LoaderCircle,
  PenLine,
  X,
} from "lucide-react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import type { Situation } from "../../api/studio";

export function SituationLibrary({
  situations,
  situation,
  edit,
  choose,
}: {
  situations: Situation[];
  situation: string;
  edit: (item: Situation) => void;
  choose: (id: string) => void;
}) {
  const { t } = useTranslation();
  const w = strings.workspace;
  const [query, setQuery] = useState("");
  const terms = query.toLocaleLowerCase().trim().split(/\s+/);
  const matches = situations.filter((item) => {
    const summary = [
      item.title,
      item.id,
      item.description,
      ...item.skills,
      ...item.examples,
    ]
      .join(" ")
      .toLocaleLowerCase();
    return terms.every((term) => summary.includes(term));
  });
  return (
    <div className="inspector-content">
      <p className="inspector-intro">
        {t(strings.workspace.aSituationBringsYourPurposeVoiceCraft)}{" "}
      </p>
      <button
        className="new-situation"
        onClick={() =>
          edit({
            title: "",
            description: "",
            instructions: "",
            skills: [],
            examples: [],
            sources: [],
          })
        }
      >
        <Plus size={16} /> {t(strings.workspace.createASituation)}{" "}
      </button>
      <button
        className="history-row"
        onClick={() => {
          choose("");
        }}
      >
        {t(strings.workspace.autoSelectFromMyBrief)}{" "}
      </button>
      <input
        className="situation-search"
        type="search"
        aria-label={t(w.searchSituations)}
        placeholder={t(w.searchSituations)}
        value={query}
        onChange={(e) => setQuery(e.target.value)}
      />
      {matches.length === 0 && <p role="status">{t(w.noMatchingSituations)}</p>}
      {matches.map((item) => (
        <div className="situation-item" key={item.id}>
          <button
            className={`situation-row ${situation === item.id ? "active" : ""}`}
            onClick={() => {
              choose(item.id ?? "");
            }}
          >
            <span className="situation-symbol">
              <BookOpen size={16} />
            </span>
            <span>
              <b>{item.title}</b>
              <small>{item.description || item.id}</small>
            </span>
            {situation === item.id && <Check size={15} />}
          </button>
          <button
            className="edit-situation"
            aria-label={t(w.editPlaybook) + " " + item.title}
            onClick={() => edit(item)}
          >
            <PenLine size={15} />
          </button>
          <button
            className="edit-situation"
            aria-label={t(w.copyPlaybook) + " " + item.title}
            title={t(w.copyPlaybook)}
            onClick={() =>
              edit({
                ...item,
                id: undefined,
                title: item.title + " · " + t(w.copyLabel),
                pinned: false,
              })
            }
          >
            <Copy size={15} />
          </button>
        </div>
      ))}
    </div>
  );
}

export function SituationDialog({
  initial,
  onClose,
  onSave,
}: {
  initial: Situation;
  onClose: () => void;
  onSave: (situation: Situation) => Promise<void>;
}) {
  const { t } = useTranslation();
  const [value, setValue] = useState(initial);
  const [saving, setSaving] = useState(false);
  const list = (text: string) => text.split("\n");
  return (
    <div
      className="dialog-backdrop"
      role="presentation"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <form
        className="situation-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="situation-dialog-title"
        onSubmit={(e) => {
          e.preventDefault();
          setSaving(true);
          void onSave({
            ...value,
            skills: value.skills.map((v) => v.trim()).filter(Boolean),
            examples: value.examples.map((v) => v.trim()).filter(Boolean),
          }).finally(() => setSaving(false));
        }}
      >
        <div className="dialog-heading">
          <div>
            <span className="eyebrow">
              {t(strings.workspace.situationLibrary)}
            </span>
            <h2 id="situation-dialog-title">
              {value.id
                ? value.title
                : t(strings.workspace.createAWritingSituation)}
            </h2>
          </div>
          <button
            type="button"
            className="icon-button"
            onClick={onClose}
            aria-label={t(strings.workspace.close)}
          >
            <X size={18} />
          </button>
        </div>
        <label>
          {t(strings.workspace.title)}{" "}
          <input
            required
            value={value.title}
            onChange={(e) => setValue({ ...value, title: e.target.value })}
            placeholder={t(strings.workspace.aWarmFirstNote)}
          />
        </label>
        <label>
          {t(strings.workspace.description)}{" "}
          <input
            value={value.description}
            onChange={(e) =>
              setValue({ ...value, description: e.target.value })
            }
            placeholder={t(strings.workspace.whenShouldThisSituationBeUsed)}
          />
        </label>
        <label>
          {t(strings.workspace.instructions)}{" "}
          <textarea
            required
            value={value.instructions}
            onChange={(e) =>
              setValue({ ...value, instructions: e.target.value })
            }
            rows={4}
            placeholder={t(
              strings.workspace.purposeAudienceToneAndWhatTheWriting,
            )}
          />
        </label>
        <label className="pin-situation">
          <input
            type="checkbox"
            checked={value.pinned ?? false}
            onChange={(e) => setValue({ ...value, pinned: e.target.checked })}
          />
          {t(strings.workspace.pinSituation)}
        </label>
        <label>
          {t(strings.workspace.documentProfile)}
          <select
            value={
              value.readerProfile ||
              (["resume", "cover-letter"].includes(value.id ?? "")
                ? value.id
                : "general")
            }
            onChange={(e) =>
              setValue({
                ...value,
                readerProfile: e.target.value as Situation["readerProfile"],
              })
            }
          >
            <option value="general">
              {t(strings.workspace.generalProfile)}
            </option>
            <option value="resume">
              {t(strings.workspace.professionalResume)}
            </option>
            <option value="cover-letter">
              {t(strings.workspace.letterProfile)}
            </option>
          </select>
        </label>
        <label>
          {t(strings.workspace.speakingPaceForTimedScripts)}{" "}
          <span>{t(strings.workspace.wordsPerMinuteOptional)}</span>
          <input
            type="number"
            min={1}
            max={400}
            value={value.wordsPerMinute ?? ""}
            onChange={(e) =>
              setValue({
                ...value,
                wordsPerMinute: Number(e.target.value) || undefined,
              })
            }
          />
        </label>
        <label>
          {t(strings.workspace.promptManagerSkills)}{" "}
          <span>{t(strings.workspace.oneIdPerLine)}</span>
          <textarea
            value={value.skills.join("\n")}
            onChange={(e) =>
              setValue({ ...value, skills: list(e.target.value) })
            }
            rows={3}
            placeholder={t(strings.workspace.writingStandards)}
          />
        </label>
        <label>
          {t(strings.workspace.examples)}{" "}
          <span>{t(strings.workspace.onePerLine)}</span>
          <textarea
            value={value.examples.join("\n")}
            onChange={(e) =>
              setValue({ ...value, examples: list(e.target.value) })
            }
            rows={3}
            placeholder={t(strings.workspace.pasteExampleLinesThatShowTheVoice)}
          />
        </label>
        <div className="dialog-actions">
          <button type="button" className="dialog-cancel" onClick={onClose}>
            {t(strings.workspace.cancel)}{" "}
          </button>
          <button className="dialog-save" disabled={saving}>
            {saving ? (
              <LoaderCircle size={16} className="spin" />
            ) : (
              <Check size={16} />
            )}{" "}
            {t(strings.workspace.saveSituation)}{" "}
          </button>
        </div>
      </form>
    </div>
  );
}
