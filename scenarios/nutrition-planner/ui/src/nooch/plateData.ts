/*
 * The plate's food vocabulary (Web Studio redesign v3, `02-plate.js`).
 *
 * Every meal gets a face drawn from its own ingredients, seen from above, so a
 * meal never needs a photo to look finished. `FOOD` is how a food is drawn;
 * `IFOOD` maps the recipe library's own ingredient names onto a `FOOD` entry.
 * A meal with no hand-tuned art still gets a plate from this table.
 */

export type FoodShape = {
  /** Drawing kind (cube, round, leaf, base, …). */
  k: string;
  /** Primary colour. */
  c: string;
  /** Second tone. */
  d?: string;
  /** Radius for the round/coin/half/citrus kinds. */
  r?: number;
  /** Size multiplier for the main scatter. */
  s?: number;
  /** Texture drawn across a base bed (grain, dot, leaf, liquid, swirl, …). */
  tex?: string;
};

/** Ingredient name → [FOOD key, pieces at one portion | "base"]. */
export type IngredientFood = readonly [string] | readonly [string, number | "base"];

export const FOOD: Record<string, FoodShape> = {
  tofu: { k: "cube", c: "#F0DFB4", d: "#C98A3C" },
  tempeh: { k: "cube", c: "#C9A268", d: "#8E6431" },
  sweetpotato: { k: "cube", c: "#E58238", d: "#B9561F" },
  squash: { k: "cube", c: "#EBA23A", d: "#C27A1F" },
  potato: { k: "cube", c: "#E6CE94", d: "#B99A55" },
  beet: { k: "cube", c: "#A22E5A", d: "#74193C" },
  chickpea: { k: "round", c: "#DDB66C", d: "#B58A3E", r: 2.5 },
  pea: { k: "round", c: "#8DB750", d: "#5F8A2E", r: 1.9 },
  edamame: { k: "bean", c: "#9CC25A", d: "#6E963A" },
  corn: { k: "round", c: "#F3CF5A", d: "#D1A22B", r: 1.7 },
  blueberry: { k: "round", c: "#4A4E8C", d: "#2E3163", r: 2.1 },
  olive: { k: "round", c: "#3A3A2A", d: "#22221A", r: 2.2 },
  cherrytomato: { k: "half", c: "#D9452B", d: "#F08A5C", r: 3.1 },
  blackbean: { k: "bean", c: "#2C2623", d: "#4A3F3A" },
  kidney: { k: "bean", c: "#8A2F2A", d: "#B5524A" },
  whitebean: { k: "bean", c: "#F1E6C8", d: "#CDBB8E" },
  lentil: { k: "lentil", c: "#B87B3B", d: "#8A5522" },
  splitpea: { k: "lentil", c: "#B8B04A", d: "#8A842E" },
  spinach: { k: "leaf", c: "#3E7A45", d: "#28572F" },
  arugula: { k: "leaf", c: "#5E9440", d: "#3F6E2A" },
  lettuce: { k: "leaf", c: "#A9CC6A", d: "#7FA648", s: 1.5 },
  kale: { k: "leaf", c: "#2F6A4A", d: "#1F4A33" },
  basil: { k: "leaf", c: "#4F8F3F", d: "#356B2A", s: 0.8 },
  cilantro: { k: "sprig", c: "#4E9442", d: "#356B2A" },
  parsley: { k: "sprig", c: "#3F8A3C", d: "#2A6427" },
  scallion: { k: "ring", c: "#8FC060", d: "#E9F0C8" },
  cucumber: { k: "coin", c: "#9CC47A", d: "#DDEBB8", r: 3.6 },
  carrot: { k: "coin", c: "#EE8B2C", d: "#F6B261", r: 3 },
  radish: { k: "coin", c: "#D8456B", d: "#FBEDEE", r: 2.8 },
  banana: { k: "coin", c: "#F3E08A", d: "#F8ECB4", r: 3.5 },
  zucchini: { k: "coin", c: "#7FAE55", d: "#E4EDB6", r: 3.3 },
  lemon: { k: "citrus", c: "#F2CB3E", d: "#FBE892", r: 4.2 },
  lime: { k: "citrus", c: "#9CC043", d: "#D6E88A", r: 3.6 },
  avocado: { k: "wedge", c: "#B7C85E", d: "#6E8A33" },
  apple: { k: "wedge", c: "#F3EBC9", d: "#C8463A" },
  pear: { k: "wedge", c: "#EFE9BF", d: "#A9B852" },
  mango: { k: "wedge", c: "#F4B63F", d: "#E08A22" },
  broccoli: { k: "floret", c: "#4C8A3C", d: "#35662A" },
  cauliflower: { k: "floret", c: "#F2EAD3", d: "#D2C39C" },
  mushroom: { k: "cap", c: "#B79676", d: "#8A6B4E" },
  pepper: { k: "strip", c: "#D8402E", d: "#A82A1E" },
  yellowpepper: { k: "strip", c: "#F1B93A", d: "#C98F1F" },
  cabbage: { k: "strip", c: "#7D4A90", d: "#5A2F6A" },
  onion: { k: "strip", c: "#B0558A", d: "#7E3460" },
  eggplant: { k: "cube", c: "#5E3B66", d: "#F0E2C0" },
  tomato: { k: "chunk", c: "#D9482B", d: "#A82F1A" },
  walnut: { k: "chunk", c: "#9A6A44", d: "#6E4628", s: 0.8 },
  almond: { k: "bean", c: "#B98552", d: "#8A5C30" },
  peanut: { k: "round", c: "#D7A86A", d: "#A9773A", r: 1.8 },
  sesame: { k: "seed", c: "#F4E7BD" },
  blacksesame: { k: "seed", c: "#2B2622" },
  chia: { k: "seed", c: "#4A4038" },
  chili: { k: "seed", c: "#C9372A" },
  pepita: { k: "seed", c: "#6E9A3F" },
  cinnamon: { k: "dust", c: "#9A5A2B" },
  paprika: { k: "dust", c: "#C9472B" },
  yogurt: { k: "dollop", c: "#FBF6EA", d: "#E9DFC8" },
  guac: { k: "dollop", c: "#A9C25A", d: "#86A03D" },
  hummus: { k: "dollop", c: "#E6CD93", d: "#C9A865" },
  salsa: { k: "dollop", c: "#D4502F", d: "#A8351E" },
  soy: { k: "drizzle", c: "#4A2C1E" },
  tahini: { k: "drizzle", c: "#E8D5A6" },
  sriracha: { k: "drizzle", c: "#D8452B" },
  maple: { k: "drizzle", c: "#B8742B" },
  pb: { k: "drizzle", c: "#B98345" },
  miso: { k: "drizzle", c: "#C99A4E" },
  // bases
  rice: { k: "base", c: "#F3EAD2", d: "#D9CBA6", tex: "grain" },
  brownrice: { k: "base", c: "#D9BE8E", d: "#B5965F", tex: "grain" },
  quinoa: { k: "base", c: "#E2CFA0", d: "#BFA66C", tex: "dot" },
  millet: { k: "base", c: "#EBCB74", d: "#C9A548", tex: "dot" },
  barley: { k: "base", c: "#DDC59A", d: "#B89C68", tex: "grain" },
  oats: { k: "base", c: "#EADBB8", d: "#CDB98A", tex: "flake" },
  greens: { k: "base", c: "#7FAE4E", d: "#4F8236", tex: "leaf" },
  noodles: { k: "base", c: "#EFD79A", d: "#CFAE62", tex: "noodle" },
  pasta: { k: "base", c: "#EFCB7E", d: "#CFA24E", tex: "noodle" },
  chili_base: { k: "base", c: "#A93B24", d: "#7C2716", tex: "liquid" },
  curry: { k: "base", c: "#E0A13A", d: "#B87A1F", tex: "liquid" },
  tomatosauce: { k: "base", c: "#C8452A", d: "#9A2F1A", tex: "liquid" },
  broth: { k: "base", c: "#E3C98A", d: "#C2A35C", tex: "liquid" },
  greensoup: { k: "base", c: "#8FB257", d: "#6E8A3A", tex: "liquid" },
  squashsoup: { k: "base", c: "#EDA640", d: "#C98024", tex: "liquid" },
  soyyogurt: { k: "base", c: "#FAF4E6", d: "#E6DAC0", tex: "swirl" },
  smoothie: { k: "base", c: "#B57AA8", d: "#8E5682", tex: "swirl" },
};

