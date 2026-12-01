import type { Recipe, RecipeIngredient, RecipeMethod, RecipeStep } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { scaleAmount } from "./scaling";

type IngredientInput = { kind: "ingredient"; id: string; ingredient: RecipeIngredient; name: string; amount?: string; split: boolean };
type ComponentInput = { kind: "component"; id: string; name: string; producer: number };
type UnresolvedInput = { kind: "unresolved"; id: string; name: string };
export type GraphInput = IngredientInput | ComponentInput | UnresolvedInput;

export type GraphStep = {
  step: RecipeStep;
  title: string;
  number: number;
  stage: number;
  dependencies: number[];
  missingDependencies: string[];
  inputs: GraphInput[];
  outputs: { id: string; name: string }[];
};

export function readableName(value: string) {
  return value.replace(/[_-]+/g, " ");
}

export function isValidYield(value: string) {
  return /^(?:0|[1-9]\d{0,11})(?:\.\d{1,6})?$/.test(value.trim()) && Number(value) > 0;
}

export function servingUnitForAmount(unit: string, amount: string) {
  return /^servings?$/i.test(unit.trim()) ? i18n.t(strings.kitchen.servingUnit, { count: Number(amount) }) : unit;
}

export function quantityAtYield(amount: string, canonicalYield: string, targetYield: string) {
  if (!amount.trim() || amount.trim().toLowerCase() === "unknown") return undefined;
  if (!/^\d+(\.\d+)?$/.test(amount.trim())) return amount.trim();
  if (!canonicalYield.trim() && !targetYield.trim()) return amount.trim();
  return scaleAmount(amount, canonicalYield, targetYield);
}

export function ingredientQuantity(amount: string | undefined, unit: string) {
  return [amount ?? i18n.t(strings.recipe.amountUnknown), unit].filter(Boolean).join(" ");
}

export function buildMethodGraph(recipe: Recipe, method: RecipeMethod | undefined, targetYield: string) {
  const byID = new Map(recipe.ingredients.map((ingredient) => [ingredient.id, ingredient]));
  const byName = new Map<string, RecipeIngredient | undefined>();
  recipe.ingredients.forEach((ingredient) => {
    if (ingredient.name) byName.set(ingredient.name, byName.has(ingredient.name) ? undefined : ingredient);
  });
  const findIngredient = (input: string) => byID.get(input) ?? byName.get(input);
  const steps = method?.steps ?? [];
  const useCounts = new Map<string, number>();
  const references = steps.map((step) => {
    const allocations = new Map(step.allocations.map((allocation) => [allocation.ingredientId, allocation.amount]));
    const inputs = new Map(step.inputs.map((id) => [findIngredient(id)?.id ?? id, id]));
    allocations.forEach((_, id) => inputs.set(id, id));
    inputs.forEach((_, id) => useCounts.set(id, (useCounts.get(id) ?? 0) + 1));
    return { inputs, allocations };
  });
  const positions = new Map(steps.map((step, index) => [step.id, index + 1]));
  const producers = new Map(steps.flatMap((step, index) => step.outputs.map((id) => [id, index + 1] as const)));
  const graph: GraphStep[] = [];

  references.forEach(({ inputs: inputRefs, allocations }, index) => {
    const step = steps[index];
    if (!step) return;
    const number = index + 1;
    const dependencies = new Set<number>();
    const missingDependencies: string[] = [];
    step.dependsOn.forEach((id) => {
      const dependency = positions.get(id);
      if (dependency && dependency < number) dependencies.add(dependency);
      else missingDependencies.push(id);
    });
    const inputs = Array.from(inputRefs, ([id, ref]): GraphInput => {
      const ingredient = findIngredient(ref);
      if (ingredient) {
        const split = (useCounts.get(id) ?? 0) > 1;
        const allocation = allocations.get(id);
        return { kind: "ingredient", id, ingredient, name: ingredient.name || id, split, amount: quantityAtYield(allocation ?? (split ? "" : ingredient.amount), recipe.canonicalYield, targetYield) };
      }
      const producer = producers.get(ref);
      if (producer && producer < number) {
        dependencies.add(producer);
        return { kind: "component", id: ref, name: readableName(ref), producer };
      }
      return { kind: "unresolved", id: ref, name: readableName(ref) };
    });

    graph.push({
      step,
      title: step.title.trim() || step.instruction.trim() || readableName(step.id) || i18n.t(strings.recipe.untitledStep, { number }),
      number,
      stage: Math.max(-1, ...Array.from(dependencies, (dependency) => graph[dependency - 1]?.stage ?? -1)) + 1,
      dependencies: Array.from(dependencies).sort((a, b) => a - b),
      missingDependencies,
      inputs,
      outputs: step.outputs.map((id) => ({ id, name: readableName(id) })),
    });
  });

  return {
    steps: graph,
    ingredients: recipe.ingredients.map((ingredient) => ({
      ingredient,
      amount: quantityAtYield(ingredient.amount, recipe.canonicalYield, targetYield),
      uses: useCounts.get(ingredient.id) ?? 0,
    })),
  };
}

export type MethodGraph = ReturnType<typeof buildMethodGraph>;

export function methodTiming(graph: MethodGraph) {
  const active = graph.steps.reduce((sum, { step }) => sum + (step.activeMinutes ?? 0), 0);
  const hasDuration = ({ step }: GraphStep) => step.activeMinutes !== undefined || step.passiveMinutes !== undefined;
  const complete = graph.steps.length > 0 && graph.steps.every((step) => hasDuration(step) && !step.missingDependencies.length);
  if (!graph.steps.some(hasDuration)) return { complete: false };
  if (!complete) return { active, complete };
  // The longest dependency chain and the single cook's total active work
  // bound elapsed time without assuming which appliances can run together.
  const finishes = new Map<number, number>();
  for (const { number, dependencies, step } of graph.steps) {
    const start = Math.max(0, ...dependencies.map((dependency) => finishes.get(dependency) ?? 0));
    finishes.set(number, start + (step.activeMinutes ?? 0) + (step.passiveMinutes ?? 0));
  }
  return { active, elapsed: Math.max(active, ...finishes.values()), complete };
}

export function dependencyLabel(step: GraphStep) {
  if (step.missingDependencies.length) return i18n.t(strings.recipe.unresolvedDependency, { ids: step.missingDependencies.join(", ") });
  if (!step.dependencies.length) return i18n.t(strings.recipe.startAnytime);
  if (step.dependencies.length === 1) return i18n.t(strings.recipe.afterStep, { number: step.dependencies[0] });
  return i18n.t(strings.recipe.afterSteps, { numbers: step.dependencies.join(" + ") });
}

export function timingLabel(step: RecipeStep) {
  return [
    step.activeMinutes ? i18n.t(strings.recipe.activeMinutes, { minutes: step.activeMinutes }) : "",
    step.passiveMinutes ? i18n.t(strings.recipe.waitingMinutes, { minutes: step.passiveMinutes }) : "",
  ].filter(Boolean).join(" · ");
}
