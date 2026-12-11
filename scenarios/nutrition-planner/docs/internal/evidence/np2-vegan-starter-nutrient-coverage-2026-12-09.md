# Vegan starter nutrient coverage audit — 2026-12-09

## Scope and method

This report covers all current source recipes in `api/internal/starter/recipes.go`
whose group includes `plant`. The source contains 25 such recipes. Each
ingredient reference was checked against all 33 nutrient fields in
`api/internal/starter/foods.csv`. A nonblank value, including an explicit zero,
counts as reported; a blank remains unknown. This is source-catalog coverage,
not a claim that the installed collection, a person's full diet, or a weekly
plan is nutritionally complete.

Source hashes for this audit:

- `recipes.go`: `d7c68804eed00edc7f4922cd233c1bb8f64ad6543de48993c47552a2ba83f911`
- `foods.csv`: `c6163362810f8ab7baeff1eeffbd73e6d46eccdef92a32b23c025ed5bdffa4c4`

The 25 plant recipes contain 212 ingredient references and 6,996 possible
ingredient/nutrient cells. Of these, 6,511 are reported (93.1%); 485 remain
unknown. No recipe ingredient reference is missing a food row. Repeated use of
an ingredient across recipes is counted once per recipe reference. This audit
does not infer from blanks or substitute data across food preparations.

## Per-recipe coverage

| Vegan starter | Ingredient refs | Reported cells |
| --- | ---: | ---: |
| Miso mushroom noodles | 8 | 230 / 264 |
| Lentil tomato pasta | 10 | 310 / 330 |
| Lemon lentil rice pilaf | 11 | 347 / 363 |
| Tomato carrot lentil stew | 7 | 217 / 231 |
| Black bean tacos | 9 | 279 / 297 |
| Chia pear pudding | 5 | 133 / 165 |
| Banana walnut oatmeal | 5 | 156 / 165 |
| Apple walnut baked oats | 7 | 196 / 231 |
| Tomato chickpea curry | 8 | 252 / 264 |
| Sesame tofu bowl | 6 | 180 / 198 |
| Crispy tofu bowls | 9 | 276 / 297 |
| Smoky bean chili | 9 | 284 / 297 |
| Cinnamon pear oats | 6 | 164 / 198 |
| Savory tofu scramble | 9 | 278 / 297 |
| Lentil quinoa spinach pilaf | 10 | 318 / 330 |
| Black bean sweet potato hash | 10 | 318 / 330 |
| Roasted chickpea and sweet potato bowls | 11 | 348 / 363 |
| Lemon chickpea salad | 8 | 251 / 264 |
| Tomato spinach chickpeas over quinoa | 9 | 285 / 297 |
| Lemon lentil quinoa salad | 9 | 284 / 297 |
| Edamame brown rice salad | 9 | 283 / 297 |
| Tofu edamame crunch bowl | 10 | 308 / 330 |
| Black bean edamame quinoa bowl | 11 | 349 / 363 |
| Savory tofu edamame breakfast bowl | 9 | 266 / 297 |
| Soy oat protein overnight jars | 7 | 199 / 231 |
| **Total** | **212** | **6,511 / 6,996** |

## Missing evidence by nutrient

Counts below are ingredient references with a blank value, not unique food
identities. The food IDs identify where the current source catalog needs a
preparation-specific source or label.

| Nutrient | Missing refs | Ingredient IDs with missing values |
| --- | ---: | --- |
| Vitamin A | 13 | chia, pasta-whole-grain-dry, shiitake-mushrooms, tofu |
| Vitamin D | 8 | chia, corn-tortilla, lentils-dry, pasta-whole-grain-dry |
| Vitamin C | 9 | lentils-dry, pasta-whole-grain-dry, shiitake-mushrooms, silk-unsweet-soymilk, soy-milk |
| Vitamin B12 | 3 | pasta-whole-grain-dry, shiitake-mushrooms |
| Folate equivalents | 4 | chia |
| Iodine | 123 | black-pepper, broccoli, canned-tomatoes, carrot, chia, chili-powder, cinnamon, corn-tortilla, cucumber, curry-powder, edamame, lemon-juice, lentils-dry, maple-syrup, miso, oats, olive-oil, paprika, parsley, pasta-whole-grain-dry, rice-dry, sesame-seeds, shiitake-mushrooms, soy-sauce, sweet-potato, tamari, tofu |
| Phosphorus | 3 | soy-milk |
| Zinc | 5 | silk-unsweet-soymilk, soy-milk |
| Selenium | 7 | corn-tortilla, kidney-beans, silk-unsweet-soymilk, soy-milk |
| Copper | 5 | silk-unsweet-soymilk, soy-milk |
| Manganese | 5 | silk-unsweet-soymilk, soy-milk |
| Vitamin E | 11 | corn-tortilla, shiitake-mushrooms, soy-milk, tofu |
| Vitamin K | 17 | chia, corn-tortilla, shiitake-mushrooms, silk-unsweet-soymilk, soy-milk, tofu |
| Thiamin | 5 | silk-unsweet-soymilk, soy-milk |
| Riboflavin | 3 | soy-milk |
| Niacin | 5 | silk-unsweet-soymilk, soy-milk |
| Vitamin B6 | 9 | chia, silk-unsweet-soymilk, soy-milk |
| Choline | 23 | chia, chickpeas, corn-tortilla, pasta-whole-grain-dry, shiitake-mushrooms, silk-unsweet-soymilk, soy-milk, tofu |
| Omega-3 ALA | 160 | multiple ingredient identities; unreported in the pinned SR Legacy or current manufacturer-label rows |
| Omega-3 EPA | 17 | chia, corn-tortilla, shiitake-mushrooms, silk-unsweet-soymilk, soy-milk, tofu |
| Omega-3 DHA | 17 | chia, corn-tortilla, shiitake-mushrooms, silk-unsweet-soymilk, soy-milk, tofu |
| Niacin equivalents | 27 | banana, lemon-juice, lentils-dry, maple-syrup, pasta-whole-grain-dry, silk-unsweet-soymilk, soy-milk |
| Omega-6 LA | 6 | shiitake-mushrooms, silk-unsweet-soymilk, soy-milk |

