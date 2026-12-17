import { useEffect, useRef, useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronsUp, Eye, EyeOff, Grip, Hash, KeyRound, ShieldCheck } from "lucide-react";
import {
  readUnlock,
  saveUnlock,
  surfaceKey,
  surfacesKey,
  unlockKey,
  wake,
  type Surface,
  type UnlockMethod,
} from "../api/surfaces";
import { usePreferences } from "../app/preferences";
import { Failure, Loading, Sheet } from "../components/Feedback";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { nameOf } from "../devices/identity";
import { useTranslation } from "../i18n";
import { PatternPad } from "./PatternPad";

// One icon per kind of code. A method the API adds later needs no change here.
const icons = { none: ChevronsUp, digits: Hash, text: KeyRound, pattern: Grip };

export type UnlockReason = "required" | "rejected";

function accepts(method: UnlockMethod, code: string) {
  if (method.secret === "none") return true;
  return code.length >= (method.min_length ?? 1) && code.length <= (method.max_length ?? code.length);
}

// Choose how one device's lock screen opens and save its code. The code goes
// to the API once and is never read back, so the form always starts empty.
export function UnlockSetup({
  surface,
  reason,
  close,
}: {
  surface: Surface;
  reason?: UnlockReason;
  close: () => void;
}) {
  const { t } = useTranslation();
  const prefs = usePreferences();
  const { unlock } = strings;
  const { id } = surface;
  const query = useQueryClient();
  const saved = useQuery({
    queryKey: unlockKey(id),
    queryFn: ({ signal }) => readUnlock(id, signal),
    retry: false,
    gcTime: 0,
  });
  const [chosen, setChosen] = useState<string>();
  const [code, setCode] = useState("");
  const [shown, setShown] = useState(false);
  const methods = saved.data?.methods ?? [];
  const method = methods.find((candidate) => candidate.id === (chosen ?? saved.data?.method));
  // Choosing a method that takes a typed code puts the cursor in its field.
  const field = useRef<HTMLInputElement>(null);
  const chosenID = method?.id;
  useEffect(() => field.current?.focus(), [chosenID]);
  const opens = surface.lock_state === "locked" && !!surface.can_prepare && surface.driver === "idle";
  const save = useMutation({
    mutationFn: async () => {
      if (!method) return;
      await saveUnlock(id, method.id, method.secret === "none" ? "" : code);
      return opens ? wake(id) : undefined;
    },
    onSuccess: (next) => {
      if (next) query.setQueryData(surfaceKey(id), next);
      close();
    },
    onError: () => setCode(""),
    onSettled: () =>
      Promise.all([surfaceKey(id), surfacesKey].map((queryKey) => query.invalidateQueries({ queryKey }))),
  });
  const notice =
    reason === "rejected" || saved.data?.attention === "rejected"
      ? unlock.rejected
      : reason === "required"
        ? unlock.required
        : saved.data?.attention
          ? unlock.missing
          : undefined;
  type Label = (typeof unlock.methods)[keyof typeof unlock.methods];
  const names: Partial<Record<string, Label>> = unlock.methods;
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (method && accepts(method, code) && !save.isPending) save.mutate();
  };
  return (
    <Sheet title={t(unlock.title, { name: nameOf(surface, prefs) })} close={close}>
      {saved.isPending ? (
        <Loading />
      ) : saved.error ? (
        <Failure error={saved.error} retry={() => void saved.refetch()} />
      ) : (
        <form className="stack unlock-setup" onSubmit={submit}>
          {notice ? (
            <p className="unlock-notice" role="status">
              {t(notice)}
            </p>
          ) : (
            <p className="muted">{t(unlock.intro)}</p>
          )}
          <fieldset className="unlock-methods">
            <legend className="section-label">{t(unlock.method)}</legend>
            {methods.map((candidate) => {
              const Icon = icons[candidate.secret];
              const label = names[candidate.id];
              return (
                <label key={candidate.id} data-selected={candidate.id === method?.id}>
                  <input
                    type="radio"
                    name="unlock-method"
                    checked={candidate.id === method?.id}
                    onChange={() => {
                      setChosen(candidate.id);
                      setCode("");
                    }}
                  />
                  <Icon size={20} aria-hidden />
                  <span>
                    <strong>{label ? t(label.name) : candidate.id}</strong>
                    {label && <small>{t(label.hint)}</small>}
                  </span>
                </label>
              );
            })}
          </fieldset>
          {method?.secret === "pattern" && (
            <div className="stack">
              <span className="section-label">{t(unlock.code.pattern)}</span>
              <PatternPad value={code} change={setCode} />
              <small>{t(unlock.patternHelp, { min: method.min_length ?? 4 })}</small>
            </div>
          )}
          {(method?.secret === "digits" || method?.secret === "text") && (
            <label className="stack">
              <span className="section-label">{t(unlock.code[method.secret])}</span>
              <span className="row">
                <input
                  className="grow unlock-code"
                  type={shown ? "text" : "password"}
                  inputMode={method.secret === "digits" ? "numeric" : undefined}
                  autoComplete="off"
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                  ref={field}
                  maxLength={method.max_length}
                  value={code}
                  onChange={(event) =>
                    setCode(method.secret === "digits" ? event.target.value.replace(/\D/g, "") : event.target.value)
                  }
                />
                <button
                  type="button"
                  className="ghost icon"
                  aria-pressed={shown}
                  aria-label={t(shown ? unlock.hide : unlock.show)}
                  onClick={() => setShown(!shown)}
                >
                  {shown ? <EyeOff size={19} aria-hidden /> : <Eye size={19} aria-hidden />}
                </button>
              </span>
              <small>{t(unlock.length, { min: method.min_length ?? 1, max: method.max_length ?? 16 })}</small>
            </label>
          )}
          {method && method.secret !== "none" && (
            <p className="row unlock-private">
              <ShieldCheck size={18} aria-hidden />
              <small>{t(unlock.private)}</small>
            </p>
          )}
          <Failure error={save.error} />
          <button
            className="primary"
            data-testid={selectors.pages.unlockSave}
            disabled={!method || !accepts(method, code) || save.isPending}
          >
            {t(save.isPending ? unlock.saving : opens ? unlock.saveUnlock : unlock.save)}
          </button>
        </form>
      )}
    </Sheet>
  );
}
