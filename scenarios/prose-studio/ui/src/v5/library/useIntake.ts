import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { useBlocker, useNavigate, useSearchParams } from "react-router-dom";
import { studioApi } from "../../api/studio";
import { desk, deskKeys, type Project, type Projects } from "../desk";
import {
  hydrateDraft,
  readDraft,
  sections,
  type Draft,
  type Intake,
} from "./intake";
import { piecePath, useProject } from "./shared";

export const intakeKey = ["studio", "intake"];
export function useIntake(saved: Intake, voice: string, situation: string) {
  const [params] = useSearchParams();
  const mode = params.get("mode"),
    quick = mode === "scratch",
    upload = mode === "import";
  const cache = useQueryClient();
  const navigate = useNavigate();
  const [draft, setDraft] = useState<Draft>(() =>
    hydrateDraft(saved.draft, {
      title: "",
      format: params.get("format") || (quick ? "Field notes" : "Essay"),
      name: "",
      project: params.get("project") || "",
      text: "",
      source: "",
      brief: "",
      voice,
      situation,
      receipt: "",
      split: false,
      excluded: [],
      key: crypto.randomUUID(),
    }),
  );
  const [resumed] = useState(!!saved.draft);
  const [stored, setStored] = useState(saved);
  const [dirty, setDirty] = useState(false);
  const [file, setFile] = useState<File>();
  const [published, setPublished] = useState("");
  const change = (patch: Partial<Draft>) => {
    setDraft({ ...draft, ...patch, key: crypto.randomUUID() });
    setDirty(true);
  };
  const projects = useInfiniteQuery({
    queryKey: ["desk", "options"],
    queryFn: ({ pageParam }) =>
      desk<Projects>(
        "/projects?" +
          new URLSearchParams({
            order: "title",
            cursor: pageParam,
            limit: "100",
          }).toString(),
      ),
    initialPageParam: "",
    getNextPageParam: (last) => last.nextCursor || undefined,
  });
  const selected = useProject(draft.project);
  const options = projects.data?.pages.flatMap((p) => p.projects) ?? [];
  if (selected.data && !options.some((p) => p.id === selected.data.id))
    options.push(selected.data);
  const voices = useQuery({
    queryKey: ["studio", "voices"],
    queryFn: studioApi.voices,
  });
  const situations = useQuery({
    queryKey: ["studio", "situations"],
    queryFn: studioApi.situations,
  });
  const title =
    draft.title.trim() ||
    draft.text.trim().split(/\r?\n/, 1)[0]?.slice(0, 80) ||
    "Untitled";
  const parts = sections(draft.text, title);
  const included =
    draft.split && parts.length
      ? parts.filter((_, i) => !draft.excluded.includes(i))
      : [{ title, text: draft.text }];
  const fileRead = useMutation({
    mutationFn: readDraft,
    onSuccess: (patch) => {
      change({ ...patch, split: false, excluded: [] });
      setFile(undefined);
    },
  });
  const generation = useRef(saved.generation);
  const persist = async (next: Draft | null) => {
    const result = await desk<Intake>(
      "/intake",
      "PUT",
      { draft: next },
      generation.current,
    );
    generation.current = result.generation;
    cache.setQueryData(intakeKey, result);
    setStored(result);
  };
  const save = useMutation({
    mutationFn: async (next: Draft) => {
      await persist(next);
      return next.key;
    },
    onSuccess: (key) => {
      if (key === draft.key) setDirty(false);
    },
  });
  const committed = useRef(false);
  function rescue() {
    const url = URL.createObjectURL(
      new Blob([draft.text], { type: "text/plain;charset=utf-8" }),
    );
    const link = document.createElement("a");
    link.download = title + ".txt";
    link.href = url;
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  const create = useMutation({
    mutationFn: async (plan: boolean) => {
      if (dirty) await persist(draft);
      const { format, brief, voice, situation, source } = draft;
      const pieces = included.map((p) => ({
        ...p,
        format,
        brief,
        voice,
        situation,
        source,
      }));
      const target = selected.data;
      if (draft.project && !target)
        throw new Error("Choose an available project.");
      const project = target
        ? await desk<Project>(
            "/projects/" + encodeURIComponent(target.id),
            "PATCH",
            { pieces },
            target.generation,
            draft.key,
          )
        : await desk<Project>(
            "/projects",
            "POST",
            { format, title: draft.name.trim() || title, pieces },
            undefined,
            draft.key,
          );
      const first = project.pieces[project.pieces.length - pieces.length];
      if (!first)
        throw new Error("Open the library to verify the new project.");
      const path = piecePath(first.id, plan ? "brief" : "write");
      committed.current = true;
      setPublished(path);
      await cache.invalidateQueries({ queryKey: deskKeys.all });
      await persist(null);
      await navigate(path, { replace: true });
    },
  });
  const busy = fileRead.isPending || create.isPending || !!published;
  const autosave = save.mutate;
  const blocker = useBlocker(
    () => !committed.current && (dirty || busy || save.isPending),
  );
  useEffect(() => {
    if (blocker.state !== "blocked") return;
    if (save.error || create.error || fileRead.error) blocker.reset();
    else if (!dirty && !busy && !save.isPending) blocker.proceed();
  }, [
    blocker,
    dirty,
    busy,
    save.isPending,
    save.error,
    create.error,
    fileRead.error,
  ]);
  useEffect(() => {
    if (!dirty || published) return;
    const warn = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty, published]);
  useEffect(() => {
    if (!dirty || busy || save.isPending || save.error) return;
    const timer = setTimeout(
      () => autosave(draft),
      blocker.state === "blocked" ? 0 : 600,
    );
    return () => clearTimeout(timer);
  }, [dirty, busy, draft, save.isPending, save.error, autosave, blocker.state]);
  const canSubmit =
    !busy &&
    !save.isPending &&
    included.length > 0 &&
    (!draft.project || !!selected.data);
  function leave() {
    committed.current = true;
    void navigate("/");
  }
  return {
    quick,
    upload,
    draft,
    resumed,
    stored,
    change,
    dirty,
    file,
    setFile,
    published,
    projects,
    selected,
    options,
    voices,
    situations,
    title,
    parts,
    included,
    fileRead,
    save,
    create,
    busy,
    canSubmit,
    rescue,
    leave,
  };
}