All 25 recipes have reported energy and protein values for every ingredient
reference. Blank cells elsewhere remain unknown, including foods that may
contribute negligible amounts. Explicit zeros only come from source records.
The current source inventory is 25 vegan recipes, well below NP2's floor of 101
distinct usable meals. The qualifying installed count and individually
review-complete image count remain unmeasured; source recipes alone do not meet
those gates.

## Iodine evidence added after the prior snapshot

Food evidence revision 11 includes the Release 4 reported means for these
matching food preparations (all values are µg/100 g):

| Food identity | Release 4 match | n | Mean | Range |
| --- | --- | ---: | ---: | ---: |
| Apple, red, with peel, raw | NDB 09003 | 35 | 0.1 | 0.0–0.6 |
| Avocado, raw | NDB 09037 | 35 | 0.2 | 0.0–3.4 |
| Garlic, raw | NDB 11215 | 6 | 1.0 | 0.0–3.1 |
| Onion, mature, raw | NDB 11282 | 35 | 0.3 | 0.0–1.6 |
| Pear, with peel, raw | NDB 09252 | 35 | 0.1 | 0.0–0.7 |
| Spinach, raw | NDB 11457 | 27 | 6.7 | 1.6–40 |
| Tomato, raw | NDB 11529 | 35 | 0.2 | 0.0–1.2 |
| Walnuts, shelled | NDB 12155 | 23 | 0.0 | 0.0–0.0 |
| Brown rice, cooked | NDB 20041 | 28 | 0.0 | 0.0–0.0 |
| Quinoa, cooked | NDB 20137 | 3 | 0.0 | 0.0–0.0 |
| Black beans, canned, drained | FDA TDS 527 | 3 | 0.0 | 0.0–0.0 |
| Chickpeas, canned, drained | FDA TDS 545 | 1 | 0.0 | not reported |
| Kidney beans, canned, drained | FDA TDS 528 | 3 | 0.0 | 0.0–0.0 |
| Lentils, dry, cooked | FDA TDS 546 | 1 | 0.0 | not reported |

