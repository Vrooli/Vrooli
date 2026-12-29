import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { studioApi, type Situation } from "../../api/studio";
import { VoiceManager } from "../../features/voices";
import { desk, deskKeys, type Project } from "../desk";
import { piecePath } from "../library/shared";
import { Jump, Item } from "./Shared";

export function Voices() {
  const { t } = useTranslation();

  return (
    <>
      <p>
        {t(
          strings.studioSettings
            .keepExamplesRecurringPhrasesAndDirectionsTogether,
        )}{" "}
      </p>
      <VoiceManager />
      <Jump to="trial">{t(strings.studioSettings.compareAVoice)}</Jump>
    </>
  );
}
const blank: Situation = {
  title: "",
  description: "",
  instructions: "",
  skills: [],
  examples: [],
};
export function Situations() {
  const { t } = useTranslation();

  const client = useQueryClient();
  const [draft, edit] = useState<Situation>();
  const [filter, search] = useState("");
  const list = useQuery({
    queryKey: ["studio", "situations"],
    queryFn: studioApi.situations,
  });
  const save = useMutation({
    mutationFn: studioApi.saveSituation,
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ["studio", "situations"] });
      await client.invalidateQueries({ queryKey: ["settings", "situations"] });
      edit(undefined);
    },
  });
  if (draft)
    return (
      <form
        className="st-form"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate(draft);
        }}
      >
        <label>
          {t(strings.studioSettings.name)}{" "}
          <input
            required
            value={draft.title}
            onChange={(e) => edit({ ...draft, title: e.target.value })}
          />
        </label>
        <label>
          {t(strings.studioSettings.whenToUseThis)}{" "}
          <input
            value={draft.description}
            onChange={(e) => edit({ ...draft, description: e.target.value })}
          />
        </label>
        <label>
          {t(strings.studioSettings.writingInstructions)}{" "}
          <textarea
            required
            rows={6}
            value={draft.instructions}
            onChange={(e) => edit({ ...draft, instructions: e.target.value })}
          />
        </label>
        <label>
          {t(strings.studioSettings.examplesOnePerLine)}{" "}
          <textarea
            rows={4}
            value={draft.examples.join("\n")}
            onChange={(e) =>
              edit({ ...draft, examples: e.target.value.split("\n") })
            }
          />
        </label>
        <label>
          {t(strings.studioSettings.sourceReferencesOnePerLine)}{" "}
          <textarea
            value={draft.sources?.join("\n") ?? ""}
            onChange={(e) =>
              edit({ ...draft, sources: e.target.value.split("\n") })
            }
          />
        </label>
        <label>
          {t(strings.studioSettings.skillsSeparatedBySpaces)}{" "}
          <input
            value={draft.skills.join(" ")}
            onChange={(e) =>
              edit({ ...draft, skills: e.target.value.split(" ") })
            }
          />
        </label>
        <label>
          {t(strings.studioSettings.wordsPerMinute)}{" "}
          <input
            type="number"
            min={0}
            max={400}
            value={draft.wordsPerMinute ?? 0}
            onChange={(e) =>
              edit({ ...draft, wordsPerMinute: Number(e.target.value) })
            }
          />
        </label>
        {save.error && <p role="alert">{save.error.message}</p>}
        <button className="primary" disabled={save.isPending}>
          {t(strings.studioSettings.saveSituation)}{" "}
        </button>
        <button
          type="button"
          disabled={save.isPending}
          onClick={() => edit(undefined)}
        >
          {t(strings.studioSettings.cancel)}{" "}
        </button>
      </form>
    );
  return (
    <>
      <label>
        {t(strings.studioSettings.findASituation)}{" "}
        <input
          type="search"
          value={filter}
          onChange={(e) => search(e.target.value)}
        />
      </label>
      <button
        className="primary"
        onClick={() => {
          save.reset();
          edit(blank);
        }}
      >
        {t(strings.studioSettings.newSituation)}{" "}
      </button>
      {list.error && <p role="alert">{list.error.message}</p>}
      {save.isSuccess && (
        <p role="status">
          {t(strings.studioSettings.saved)} {save.data.title}
        </p>
      )}
      {list.data
        ?.filter((s) =>
          (s.title + " " + s.description)
            .toLowerCase()
            .includes(filter.toLowerCase()),
        )
        .map((s) => (
          <Item key={s.id} name={s.title} hint={s.description}>
            <button
              className="link"
              onClick={() => {
                save.reset();
                edit({ ...s, id: undefined, title: s.title + " copy" });
              }}
            >
              {t(strings.studioSettings.copy)}{" "}
            </button>
            <button
              className="outline"
              onClick={() => {
                save.reset();
                edit(s);
              }}
            >
              {t(strings.studioSettings.edit)}{" "}
            </button>
          </Item>
        ))}
    </>
  );
}
function Rhythm({ text }: { text: string }) {
  const { t } = useTranslation();

  const lengths = text
    .split(/[.!?。！？\n]+/)
    .map((s) => s.trim().split(/\s+/).filter(Boolean).length)
    .filter(Boolean);
  return lengths.length ? (
    <div className="quiet">
      {t(strings.studioSettings.wordsPerSentence)}{" "}
      {lengths.slice(0, 14).join(" / ")}
      {lengths.length > 14 ? " …" : ""}
    </div>
  ) : null;
}
export function Trial() {
  const { t } = useTranslation();

  const client = useQueryClient();
  const [voice, choose] = useState("");
  const [text, setText] = useState("");
  const [key, setKey] = useState(() => crypto.randomUUID());
  const list = useQuery({
    queryKey: ["studio", "voices"],
    queryFn: studioApi.voices,
  });
  const active = voice || list.data?.[0]?.key || "";
  const ref = useQuery({
    queryKey: ["studio", "voice", active],
    queryFn: () => studioApi.voice(active),
    enabled: !!active,
  });
  const sample = ref.data?.exemplars?.[0];
  const save = useMutation({
    mutationFn: async () => {
      const title = t(strings.studioSettings.voiceTrial) + active,
        format = "Field notes";
      const project = await desk<Project>(
        "/projects",
        "POST",
        { title, format, pieces: [{ title, format, text, voice: active }] },
        undefined,
        key,
      );
      await client.invalidateQueries({ queryKey: deskKeys.all });
      return project.pieces[0]?.id;
    },
  });
  return (
    <>
      <p>
        {t(
          strings.studioSettings
            .compareByEarBeforeTrainingAModelOnlyTheNewTakeIsS,
        )}{" "}
      </p>
      <label>
        {t(strings.studioSettings.reference)}{" "}
        <select
          value={active}
          onChange={(e) => {
            choose(e.target.value);
            setKey(crypto.randomUUID());
            save.reset();
          }}
        >
          {list.data?.map((v) => (
            <option key={v.key}>{v.key}</option>
          ))}
        </select>
      </label>
      {sample ? (
        <>
          <div className="st-sample">{sample}</div>
          <Rhythm text={sample} />
        </>
      ) : (
        <p>
          {t(strings.studioSettings.noExampleAvailableForThisVoice)}{" "}
          <Jump to="voices">{t(strings.studioSettings.editReferences)}</Jump>
        </p>
      )}
      <label>
        {t(strings.studioSettings.tryAnOpeningInThisRhythm)}{" "}
        <textarea
          rows={6}
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            setKey(crypto.randomUUID());
            save.reset();
          }}
        />
      </label>
      <Rhythm text={text} />
      {save.error && <p role="alert">{save.error.message}</p>}
      {save.data ? (
        <Link className="link" to={piecePath(save.data, "write")}>
          {t(strings.studioSettings.openSavedTake)}{" "}
        </Link>
      ) : (
        <button
          className="primary"
          disabled={!active || !text.trim() || save.isPending}
          onClick={() => save.mutate()}
        >
          {t(strings.studioSettings.saveAsNewTake)}{" "}
        </button>
      )}
    </>
  );
}
