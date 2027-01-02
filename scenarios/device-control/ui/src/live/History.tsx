import { useEffect, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { ChevronRight, Workflow } from "lucide-react";
import { useNavigate } from "react-router-dom";
import {
  checkpointImage,
  getRecording,
  listCheckpoints,
  listRecordings,
  temporaryAndroid,
  type Recording,
  type Surface,
} from "../api/surfaces";
import { Failure, Loading, Sheet } from "../components/Feedback";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { formatDate } from "../i18n/format";
import type { Clip } from "./useClip";
import { Replay } from "./Replay";
import ActivityLog from "../devices/ActivityLog";

function stamp(value: string) {
  return formatDate(new Date(value), { dateStyle: "short", timeStyle: "medium" });
}

function Checkpoints({ id }: { id: string }) {
  const { t } = useTranslation();
  const [chosen, setChosen] = useState("");
  const [image, setImage] = useState("");
  const list = useQuery({
    queryKey: ["history", id],
    queryFn: ({ signal }) => listCheckpoints(id, signal),
    retry: false,
    gcTime: 0,
  });
  const frame = useQuery({
    queryKey: ["checkpoint", id, chosen],
    retry: false,
    gcTime: 0,
    enabled: !!chosen,
    queryFn: async ({ signal }) => (await checkpointImage(id, chosen, signal)).blob(),
  });
  useEffect(() => {
    if (!frame.data) {
      setImage("");
      return;
    }
    const src = URL.createObjectURL(frame.data);
    setImage(src);
    return () => URL.revokeObjectURL(src);
  }, [frame.data]);
  if (list.isLoading) return <Loading />;
  const items = list.data?.checkpoints ?? [];
  return (
    <div className="stack">
      <Failure error={list.error ?? frame.error} />
      {!items.length && !list.error && <p className="muted">{t(strings.detail.noHistory)}</p>}
      {frame.isLoading && <Loading />}
      {image && <img className="checkpoint" src={image} alt={t(strings.live.snapshot)} />}
      {items.map((item) => (
        <button
          key={item.id}
          className="menurow"
          disabled={item.availability !== "available"}
          aria-pressed={item.id === chosen}
          onClick={() => setChosen(item.id)}
        >
          <span className="grow">
            <strong>{item.action}</strong>
            <small>
              {stamp(item.captured_at)} ·{" "}
              {t(
                item.availability === "available"
                  ? strings.detail.available
                  : item.availability === "withheld"
                    ? strings.live.withheld
                    : strings.checks.unavailable,
              )}
            </small>
          </span>
          <ChevronRight size={16} aria-hidden />
        </button>
      ))}
    </div>
  );
}

function Timeline({ recording, clip }: { recording: Recording; clip?: Clip }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const draft = useMutation({
    mutationFn: async () => {
      const { createRecordingProgram } = await import("../workbench/recording");
      return createRecordingProgram(recording);
    },
  });
  return (
    <div className="stack">
      <h3>{stamp(recording.started_at)}</h3>
      {recording.interrupted && <p role="alert">{t(strings.live.interrupted)}</p>}
      <p className="muted">{t(strings.live.privacy)}</p>
      {!!recording.events.length && recording.state === "stopped" && (
        <button
          className="primary"
          disabled={draft.isPending || draft.isSuccess}
          onClick={() => draft.mutate(undefined, { onSuccess: (path) => navigate(path) })}
        >
          <Workflow size={17} aria-hidden />
          {t(strings.live.draft)}
        </button>
      )}
      <Failure error={draft.error} />
      {!recording.events.length && <p>{t(strings.live.noSteps)}</p>}
      <Replay key={recording.id} recording={recording} clip={clip} />
    </div>
  );
}

function Recordings({ id, review }: { id: string; review: (recording: Recording) => void }) {
  const { t } = useTranslation();
  const list = useQuery({
    queryKey: ["recordings", id],
    queryFn: ({ signal }) => listRecordings(id, signal),
    gcTime: 0,
    retry: false,
  });
  const open = useMutation({
    mutationFn: (recording: string) => getRecording(id, recording),
    onSuccess: review,
  });
  if (list.isLoading) return <Loading />;
  return (
    <div className="stack">
      <Failure error={list.error ?? open.error} />
      {!list.error && !list.data?.recordings.length && <p>{t(strings.detail.noHistory)}</p>}
      {list.data?.recordings.map((item) => (
        <button
          key={item.id}
          className="menurow"
          disabled={open.isPending}
          onClick={() => open.mutate(item.id)}
        >
          <span className="grow">
            <strong>{stamp(item.started_at)}</strong>
            <small>
              {t(
                item.interrupted
                  ? strings.live.interrupted
                  : item.state === "recording"
                    ? strings.live.recording
                    : strings.live.recorded,
              )}
            </small>
          </span>
          <ChevronRight size={16} aria-hidden />
        </button>
      ))}
    </div>
  );
}

export function History({
  surface,
  initial,
  close,
  clip,
}: {
  surface: Surface;
  initial?: Recording;
  close: () => void;
  clip?: Clip;
}) {
  const { t } = useTranslation();
  const [tab, setTab] = useState<"timeline" | "audit" | "agentHistory">("timeline");
  const [recording, setRecording] = useState(initial);
  const agent = surface.capabilities.includes("history");
  return (
    <Sheet
      title={t(recording ? strings.live.steps : strings.detail.history)}
      close={close}
      back={recording ? () => setRecording(undefined) : undefined}
    >
      {recording ? (
        <Timeline recording={recording} clip={initial?.id === recording.id ? clip : undefined} />
      ) : (
        <div className="stack">
          {!temporaryAndroid(surface) && (
            <div className="segments">
              {(["timeline", "audit", "agentHistory"] as const).map(
                (id) =>
                  (id !== "agentHistory" || agent) && (
                    <button key={id} aria-pressed={tab === id} onClick={() => setTab(id)}>
                      {t(id === "audit" ? strings.detail.audit : strings.live[id])}
                    </button>
                  ),
              )}
            </div>
          )}
          {tab === "timeline" ? (
            <Recordings id={surface.id} review={setRecording} />
          ) : tab === "audit" ? (
            <ActivityLog id={surface.id} />
          ) : (
            <Checkpoints id={surface.id} />
          )}
        </div>
      )}
    </Sheet>
  );
}