export const IFOOD: Record<string, IngredientFood> = {
  "Firm tofu": ["tofu", 14], Tofu: ["tofu", 14], Tempeh: ["tempeh", 9], Edamame: ["edamame", 11],
  "Canned chickpeas": ["chickpea", 13], Chickpeas: ["chickpea", 13],
  "Cooked lentils": ["lentil", 22], Lentils: ["lentil", 22], "Split peas": ["splitpea", 22],
  "Canned black beans": ["blackbean", 11], "Canned kidney beans": ["kidney", 9], "Canned white beans": ["whitebean", 10],
  "Canned pinto beans": ["kidney", 10], Beans: ["blackbean", 10],
  Broccoli: ["broccoli", 6], Cauliflower: ["cauliflower", 6], Kale: ["kale", 5], Spinach: ["spinach", 6],
  Arugula: ["arugula", 5], "Butter lettuce": ["lettuce", 4], Lettuce: ["lettuce", 4],
  Mushrooms: ["mushroom", 8], "Sweet potato": ["sweetpotato", 9], "Butternut squash": ["squash", 9],
  Potato: ["potato", 8], Beet: ["beet", 7], Eggplant: ["eggplant", 6],
  Carrot: ["carrot", 6], Cucumber: ["cucumber", 6], Radish: ["radish", 5], Zucchini: ["zucchini", 6],
  "Red cabbage": ["cabbage", 6], Cabbage: ["cabbage", 6],
  "Cherry tomatoes": ["cherrytomato", 7], Tomato: ["tomato", 6], "Canned tomatoes": ["tomato", 5],
  Onion: ["onion", 5], "Red onion": ["onion", 5],
  "Bell pepper": ["pepper", 5], "Red pepper": ["pepper", 5], "Yellow pepper": ["yellowpepper", 5],
  Avocado: ["avocado", 4], Lemon: ["lemon", 1], Lime: ["lime", 1], Apple: ["apple", 5], Pear: ["pear", 5],
  Banana: ["banana", 7], Mango: ["mango", 5],
  "Frozen berries": ["blueberry", 11], Blueberries: ["blueberry", 11], Strawberries: ["cherrytomato", 8],
  Berries: ["blueberry", 11], Raspberries: ["cherrytomato", 9],
  Corn: ["corn", 11], Peas: ["pea", 12], Olives: ["olive", 8],
  Walnuts: ["walnut", 6], Almonds: ["almond", 6], Peanuts: ["peanut", 8], Cashews: ["almond", 6], Pecans: ["walnut", 6],
  "Sesame seeds": ["sesame"], "Black sesame seeds": ["blacksesame"], "Chia seeds": ["chia"],
  "Pumpkin seeds": ["pepita", 14], "Sunflower seeds": ["pepita", 14], "Hemp seeds": ["chia"],
  "Chili powder": ["chili"], Paprika: ["paprika"], Cinnamon: ["cinnamon"], Turmeric: ["cinnamon"],
  Basil: ["basil", 5], "Flat-leaf parsley": ["parsley", 5], Cilantro: ["cilantro", 5], Scallions: ["scallion", 6],
  Chives: ["scallion", 5], Mint: ["basil", 5],
  Tahini: ["tahini"], "Peanut butter": ["pb"], "White miso": ["miso"], Tamari: ["soy"], "Soy sauce": ["soy"],
  "Maple syrup": ["maple"], Sriracha: ["sriracha"],
  "Soy yogurt": ["soyyogurt", "base"], "Coconut yogurt": ["soyyogurt", "base"], Yogurt: ["soyyogurt", "base"],
  Hummus: ["hummus"], Guacamole: ["guac"], Salsa: ["salsa"],
  // beds, when a meal does not name one
  "Brown rice": ["brownrice", "base"], Rice: ["rice", "base"], Quinoa: ["quinoa", "base"], Millet: ["millet", "base"],
  Barley: ["barley", "base"], "Rolled oats": ["oats", "base"], Oats: ["oats", "base"],
  "Whole-wheat pasta": ["pasta", "base"], Pasta: ["pasta", "base"], Noodles: ["noodles", "base"],
  "Whole-grain bread": ["barley", "base"], Greens: ["greens", "base"], Broth: ["broth", "base"],
  // not drawn: cooking liquids, wraps and packaging
  "Soy milk": ["skip"], "Almond milk": ["skip"], "Oat milk": ["skip"], Water: ["skip"], "Olive oil": ["skip"],
  Garlic: ["skip"], "Pea protein": ["skip"], "Whole-wheat wraps": ["skip"], "Corn tortillas": ["skip"], "Curry powder": ["skip"],
};

