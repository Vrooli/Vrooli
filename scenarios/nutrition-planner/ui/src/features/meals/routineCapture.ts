import type { MealSlot } from "./mealSlot";

export type CapturedMeal = {
  id: string;
  slot: MealSlot;
  recurrence: string;
  name: string;
  sourceLine: string;
  foods: string[];
};

type RoutineQuestion = { kind: "quantity"; slot: MealSlot } | { kind: "duplicate" | "supplement" };

export type RoutineCaptureReview = {
  sourceText: string;
  meals: CapturedMeal[];
  supplements: string[];
  questions: RoutineQuestion[];
};

const SLOT_LINE = /^([^（(:：—-]+?)(?:\s*[(（]([^)）]+)[)）])?\s*[:：—-]\s*(.+)$/u;
const slots = new Map<string, MealSlot>([
  ["breakfast", "Breakfast"], ["morning", "Breakfast"], ["朝食", "Breakfast"], ["الإفطار", "Breakfast"],
  ["lunch", "Lunch"], ["midday", "Lunch"], ["昼食", "Lunch"], ["الغداء", "Lunch"],
  ["snack", "Snack"], ["afternoon snack", "Snack"], ["間食", "Snack"], ["وجبة خفيفة", "Snack"],
  ["dinner", "Dinner"], ["supper", "Dinner"], ["evening", "Dinner"], ["夕食", "Dinner"], ["العشاء", "Dinner"],
]);
const FOOD_WORDS = [
  "smoothie", "tofu", "beans", "bean", "lentils", "lentil", "rice", "pasta",
  "oats", "oatmeal", "yogurt", "eggs", "egg", "chicken", "fish", "salad",
  "soup", "bread", "nuts", "fruit", "vegetables", "crunchy snacks",
];

function detectedFoods(line: string): string[] {
  const lower = line.toLocaleLowerCase();
  return FOOD_WORDS.filter((food) => lower.includes(food));
}

export function reviewRoutine(sourceText: string): RoutineCaptureReview {
  const sourceLines = sourceText.split(/\r?\n/).map((line) => line.trim()).filter(Boolean);
  const meals: CapturedMeal[] = [];
  const supplements: string[] = [];

  for (const line of sourceLines) {
    const match = SLOT_LINE.exec(line);
    const slot = slots.get(match?.[1]?.trim().toLowerCase() ?? "");
    const description = match?.[3];
    if (slot && description) {
      meals.push({
        id: `meal-${meals.length + 1}`,
        slot,
        recurrence: match[2]?.trim() ?? "",
        name: description.trim(),
        sourceLine: line,
        foods: detectedFoods(description),
      });
      continue;
    }
    if (/\b(supplement|vitamin|mineral|capsule|tablet)\b|サプリメント|مكمّل غذائي/i.test(line)) supplements.push(line);
  }

  const questions = meals.map<RoutineQuestion>((meal) => ({ kind: "quantity", slot: meal.slot }));
  const names = new Map<string, number>();
  for (const meal of meals) names.set(meal.name.toLocaleLowerCase(), (names.get(meal.name.toLocaleLowerCase()) || 0) + 1);
  if ([...names.values()].some((count) => count > 1)) {
    questions.push({ kind: "duplicate" });
  }
  if (supplements.length) {
    questions.push({ kind: "supplement" });
  }

  return { sourceText, meals, supplements, questions };
}
