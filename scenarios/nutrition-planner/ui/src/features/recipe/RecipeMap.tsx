import { useId, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";
import { strings } from "../../consts/strings";
import { i18n, useTranslation } from "../../i18n";
import { ArrowDown, ArrowRight, Info } from "lucide-react";
import { dependencyLabel, ingredientQuantity, timingLabel, type GraphInput, type GraphStep, type MethodGraph } from "./methodGraph";
import "./recipe-map.css";

/** Standalone recipe-method map contract. `graph` is derived from the selected
 * recipe method and display yield; the map never owns or mutates recipe data. */
export type RecipeMapProps = { graph: MethodGraph; onOpenStep: (index: number) => void; focusedStep?: number };
type MapProps = RecipeMapProps;
type Connection = { key: string; path: string; label: string; x: number; y: number; width: number };

const phoneQuery = "(max-width: 700px)";
function subscribeToPhoneLayout(listener: () => void) {
  if (typeof window.matchMedia !== "function") return () => undefined;
  const query = window.matchMedia(phoneQuery);
  query.addEventListener("change", listener);
  return () => query.removeEventListener("change", listener);
}
function isPhone() { return typeof window.matchMedia === "function" && window.matchMedia(phoneQuery).matches; }

function inputQuantity(input: GraphInput): string {
  if (input.kind === "component") return i18n.t(strings.recipe.fromStep, { number: input.producer });
  if (input.kind === "unresolved") return i18n.t(strings.recipe.sourceUnknown);
  if (input.split && input.amount === undefined) return i18n.t(strings.recipe.allocationUnknown);
  return ingredientQuantity(input.amount, input.ingredient.unit);
}

export function RecipeInputs({ inputs }: { inputs: GraphInput[] }) {
  const { t } = useTranslation();
  if (!inputs.length) return <p>{t(strings.recipe.noInputs)}</p>;
  return <ul className="recipe-input-list">{inputs.map((input) => <li key={input.id}>
    <span>{input.kind === "unresolved" ? t(strings.recipe.unresolvedComponent, { id: input.id }) : input.name}
      {input.kind === "ingredient" && input.ingredient.preparation && <small>{input.ingredient.preparation}</small>}</span>
    <strong>{inputQuantity(input)}</strong>
  </li>)}</ul>;
}

type IngredientChecklist = { checked: ReadonlySet<string>; onCheck: (id: string) => void };

export function IngredientList({ graph, checklist }: { graph: MethodGraph; checklist?: IngredientChecklist }) {
  const { t } = useTranslation();
  if (!graph.ingredients.length) return <p>{t(strings.recipe.noIngredients)}</p>;
  return <ul aria-label={t(strings.recipe.ingredients)} className="recipe-input-list">{graph.ingredients.map(({ ingredient, amount, uses }) => {
    const content = <>
      <span>{ingredient.name || ingredient.id}{ingredient.preparation && <small>{ingredient.preparation}</small>}
        {!uses && <small>{t(strings.recipe.unlinked)}</small>}
        {ingredient.discrete && amount?.includes(".") && <small className="recipe-warning">{t(strings.recipe.wholeUnits)}</small>}
      </span>
      <strong>{ingredientQuantity(amount, ingredient.unit)}</strong>
    </>;
    return <li key={ingredient.id}>{checklist ? <label className="recipe-ingredient-check">
      <input type="checkbox" checked={checklist.checked.has(ingredient.id)} onChange={() => checklist.onCheck(ingredient.id)} />
      {content}
    </label> : content}</li>;
  })}</ul>;
}

function MethodDiagram({ graph, onOpenStep, focusedStep }: MapProps) {
  const arrowId = useId();
  const container = useRef<HTMLDivElement>(null);
  const [connections, setConnections] = useState<Connection[]>([]);
  const stages = Array.from({ length: 1 + Math.max(...graph.steps.map((step) => step.stage)) }, (_, index) => graph.steps.filter((step) => step.stage === index));
  const lanes = new Map<number, number>();
  const laneAverage = (step: GraphStep) => step.dependencies.reduce((sum, id) => sum + (lanes.get(id) ?? 0.5), 0) / Math.max(1, step.dependencies.length);
  stages.forEach((group) => {
    group.sort((a, b) => laneAverage(a) - laneAverage(b) || a.number - b.number);
    group.forEach((step, index) => lanes.set(step.number, (index + 0.5) / group.length));
  });

  useLayoutEffect(() => {
    const diagram = container.current;
    if (!diagram) return;
    const buttons = Array.from(diagram.querySelectorAll<HTMLButtonElement>("[data-step-number]"));
    const byNumber = new Map(buttons.map((button) => [Number(button.dataset.stepNumber), button]));
    const measure = () => {
      const origin = diagram.getBoundingClientRect();
      const layout = getComputedStyle(diagram);
      const vertical = layout.flexDirection === "column";
      const direction = layout.direction === "rtl" ? -1 : 1;
      const bounds = new Map(buttons.map((button) => [Number(button.dataset.stepNumber), button.getBoundingClientRect()]));
      const phoneLabels = new Map<number, Set<string>>();
      if (vertical) {
        for (const step of graph.steps) {
          for (const input of step.inputs) {
            if (input.kind !== "component" || !step.dependencies.includes(input.producer)) continue;
            const names = phoneLabels.get(input.producer) ?? new Set<string>();
            names.add(input.name);
            phoneLabels.set(input.producer, names);
          }
        }
      }
      const paths = graph.steps.flatMap((step) => {
        const target = bounds.get(step.number);
        if (!target) return [];
        const sources = step.dependencies.flatMap((number) => {
          const rect = bounds.get(number);
          return rect ? [{ number, rect }] : [];
        }).sort((a, b) => vertical
          ? a.rect.left + a.rect.width / 2 - b.rect.left - b.rect.width / 2
          : a.rect.top + a.rect.height / 2 - b.rect.top - b.rect.height / 2);
        return sources.map(({ number: dependency, rect: source }, index) => {
          const key = `${dependency}:${step.number}`;
          const label = vertical
            ? Array.from(phoneLabels.get(dependency) ?? []).join(" · ")
            : step.inputs.flatMap((input) => input.kind === "component" && input.producer === dependency ? [input.name] : []).join(" · ");
          const port = sources.length === 1 ? .5 : .22 + .56 * index / (sources.length - 1);
          const skipsStage = step.stage - (graph.steps[dependency - 1]?.stage ?? 0) > 1;
          if (vertical) {
            // Keep one label in the producer's own column even when its
            // components feed more than one destination.
            phoneLabels.delete(dependency);
            const x1 = source.left - origin.left + source.width / 2;
            const x2 = target.left - origin.left + target.width * port;
            const y1 = source.bottom - origin.top;
            const y2 = target.top - origin.top - 4;
            const bend = y2 - 10 - Math.min(13, index * 4);
            const labelPosition = { x: x1, y: y1 + Math.min(10, (y2 - y1) / 2), width: Math.min(114, source.width) };
            const sourceStageBottom = byNumber.get(dependency)?.parentElement?.getBoundingClientRect().bottom ?? source.bottom;
            if (skipsStage || source.bottom < sourceStageBottom - 4) {
              const laneOffset = 3 + (index % 3) * 2;
              const left = x1 < origin.width / 2;
              const lane = left ? laneOffset : origin.width - laneOffset;
              return { key, label, ...labelPosition,
                path: `M ${x1} ${y1} V ${y1 + 4} H ${lane} V ${bend} H ${x2} V ${y2}` };
            }
            return { key, label, ...labelPosition, path: `M ${x1} ${y1} V ${bend} H ${x2} V ${y2}` };
          }
          const x1 = (direction === 1 ? source.right : source.left) - origin.left;
          const x2 = (direction === 1 ? target.left : target.right) - origin.left - direction * 4;
          const y1 = source.top - origin.top + source.height / 2;
          const y2 = target.top - origin.top + target.height * port;
          const bend = x2 - direction * (8 + 24 * (1 - port));
          if (skipsStage) {
            const above = y1 < origin.height / 2;
            const offset = 9 + (index % 3) * 12;
            const lane = above ? offset : origin.height - offset;
            const exit = x1 + direction * (10 + (index % 3) * 5);
            return { key, label, x: (x1 + bend) / 2, y: lane + (above ? 9 : -9), width: Math.abs(bend - x1) - 18,
              path: `M ${x1} ${y1} H ${exit} V ${lane} H ${bend} V ${y2} H ${x2}` };
          }
          return { key, label, x: (x1 + x2) / 2, y: Math.min(y1, y2) - 9, width: Math.abs(x2 - x1) - 4,
            path: `M ${x1} ${y1} H ${bend} V ${y2} H ${x2}` };
        });
      });
      setConnections(paths);
    };
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    observer.observe(diagram);
    buttons.forEach((button) => observer.observe(button));
    return () => observer.disconnect();
  }, [graph]);

  return <div className="recipe-diagram-scroll">
    <div ref={container} className="recipe-diagram">
      <svg className="recipe-diagram-lines" aria-hidden="true">
        <defs><marker id={arrowId} markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
          <path d="M 0 0 L 7 3.5 L 0 7 Z" fill="currentColor" />
        </marker></defs>
        {connections.map(({ key, path }) => <path key={key} d={path} stroke="currentColor" strokeWidth="1.5" fill="none" markerEnd={`url(#${arrowId})`} />)}
      </svg>
      {stages.map((steps, index) => {
        const onlyStep = steps.length === 1 ? steps[0] : undefined;
        const branching = onlyStep?.dependencies.length === 1 && (stages[index - 1]?.length ?? 0) > 1;
        const lane = branching ? laneAverage(onlyStep) < .5 ? "start" : "end" : undefined;
        return <div className="recipe-diagram-stage" key={index} data-branch-lane={lane}>
          {steps.map((step) => <button type="button" className="recipe-node" key={step.step.id} data-step-number={step.number} aria-current={focusedStep === step.number - 1 ? "step" : undefined} onClick={() => onOpenStep(step.number - 1)}>
            <strong><span>{step.number}</span> {step.title}</strong>
            <span className="recipe-node-dependency">{dependencyLabel(step)}</span>
            {step.inputs.length > 0 && <span className="recipe-node-inputs">
              {step.inputs.map((input) => <span key={`${input.kind}:${input.id}`}>{input.name} · {inputQuantity(input)}</span>)}
            </span>}
            {step.outputs.length > 0 && <small><ArrowRight size={13} aria-hidden /> {step.outputs.map((output) => output.name).join(" · ")}</small>}
          </button>)}
        </div>;
      })}
      {connections.filter(({ label, width }) => label && width > 24).map(({ key, label, width, x, y }) =>
        <span key={key} className="recipe-connector-label" aria-hidden="true" style={{
          left: String(x) + "px",
          top: String(y) + "px",
          maxWidth: String(width) + "px",
        }}>{label}</span>)}
    </div>
  </div>;
}

function AllocationMatrix({ graph, onOpenStep }: MapProps) {
  const { t } = useTranslation();
  const usedComponents = new Set(graph.steps.flatMap((step) => step.inputs.filter((input) => input.kind === "component").map((input) => input.id)));
  const unresolvedInputs = new Map(graph.steps.flatMap((step) => step.inputs.filter((input) => input.kind === "unresolved").map((input) => [input.id, input] as const)));
  const rows = [
    ...graph.ingredients.map(({ ingredient, amount, uses }) => ({ id: ingredient.id, kind: "ingredient" as const, name: ingredient.name || ingredient.id, caption: ingredientQuantity(amount, ingredient.unit), preparation: ingredient.preparation, unlinked: !uses, fractionalDiscrete: ingredient.discrete && amount?.includes(".") })),
    ...graph.steps.flatMap((step) => step.outputs.filter((output) => usedComponents.has(output.id)).map((output) => ({ ...output, kind: "component" as const, caption: t(strings.recipe.fromStep, { number: step.number }), preparation: "", unlinked: false, fractionalDiscrete: false }))),
    ...Array.from(unresolvedInputs.values(), (input) => ({ ...input, kind: "unresolved" as const, caption: t(strings.recipe.unresolved), preparation: "", unlinked: false, fractionalDiscrete: false })),
  ];
  return <div className="recipe-matrix-scroll">
    <table className="recipe-matrix">
      <caption className="sr-only">{t(strings.recipe.allocations)}</caption>
      <thead><tr><th scope="col">{t(strings.recipe.input)}</th>{graph.steps.map((step) => <th scope="col" key={step.step.id}>
        <button type="button" onClick={() => onOpenStep(step.number - 1)}>{step.number}. {step.title}</button>
      </th>)}</tr></thead>
      <tbody>
        {rows.map((row) => <tr key={`${row.kind}:${row.id}`}>
          <th scope="row">
            {row.name}<small>{row.caption}{row.preparation && ` · ${row.preparation}`}</small>
            {row.unlinked && <small>{t(strings.recipe.unlinked)}</small>}
            {row.fractionalDiscrete && <small className="recipe-warning">{t(strings.recipe.wholeUnits)}</small>}
          </th>
          {graph.steps.map((step) => {
            const input = step.inputs.find((item) => item.id === row.id && item.kind === row.kind);
            return <td key={step.step.id}>{input
              ? <button type="button" aria-label={t(strings.recipe.allocationCell, { name: row.name, number: step.number, amount: inputQuantity(input) })} onClick={() => onOpenStep(step.number - 1)}>{inputQuantity(input)}</button>
              : <span aria-hidden="true">—</span>}</td>;
          })}
        </tr>)}
        <tr><th scope="row">{t(strings.recipe.namedOutput)}</th>{graph.steps.map((step) => <td key={step.step.id}>{step.outputs.map((output) => output.name).join(", ") || "—"}</td>)}</tr>
      </tbody>
    </table>
  </div>;
}

export function StepDetails({ action }: { action: GraphStep }) {
  const { t } = useTranslation();
  const instruction = action.step.instruction.trim();
  return <>
    <p className="recipe-step-dependency">{dependencyLabel(action)}{timingLabel(action.step) && ` · ${timingLabel(action.step)}`}</p>
    {instruction !== action.title && <p>{instruction || t(strings.recipe.noInstruction)}</p>}
    <RecipeInputs inputs={action.inputs} />
    {action.outputs.length > 0 && <p className="recipe-step-output"><ArrowRight size={16} aria-hidden /> {action.outputs.map((output) => output.name).join(", ")}</p>}
    {(action.step.equipment.length > 0 || action.step.settings.length > 0) && <dl className="recipe-step-settings">
      {action.step.equipment.length > 0 && <div><dt>{t(strings.recipe.equipment)}</dt><dd>{action.step.equipment.join(", ")}</dd></div>}
      {action.step.settings.length > 0 && <div><dt>{t(strings.recipe.settings)}</dt><dd>{action.step.settings.join(", ")}</dd></div>}
    </dl>}
  </>;
}

export function RecipeMap({ graph, onOpenStep, focusedStep }: MapProps) {
  const { t } = useTranslation();
  const phone = useSyncExternalStore(subscribeToPhoneLayout, isPhone, () => false);
  if (!graph.steps.length) return <section className="recipe-panel"><h2>{t(strings.recipe.ingredients)}</h2><IngredientList graph={graph} /></section>;
  const joins = graph.steps.some((step) => step.dependencies.length > 1);
  const upstream = new Set(graph.steps.flatMap((step) => step.dependencies));
  const converges = joins
    && graph.steps.every((step) => step.missingDependencies.length === 0)
    && graph.steps.filter((step) => !upstream.has(step.number)).length === 1;
  const readingStep = focusedStep ?? graph.steps.length - 1;
  return <>
    <section className="recipe-map-section" aria-labelledby="recipe-flow-heading">
      <div className="recipe-section-heading"><h2 id="recipe-flow-heading">{t(converges ? strings.recipe.convergingFlow : strings.recipe.flow)}</h2>
        {joins && !converges && <p>{t(strings.recipe.joins)}</p>}
      </div>
      <MethodDiagram graph={graph} onOpenStep={onOpenStep} focusedStep={focusedStep} />
    </section>
    {phone ? <section className="recipe-map-section recipe-map-phone">
      <h2>{t(strings.recipe.ingredientPaths)}</h2>
      <details className="recipe-panel"><summary>{t(strings.recipe.fullIngredientList)}</summary><IngredientList graph={graph} /></details>
      <ol className="recipe-step-cards">{graph.steps.map((action) => <li className="recipe-panel" key={action.step.id}>
        <h3>{action.number}. {action.title}</h3>
        <StepDetails action={action} />
        <button type="button" className="recipe-control" onClick={() => onOpenStep(action.number - 1)}>{t(strings.recipe.openStep, { number: action.number })} <ArrowDown size={16} aria-hidden /></button>
      </li>)}</ol>
    </section> : <section className="recipe-map-section">
      <h2>{t(strings.recipe.allocations)}</h2>
      <AllocationMatrix graph={graph} onOpenStep={onOpenStep} />
    </section>}
    <div className="recipe-map-return">
      <p className="recipe-display-note"><Info size={17} aria-hidden /> {t(strings.recipe.mapScaleNote)}</p>
      <button type="button" className="recipe-control recipe-primary" onClick={() => onOpenStep(readingStep)}>{t(strings.recipe.openReadingStep, { number: readingStep + 1 })} <ArrowRight size={16} aria-hidden /></button>
    </div>
  </>;
}