These reported means are distinct from unreported iodine cells. The source is the
[USDA/FDA/ODS-NIH iodine database, Release 4 per 100 g](https://www.ars.usda.gov/ARSUserFiles/80400535/Data/Iodine/IODINE_DATABASE_RELEASE_4_PER_100G.pdf).
The same database reports iodized table salt (NDB 02047) at a mean of
5,213 µg/100 g across 26 samples, with a 3,410–8,900 µg/100 g range. The
starter keeps generic table salt's iodine blank and records this mean only on a
separate `iodized-salt` food. Because the mean does not identify the operator's
package, the iodine value is tagged as an estimate: it is visible with its
source, but it does not count as known iodine in coverage or target fitting.
Ten current recipes use the iodized-salt identity and retain a note to check the
package label. A user supplied label can replace this population estimate with
product-specific evidence.
Other recipe ingredients with different or unmeasured preparations remain
unknown. In particular, the bundled `soy-milk` SR Legacy row currently carries
1.3 µg/100 g from soy milk NDB 16222, reported in earlier work as a direct
match. Release 4 has no soy-milk row, so that value is not independently
re-established there; its nutrient source remains the earlier NDB citation.
The separate Silk product row carries 6.25 µg/100 g from a June 2026
manufacturer label and is not a generic soy-milk estimate.

## USDA banana walnut oatmeal adaptation

`Banana walnut oatmeal` adapts USDA's four-serving recipe in *Healthy Eating
on a Budget*, p. 7. Its notes explicitly allow replacing the reconstituted
nonfat dry milk with 2 cups water; the Nooch version uses this vegan option
with the listed 2¾ cups water. Ingredient weights are 162 g oats, 236 g edible
banana, 40 g maple syrup, 14 g walnuts, 0.3 g iodized salt, and 1,124 g water.
The oats are pinned at 81 g per USDA cup; banana is FDC 173944, “Bananas,
raw.” The USDA SR 28 record reports 89 kcal, 1.09 g protein, 8.7 mg vitamin C,
20 µg folate DFE, and 0 µg vitamin B12 per 100 g; iodine and niacin equivalents
are unreported. The recipe calculates 254.895 kcal and 6.5059 g protein per
serving from its ingredient rows, with iodine incomplete.

Sources: [USDA Healthy Eating on a Budget, p. 7](https://myplate-prod.azureedge.us/sites/default/files/cookbooks/HealthyEatingonaBudgetCookbook_0.pdf#page=7); [USDA SR 28 banana record](https://www.ars.usda.gov/ARSUserFiles/80400535/Data/SR/SR28/reports/sr28fg09.pdf#page=147).

The soy-milk data keep generic USDA FoodData Central evidence separate from the
dated Silk manufacturer label. The edamame row uses USDA FoodData Central SR
Legacy record 168411, “Edamame, frozen, prepared”; the public record is at
[FoodData Central](https://fdc.nal.usda.gov/food-details/168411/nutrients).

Regenerate this report whenever either hashed source changes. It measures
reported cells only; it does not establish recipe distinctness, usable cooking
instructions, allergen completeness, image quality, installed catalog
coverage, or real-week nutrition adequacy.

## Preparation-specific follow-up — shiitake

The miso mushroom noodles recipe uses sliced shiitake and sears them until
tender, while the pinned food row is FDC 169242, “Mushrooms, shiitake, raw.”
The USDA SR 28 report has a separate cooked-without-salt record (NDB 11269;
FDC 168437). It reports vitamin A as 0 µg RAE, vitamin C as 0.3 mg, and
vitamin B-12 as 0.00 µg per 100 g. This is evidence for a cooked preparation;
it must not be copied into the existing raw row. The recipe currently weighs
the ingredient before cooking and the catalog has no cooked-yield conversion,
so adopting this record safely requires a distinct cooked shiitake food
identity/revision plus a clear mapping from recipe purchase weight to the
cooked nutrient basis. No source data was changed in this follow-up.

Source: [USDA SR 28, “Mushrooms, shiitake, cooked, without salt”](https://www.ars.usda.gov/ARSUserFiles/80400535/Data/SR/SR28/reports/sr28fg11.pdf#page=1024).

## Raw lentil identity

The starter food source now includes USDA SR Legacy FDC 172420, “Lentils,
raw,” as `lentils-dry`, separate from FDC 172421 cooked lentils. Its reported
per-100 g values include 352 kcal, 24.63 g protein, 63.35 g carbohydrate,
10.7 g fiber, 479 µg folate DFE, and 96.4 mg choline. USDA-reported vitamin
B-12 is an evidenced zero; iodine, vitamin D, vitamin C, ALA, and niacin
equivalents are blank/unreported and remain unknown. The record is in the USDA
[SR Legacy archive](https://fdc.nal.usda.gov/fdc-datasets/FoodData_Central_sr_legacy_food_csv_2018-04.zip)
and its [FDC detail URL](https://fdc.nal.usda.gov/food-details/172420/nutrients)
currently returns 404. Do not use the raw row as cooked lentil nutrition or
infer dry-to-cooked yield from nutrient values.

## USDA lentil stew adaptation

`Tomato carrot lentil stew` adapts the USDA 2009 Maryland Food Supplement
Nutrition Education Program recipe in *Healthy Eating on a Budget*, page 19.
The USDA batch is ten servings and lists a 16-ounce bag each of dry lentils
and frozen sliced carrots, three 14.5-ounce cans diced tomatoes, three cups
water, two teaspoons oil, one onion, garlic powder, and chili powder. The Nooch
four-serving source uses 40% of those package weights: 181.4 g lentils,
181.4 g carrots, and 493.2 g tomatoes; water is 710 g. It substitutes 3 g fresh
garlic, which the USDA note explicitly permits, and uses no-salt-added tomato
food evidence. Dry lentils use FDC 172420; this is cooked as a single-pot stew
and has no borrowed dry-to-cooked yield conversion.

The Nooch nutrition calculation comes from the pinned ingredient food rows:
219.967 kcal and 12.90111 g protein per serving. This differs from the USDA
source recipe's own nutrient panel because its preparation and input values
are not silently copied into Nooch's ingredient data. Lentil tenderness can
vary by age/storage, so the method uses tenderness as the stop point and allows
additional hot water. Iodine remains incomplete because these food identities
do not provide supported iodine values.

Source: [USDA, *Healthy Eating on a Budget*, p. 19](https://myplate-prod.azureedge.us/sites/default/files/cookbooks/HealthyEatingonaBudgetCookbook_0.pdf#page=19).
