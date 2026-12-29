import { useEffect, useRef, useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { path, url, useAction, type Corpus } from "./api";
import { fieldValue, record, route, type Collection } from "./collection";
import { Body, CollectionTabs, Summary } from "./CollectionControls";
import { Notice } from "./common";
import { readArchive, type Archive } from "./xArchive";

const copy = strings.studioX;
const labels = strings.studioCollector;
export function ArchiveCollector({
  c,
  run,
  back,
}: {
  c: Corpus;
  run?: Collection;
  back?: () => void;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [archive, setArchive] = useState<Archive>();
  const [error, setError] = useState<Error>();
  const [checkpoint, setCheckpoint] = useState(run);
  const [reading, setReading] = useState(false);
  const action = useAction();
  const alive = useRef(true),
    pause = useRef(false);
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);
  async function select(files: File[]) {
    setArchive(undefined);
    setError(undefined);
    if (!files.length) return;
    setReading(true);
    try {
      const next = await readArchive(files);
      if (
        run &&
        (run.authorId !== next.accountId ||
          run.publication !== next.publication ||
          run.pageLimit !== next.pages.length)
      )
        throw new Error(t(copy.mismatch));
      setArchive(next);
    } catch (err) {
      setError(
        err instanceof Error && !(err instanceof TypeError)
          ? err
          : new Error(t(copy.invalid)),
      );
    } finally {
      setReading(false);
    }
  }
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!archive || action.busy) return;
    const data = new FormData(event.currentTarget);
    const field = (key: string) => fieldValue(data, key);
    if (
      field("authorId") !== archive.accountId ||
      (!run && field("through") < field("from"))
    ) {
      setError(new Error(t(copy.check)));
      return;
    }
    setError(undefined);
    pause.current = false;
    action.run(async (send) => {
      let current = checkpoint;
      for (let i = current?.pages ?? 0; i < archive.pages.length; i++) {
        if (!alive.current || pause.current) break;
        const body = {
          accountId: archive.accountId,
          publication: archive.publication,
          rows: archive.pages[i],
        };
        current = current
          ? await send<Collection>(
              record(current.id) + "/resume",
              body,
              current.revision,
            )
          : await send<Collection>(
              path(c) + "/collections",
              {
                ...body,
                mode: "xArchive",
                authorId: field("authorId"),
                from: field("from"),
                through: field("through"),
                sourceKind: field("sourceKind"),
                limit: Number(field("limit")),
                pageLimit: archive.pages.length,
                deadline: new Date(
                  Date.now() + 60000 * Number(field("minutes")),
                ).toISOString(),
              },
              c.revision,
            );
        setCheckpoint(current);
        if (current.pages !== i + 1 || current.status !== "partial") break;
      }
      if (alive.current && current) {
        if (run) back?.();
        else await navigate(route(c, current.id), { replace: true });
      }
    });
  }
  const busy = action.busy || reading;
  return (
    <Body
      title={t(labels.collectMyWriting)}
      actions={
        <>
          {back ? (
            <button disabled={busy} onClick={back}>
              {t(labels.back)}
            </button>
          ) : (
            <Link replace to={url(c, "collect")}>
              {t(labels.allCollections)}
            </Link>
          )}
          {action.busy ? (
            <button
              type="button"
              onClick={() => {
                pause.current = true;
              }}
            >
              {t(copy.pause)}
            </button>
          ) : action.error ? (
            <Link
              className="primary"
              replace
              to={checkpoint ? route(c, checkpoint.id) : url(c, "collect")}
              onClick={back}
            >
              {t(copy.recover)}
            </Link>
          ) : (
            <button
              form="x-archive"
              className="primary"
              disabled={!archive || busy}
            >
              {t(run ? copy.resume : copy.start)}
            </button>
          )}
        </>
      }
    >
      {!run && <CollectionTabs c={c} agent="archive" />}
      {run ? (
        <Summary scope={run} c={c} />
      ) : (
        <p>
          {t(copy.help)} <strong>{c.name}</strong>
        </p>
      )}
      <p>{t(copy.files)}</p>
      <form autoComplete="off" id="x-archive" onSubmit={submit}>
        <label>
          {t(copy.choose)}
          <input
            required
            type="file"
            multiple
            accept=".js"
            disabled={busy || !!action.error}
            onChange={(e) => {
              void select(Array.from(e.target.files ?? []));
            }}
          />
        </label>
        {reading && <progress aria-label={t(copy.choose)} />}
        {archive && (
          <>
            <div className="cc-summary" role="status">
              <b dir="ltr">
                @{archive.publication} · {archive.accountId}
              </b>
              <p>
                {archive.count} {t(copy.found)} · {checkpoint?.pages ?? 0} /{" "}
                {archive.pages.length} {t(copy.batches)}
              </p>
              {action.busy && (
                <progress
                  value={checkpoint?.pages ?? 0}
                  max={archive.pages.length}
                  aria-label={t(copy.batches)}
                />
              )}
            </div>
            <label>
              {t(copy.numeric)}
              <input
                required
                name="authorId"
                inputMode="numeric"
                pattern="[0-9]+"
                maxLength={20}
                disabled={busy}
              />
            </label>
            {!run && (
              <>
                <label>
                  {t(copy.kind)}
                  <select disabled={busy} name="sourceKind">
                    <option value="x_post">{t(copy.posts)}</option>
                    <option value="x_reply">{t(copy.replies)}</option>
                  </select>
                </label>
                <div className="cc-inline">
                  <label>
                    {t(labels.from)}
                    <input
                      required
                      type="date"
                      disabled={busy}
                      name="from"
                      defaultValue="2006-03-21"
                    />
                  </label>
                  <label>
                    {t(labels.through)}
                    <input
                      required
                      type="date"
                      disabled={busy}
                      name="through"
                      defaultValue={new Date().toISOString().slice(0, 10)}
                    />
                  </label>
                </div>
                <div className="cc-inline">
                  <label>
                    {t(copy.limit)}
                    <input
                      required
                      type="number"
                      disabled={busy}
                      name="limit"
                      min={1}
                      max={10000}
                      defaultValue={Math.min(archive.count, 10000)}
                    />
                  </label>
                  <label>
                    {t(labels.minutes)}
                    <input
                      required
                      disabled={busy}
                      type="number"
                      name="minutes"
                      min={1}
                      max={1440}
                      defaultValue={15}
                    />
                  </label>
                </div>
              </>
            )}
            <p>{t(copy.privacy)}</p>
            <label className="cc-check">
              <input required disabled={busy} type="checkbox" />
              {t(labels.iWroteThisWorkAndHaveTheRightToCollectIt)}
            </label>
          </>
        )}
      </form>
      <Notice error={error ?? action.error} />
    </Body>
  );
}
