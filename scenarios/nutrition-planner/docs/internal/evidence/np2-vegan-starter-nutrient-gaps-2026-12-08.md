# Vegan starter nutrient coverage audit — 2026-12-08

## Scope and method

This report covers the eighteen source recipes in `api/internal/starter/recipes.go` whose recipe group includes `plant`. Each ingredient reference was checked against the 15 nutrient columns in `api/internal/starter/foods.csv`. A nonblank value, including an explicit zero, counts as reported; a blank cell remains unknown. This is source-catalog coverage, not a claim that a real person's diet is complete, and it does not include user-created recipes or nutrients outside the pinned columns.

Source hashes at audit time:

- `recipes.go`: `fb0833b35abf3539aa711570e7309b436a3ada8a554ac2d63ba511eec0133332`
- `foods.csv`: `5f17502115abf33a7ae4be4152aa8337abdbdbf3c88c2b29a1024356a831c1d6`

The food rows retain USDA FoodData Central IDs and source URLs. Empty cells were preserved as missing rather than imputed as zero. The lentil, quinoa, and spinach rows added in this work use SR Legacy April 2018 records; the audit does not assume every older row belongs to that release.

## Findings

| Vegan starter | Ingredient references | Reported nutrient cells | Missing pinned nutrient evidence |
| --- | ---: | ---: | --- |
| Sesame tofu bowl | 6 | 89 / 90 | Vitamin A: firm tofu |
| Crispy tofu bowls | 9 | 134 / 135 | Vitamin A: firm tofu |
| Smoky bean chili | 9 | 135 / 135 | None in the 15 pinned columns |
| Cinnamon pear oats | 6 | 86 / 90 | Vitamin A, vitamin D, folate equivalents: chia seeds; vitamin C: unsweetened soy milk |
| Savory tofu scramble | 9 | 134 / 135 | Vitamin A: firm tofu |
| Lentil quinoa spinach pilaf | 10 | 150 / 150 | None in the 15 pinned columns |
| Lemon chickpea salad | 8 | 120 / 120 | None in the 15 pinned columns |
| Tomato chickpea curry | 8 | 120 / 120 | None in the 15 pinned columns |
| Chia pear pudding | 5 | 71 / 75 | Vitamin A, vitamin D, folate equivalents: chia seeds; vitamin C: unsweetened soy milk |
| Black bean tacos | 9 | 134 / 135 | Vitamin D: corn tortillas |
| Miso mushroom noodles | 8 | 112 / 120 | Vitamin A: firm tofu; vitamins A, C, B-12: shiitake mushrooms; vitamins A, D, C, B-12: whole-grain pasta |
| Apple walnut baked oats | 7 | 101 / 105 | Vitamin A, vitamin D, folate equivalents: chia seeds; vitamin C: unsweetened soy milk |
| Black bean sweet potato hash | 10 | 150 / 150 | None in the 15 pinned columns |
| Roasted chickpea and sweet potato bowls | 11 | 165 / 165 | None in the 15 pinned columns |
| Tomato spinach chickpeas over quinoa | 9 | 135 / 135 | None in the 15 pinned columns |
| Lemon lentil quinoa salad | 9 | 135 / 135 | None in the 15 pinned columns |
| Edamame brown rice salad | 9 | 135 / 135 | None in the 15 pinned columns |
| Lentil tomato pasta | 10 | 146 / 150 | Vitamins A, D, C, B-12: whole-grain pasta |
| **Total** | **152** | **2252 / 2280** | **28 cells missing** |

All eighteen meals have a reported protein value for every ingredient reference. Eight meals have complete evidence across the currently pinned 15 columns. The remaining gaps are localized to tofu, chia seeds, soy milk, corn tortillas, shiitake mushrooms, and whole-grain pasta; this report does not estimate replacements or assert that those foods contain zero of the missing nutrients.

The new edamame row uses USDA FoodData Central SR Legacy record 168411, “Edamame, frozen, prepared,” with its per-100 g nutrient values and explicit reported zeros. The record is public-domain USDA data; see [FoodData Central record 168411](https://fdc.nal.usda.gov/food-details/168411/nutrients) and the [SR 28 edamame report](https://www.ars.usda.gov/ARSUserFiles/80400535/Data/SR/SR28/reports/sr28fg11.pdf#page=741).

## Limits and next evidence

This is a reproducible snapshot of the twenty-recipe starter source (eighteen vegan), far below NP2's requirement for 101 distinct, usable vegan meals with individually reviewed, exact-revision artwork. It does not establish ingredient mapping correctness beyond pinned USDA identity, allergen-review completeness, full nutrient coverage, or nutrient adequacy. Any new label or source evidence should be attached to the matching food revision and reviewed before changing a blank value. Regenerate this audit whenever either hashed source changes.
