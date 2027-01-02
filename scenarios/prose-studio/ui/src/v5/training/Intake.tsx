import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { desk, type Piece, type Projects } from "../desk";
import { url, useAction, type Corpus } from "./api";
import { Collector } from "./Collector";
import { Notice } from "./common";
import { ImportFiles } from "./ImportFiles";
import { SampleEditor } from "./SampleEditor";
export function Intake({ c, collect }: { c: Corpus; collect: boolean }) {
  const { t } = useTranslation();

  const navigate = useNavigate();
  const [paste, setPaste] = useState(false);

  const [draft, setDraft] = useState<Piece>();
  const [selected, setSelected] = useState("");
  const action = useAction();
  if (collect) return <Collector c={c} />;
  if (paste || draft)
    return (
      <SampleEditor
        c={c}
        draft={draft}
        done={() => {
          void navigate(url(c));
        }}
      />
    );
  return (
    <div className="tr-two">
      <section>
        <h2>{t(strings.studioTraining.addSamples)}</h2>
        <DraftPicker selected={selected} setSelected={setSelected} />{" "}
        <button
          className="primary"
          disabled={!selected || action.busy}
          onClick={() =>
            action.run(async () =>
              setDraft(
                await desk<Piece>("/pieces/" + encodeURIComponent(selected)),
              ),
            )
          }
        >
          {t(strings.studioTraining.reviewACopy)}{" "}
        </button>
        <Notice error={action.error} />{" "}
        <p className="quiet">
          {t(
            strings.studioTraining
              .onlyTheVisibleDraftIsCopiedNotesFactsOtherVersion,
          )}{" "}
        </p>
        <button className="outline" onClick={() => setPaste(true)}>
          {t(strings.studioTraining.pasteAPassage)}{" "}
        </button>
        <Link to={url(c)}>{t(strings.studioTraining.samples2)}</Link>
      </section>
      <ImportFiles c={c} />
    </div>
  );
}
export function DraftPicker({
  selected,
  setSelected,
}: {
  selected: string;
  setSelected: (s: string) => void;
}) {
  const { t } = useTranslation();
  const [search, setSearch] = useState("");
  const projects = useQuery({
    queryKey: ["draft-picker", search],
    queryFn: () =>
      desk<Projects>("/projects?limit=50&q=" + encodeURIComponent(search)),

    retry: false,
  });
  const pieces =
    projects.data?.projects.flatMap((p) =>
      p.pieces
        .filter((x) => !x.cut)
        .map((x) => ({ id: x.id, label: p.title + " · " + x.title })),
    ) ?? [];
  return (
    <>
      {" "}
      <label>
        {t(strings.studioTraining.findAProject)}{" "}
        <input
          type="search"
          value={search}
          onChange={(e) => {
            setSearch(e.target.value);
            setSelected("");
          }}
        />
      </label>
      <label>
        {t(strings.studioTraining.chooseFromTheLibrary)}{" "}
        <select value={selected} onChange={(e) => setSelected(e.target.value)}>
          <option value="">{t(strings.studioTraining.selectADraft)}</option>
          {pieces.map((p) => (
            <option value={p.id} key={p.id}>
              {p.label}
            </option>
          ))}
        </select>
      </label>
      <Notice error={projects.error} retry={projects.refetch} />
    </>
  );
}
