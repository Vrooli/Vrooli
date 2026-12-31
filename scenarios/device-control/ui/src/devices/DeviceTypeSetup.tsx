import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router-dom";

import { createSetupTask, type SetupGrants } from "../api/deviceTypes";
import { Failure } from "../components/Feedback";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { StatusGlyph } from "./status/StatusGlyph";
import "../devices/status/status.css";

const transportOptions = ["wifi", "bluetooth", "usb", "phone-app"] as const;
const goalOptions = ["audio", "pixel-art", "animations", "status"] as const;

export function DeviceTypeSetup({
  close,
  onSubmitted,
}: {
  close: () => void;
  onSubmitted?: () => void;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [step, setStep] = useState<"describe" | "review">("describe");
  const [name, setName] = useState("");
  const [maker, setMaker] = useState("");
  const [model, setModel] = useState("");
  const [notes, setNotes] = useState("");
  const [transports, setTransports] = useState<string[]>(["bluetooth"]);
  const [goals, setGoals] = useState<string[]>(["audio"]);
  const [physicalPolicy, setPhysicalPolicy] = useState<SetupGrants["physical_policy"]>("ask");
  const [minutes, setMinutes] = useState(30);
  const [turns, setTurns] = useState(20);

  const create = useMutation({
    mutationFn: () =>
      createSetupTask({
        name: name.trim(),
        maker: maker.trim(),
        model: model.trim() || undefined,
        transports: transports.map((id) => t(strings.setup.transports[id as keyof typeof strings.setup.transports])),
        goals: goals.map((id) => t(strings.setup.goals[id as keyof typeof strings.setup.goals])),
        notes: notes.trim() || undefined,
        grants: {
          investigation: true,
          draft_tools: true,
          network_read: true,
          physical_policy: physicalPolicy,
          sign_in_handoff: true,
          max_minutes: minutes,
          max_turns: turns,
        },
      }),
    onSuccess: ({ task }) => {
      close();
      onSubmitted?.();
      navigate(`/sessions?setup=${encodeURIComponent(task.id)}`);
    },
  });

  const toggle = (values: string[], set: (next: string[]) => void, value: string) =>
    set(values.includes(value) ? values.filter((item) => item !== value) : [...values, value]);

  if (step === "describe") {
    return (
      <form
        className="stack setup-wizard"
        onSubmit={(event) => {
          event.preventDefault();
          if (name.trim() && maker.trim()) setStep("review");
        }}
      >
        <div className="connect-scene controller-scene" style={{ backgroundColor: "#eae7fa" }} aria-hidden="true">
          <svg viewBox="0 0 320 120" fill="none">
            <rect x="100" y="18" width="120" height="72" rx="8" fill="#222b45" />
            <rect x="108" y="26" width="104" height="56" rx="4" fill="#6d6a9d" />
            <path d="M116 68l26-22 22 16 18-12 24 18v14h-90z" fill="#dcd8ff" opacity=".65" />
            <path d="M160 30l4 9 10 1-7.5 6.5 2.3 9.5-8.8-5-8.8 5 2.3-9.5L146 40l10-1z" fill="#fff" />
          </svg>
        </div>
        <p className="muted">{t(strings.setup.describeLead)}</p>
        <label className="field">
          {t(strings.setup.name)}
          <input
            required
            maxLength={120}
            value={name}
            placeholder={t(strings.setup.namePlaceholder)}
            onChange={(event) => setName(event.target.value)}
          />
        </label>
        <label className="field">
          {t(strings.setup.maker)}
          <input
            required
            maxLength={120}
            value={maker}
            placeholder={t(strings.setup.makerPlaceholder)}
            onChange={(event) => setMaker(event.target.value)}
          />
        </label>
        <label className="field">
          {t(strings.setup.model)}
          <input
            maxLength={120}
            value={model}
            placeholder={t(strings.setup.modelPlaceholder)}
            onChange={(event) => setModel(event.target.value)}
          />
        </label>
        <fieldset className="setup-fieldset">
          <legend>{t(strings.setup.connectHow)}</legend>
          <div className="row wrap">
            {transportOptions.map((id) => (
              <button
                key={id}
                type="button"
                aria-pressed={transports.includes(id)}
                onClick={() => toggle(transports, setTransports, id)}
              >
                {t(strings.setup.transports[id])}
              </button>
            ))}
          </div>
        </fieldset>
        <fieldset className="setup-fieldset">
          <legend>{t(strings.setup.wantToDo)}</legend>
          <div className="stack tight">
            {goalOptions.map((id) => (
              <label key={id} className="row">
                <input
                  type="checkbox"
                  checked={goals.includes(id)}
                  onChange={() => toggle(goals, setGoals, id)}
                />
                {t(strings.setup.goals[id])}
              </label>
            ))}
          </div>
        </fieldset>
        <label className="field">
          {t(strings.setup.notes)}
          <textarea
            rows={3}
            maxLength={4000}
            value={notes}
            placeholder={t(strings.setup.notesPlaceholder)}
            onChange={(event) => setNotes(event.target.value)}
          />
        </label>
        <button className="primary" type="submit" disabled={!name.trim() || !maker.trim()}>
          {t(strings.setup.reviewAccess)}
        </button>
      </form>
    );
  }

  return (
    <form
      className="stack setup-wizard"
      onSubmit={(event) => {
        event.preventDefault();
        if (!create.isPending) create.mutate();
      }}
    >
      <p className="muted">{t(strings.setup.reviewLead)}</p>
      {([
        { title: strings.setup.grantInvestigationTitle, detail: strings.setup.grantInvestigationDetail },
        { title: strings.setup.grantDraftToolsTitle, detail: strings.setup.grantDraftToolsDetail },
        { title: strings.setup.grantNetworkTitle, detail: strings.setup.grantNetworkDetail },
        { title: strings.setup.grantSignInTitle, detail: strings.setup.grantSignInDetail },
      ] as const).map((grant) => (
        <label className="row setup-grant" key={grant.title}>
          <span className="grow">
            <strong>{t(grant.title)}</strong>
            <small>{t(grant.detail)}</small>
          </span>
          <input type="checkbox" checked disabled aria-label={t(grant.title)} />
        </label>
      ))}
      <div className="status-panel" data-tone="attention">
        <span className="status-state">{t(strings.setup.physicalTitle)}</span>
        <StatusGlyph tone="attention" />
        <strong>{t(strings.setup.physicalQuestion)}</strong>
        <p>{t(strings.setup.physicalLead)}</p>
        <div className="stack tight">
          {(["never", "ask", "free-while-idle"] as const).map((policy) => (
            <label key={policy} className="row">
              <input
                type="radio"
                name="physical-policy"
                value={policy}
                checked={physicalPolicy === policy}
                onChange={() => setPhysicalPolicy(policy)}
              />
              <span>
                <strong>{t(strings.setup.physical[policy])}</strong>
              </span>
            </label>
          ))}
        </div>
      </div>
      <dl className="facts">
        <div>
          <dt>{t(strings.setup.task)}</dt>
          <dd>{t(strings.setup.taskDetail)}</dd>
        </div>
        <div>
          <dt>{t(strings.setup.timeLimit)}</dt>
          <dd>
            <select value={minutes} onChange={(event) => setMinutes(Number(event.target.value))}>
              {[15, 30, 60].map((value) => (
                <option key={value} value={value}>
                  {t(strings.setup.minutes, { count: value })}
                </option>
              ))}
            </select>
          </dd>
        </div>
        <div>
          <dt>{t(strings.setup.turns)}</dt>
          <dd>
            <select value={turns} onChange={(event) => setTurns(Number(event.target.value))}>
              {[10, 20, 40, 80].map((value) => (
                <option key={value} value={value}>
                  {value}
                </option>
              ))}
            </select>
          </dd>
        </div>
      </dl>
      <Failure error={create.error} />
      <div className="row wrap">
        <button type="button" className="ghost" onClick={() => setStep("describe")}>
          {t(strings.common.back)}
        </button>
        <button className="primary grow" disabled={create.isPending}>
          {t(create.isPending ? strings.setup.starting : strings.setup.approve)}
        </button>
      </div>
    </form>
  );
}
