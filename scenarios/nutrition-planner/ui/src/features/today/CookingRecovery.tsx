import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { listCookingSessions, type CookingSession } from "../../api/cooking";
import { getRecipeRevision } from "../../api/recipes";
import { ensureWorkspace } from "../../api/workspace";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { plannedCookSessionSource } from "../../lib/prepLinks";

type RecoveryItem = { session: CookingSession; name: string };

export function CookingRecovery() {
  const { t } = useTranslation();
  const [items, setItems] = useState<RecoveryItem[]>([]);
  const [status, setStatus] = useState<"loading" | "ready" | "error">("loading");
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let current = true;
    setStatus("loading");
    void ensureWorkspace().then(async ({ id }) => {
      const sessions = await listCookingSessions(id);
      const resumable = sessions.filter((session) => session.status === "active" || session.status === "paused");
      const resolved = await Promise.all(resumable.map(async (session) => {
        try {
          const recipe = await getRecipeRevision(id, session.recipeId, session.recipeRevision);
          return { session, name: recipe.name };
        } catch {
          return { session, name: session.recipeId };
        }
      }));
      if (current) {
        setItems(resolved);
        setStatus("ready");
      }
    }).catch(() => {
      if (current) setStatus("error");
    });
    return () => { current = false; };
  }, [attempt]);

  if (status === "ready" && items.length === 0) return null;
  return <section className="today-stale-review" aria-labelledby="today-cooking-recovery-title" aria-busy={status === "loading"}>
    <h2 id="today-cooking-recovery-title">{t(strings.today.cookingRecoveryTitle)}</h2>
    <p>{t(strings.today.cookingRecoveryDescription)}</p>
    {status === "loading" && items.length === 0 && <p role="status">{t(strings.today.cookingRecoveryLoading)}</p>}
    {status === "error" && <div className="space-y-2">
      <p role="alert">{t(strings.today.cookingRecoveryLoadError)}</p>
      <button type="button" className="today-secondary-action" onClick={() => setAttempt((current) => current + 1)}>
        {t(strings.today.retryCookingRecovery)}
      </button>
    </div>}
    <ul className="space-y-2">
      {items.map(({ session, name }) => {
        const params = new URLSearchParams({ method: session.methodId, yield: session.scale, return: "/" });
        const source = plannedCookSessionSource(session.id);
        if (source) {
          params.set("sourceDate", source.date);
          params.set("sourceSlot", source.slot);
        }
        return <li key={session.id} className="flex flex-wrap items-center justify-between gap-2">
          <span>{name} · {t(session.status === "paused" ? strings.today.cookingPaused : strings.today.cookingActive)}</span>
          <Link className="today-secondary-action" to={`/recipes/${encodeURIComponent(session.recipeId)}/revisions/${session.recipeRevision}?${params}`}>
            {t(strings.today.resumeCooking)}
          </Link>
        </li>;
      })}
    </ul>
  </section>;
}