export const IFOOD_BASE = [
  "brownrice", "rice", "quinoa", "millet", "barley", "oats", "pasta", "noodles", "greens", "broth", "soyyogurt",
];

const SMOOTHIE_TINT: ReadonlyArray<readonly [readonly string[], readonly [string, string]]> = [
  [["Frozen berries", "Blueberries", "Berries", "Raspberries"], ["#B57AA8", "#8E5682"]],
  [["Strawberries"], ["#D9809A", "#B65C77"]],
  [["Mango"], ["#F0B24A", "#CF8A22"]],
  [["Spinach", "Kale", "Greens"], ["#8FBE63", "#699538"]],
  [["Banana"], ["#EBD79A", "#CDB46C"]],
];

export function smoothieColor(names: readonly string[]): [string, string] | null {
  for (const [keys, tint] of SMOOTHIE_TINT) if (names.some((name) => keys.includes(name))) return [tint[0], tint[1]];
  return null;
}

export const CERAMIC: Record<string, readonly [string, string, string]> = {
  cream: ["#F4ECDB", "#E3D7BE", "#FFFBF1"],
  sage: ["#C5D0B6", "#A9B899", "#DCE4D0"],
  clay: ["#D69A78", "#BC7C5A", "#E9BBA0"],
  sky: ["#C2D2D6", "#A3B8BE", "#DAE5E8"],
  char: ["#4A4D45", "#373A33", "#63665C"],
  sand: ["#E6D2A8", "#CDB583", "#F2E4C4"],
};
export const CERAMIC_KEYS = Object.keys(CERAMIC);

/** Footprint (visual radius) per drawing kind, used to space the scatter. */
export const FOOT: Record<string, number> = {
  cube: 4.3, round: 2.9, bean: 3.4, lentil: 1.9, leaf: 4.6, sprig: 3.2, ring: 2.5, coin: 3.6, half: 3.4,
  citrus: 4.4, wedge: 4.6, floret: 3.9, cap: 3.9, strip: 4.4, chunk: 3.7, dollop: 6.4,
};
