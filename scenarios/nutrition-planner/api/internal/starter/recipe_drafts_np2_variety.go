package starter

import "nutrition-planner/internal/recipe"

// np2VarietyDrafts adds four original preparations that use the expanded food
// evidence. They stay isolated from the product catalog until reviewed.
func np2VarietyDrafts() []meal {
	stove, oven := ids("stove"), ids("oven")
	note := "Original vegan meal draft; original_recipe_owner_review_required. Culinary, provenance, and imagery review remain open; verify package labels and cross-contact information."
	return []meal{
		{"np2-variety-split-pea-hand-pies", recipe.CreateInput{
			Name: "Curried split pea hand pies", MealSlots: ids("lunch", "snack"), CanonicalYield: "2", Groups: []string{"plant"}, Notes: note,
			Ingredients: []recipe.Ingredient{
				ingredient("split-peas-cooked", "Cooked split peas", "240", "drained"),
				ingredient("carrot", "Carrot", "100", "finely diced"),
				ingredient("curry-powder", "Curry powder", "3", "check blend label"),
				ingredient("whole-wheat-flour", "Whole-wheat flour", "180", "plus a little for dusting"),
				ingredient("olive-oil", "Olive oil", "20", "8 g for the filling, 8 g for the dough, and 4 g for brushing the pies"),
				ingredient("onion", "Onion", "60", "finely diced"),
				ingredient("water", "Water", "100", "15 g for the filling; use 70 g for the dough and reserve up to 15 g to adjust it"),
			},
			Methods: []recipe.Method{{ID: "hand-pies", Name: "Baked split pea hand pies", PreparationMode: "cooking", RequiredAppliances: ids("stove", "oven"), Steps: []recipe.MethodStep{
				step("cook-filling", "Cook and cool the filling", "Warm 8 g of the olive oil in a skillet over medium heat. Add onion, carrot, and 15 g water; cover and soften for about 8 minutes, stirring once or twice. Stir in curry powder and split peas, mash lightly so the filling holds together, and cook until steaming. Spread in a shallow dish and cool completely before filling the pastry; if it is still warm after 30 minutes, refrigerate it until cool.", 8, 30, stove, ids("onion", "carrot", "water", "olive-oil", "curry-powder", "split-peas-cooked"), nil, ids("pea-filling")),
				step("make-dough", "Mix and rest the dough", "In a bowl, rub 8 g olive oil into the flour until it looks like coarse crumbs. Add 70 g cold water and mix until shaggy. Knead gently for 1 minute; if the dough cracks when pressed or has dry flour, knead in up to 15 g more water, 5 g at a time. The dough uses 70–85 g water total. Cover and rest for 20 minutes.", 7, 20, nil, ids("whole-wheat-flour", "olive-oil", "water"), ids("cook-filling"), ids("hand-pie-dough")),
				step("form-hand-pies", "Fill and seal the pies", "Heat the oven to 200 C (400 F). For the listed two servings, divide the rested dough into four equal pieces; when scaling, make two pies per serving (for example, two pies for one serving or eight for four servings). On a lightly floured surface, roll each into a 15 cm round about 2 mm thick. Put about 100 g cooled filling on one half of each round, leaving a 1 cm border. Fold the dough over, press out air, and crimp the edge firmly with a fork.", 12, 0, nil, ids("hand-pie-dough", "pea-filling", "whole-wheat-flour"), ids("make-dough"), ids("formed-hand-pies")),
				step("bake-hand-pies", "Bake until golden and crisp", "Arrange the pies on a lined baking tray and brush each top lightly with the reserved 4 g olive oil. For four servings, use two trays or bake in batches, leaving room around each pie; swap rack positions and turn the trays front-to-back halfway through. Bake until the tops and undersides are golden and crisp, checking at 25 minutes and adding time if needed. Rest for 10 minutes before serving two pies per person.", 2, 35, oven, ids("formed-hand-pies", "olive-oil"), ids("form-hand-pies"), ids("np2-variety-split-pea-hand-pies")),
			}}},
		}},
		{"np2-variety-bok-choy-mung-wraps", recipe.CreateInput{
			Name: "Bok choy and mung bean lettuce cups", MealSlots: ids("lunch"), CanonicalYield: "2", Groups: []string{"plant"}, Notes: note + " Keep the filled leaves chilled for transport.",
			Ingredients: []recipe.Ingredient{
				ingredient("bok-choy-raw", "Bok choy", "180", "separate six large leaves; thinly slice the stems"),
				ingredient("mung-beans-cooked", "Cooked mung beans", "180", "cooled"),
				ingredient("carrot", "Carrot", "80", "cut into fine matchsticks"),
				ingredient("tamari", "Tamari", "15", "check label"),
				ingredient("lemon-juice", "Lemon juice", "15", "fresh"),
			},
			Methods: []recipe.Method{{ID: "lettuce-cups", Name: "Cold mung bean lettuce cups", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("prepare-cup-filling", "Prepare the filling", "Keep six bok choy leaves whole. Toss the sliced stems and carrot with cooked mung beans, tamari, and lemon juice.", 7, 0, nil, ids("bok-choy-raw", "mung-beans-cooked", "carrot", "tamari", "lemon-juice"), nil, ids("mung-cup-filling")),
				step("fill-leaves", "Fill the leaves", "Spoon the mixture into the reserved bok choy leaves and arrange in a covered container.", 4, 0, nil, ids("mung-cup-filling", "bok-choy-raw"), ids("prepare-cup-filling"), ids("filled-mung-cups")),
				step("serve-cups", "Pack and serve", "Divide the filled leaves between two lunch portions. Keep chilled until eating.", 1, 0, nil, ids("filled-mung-cups"), ids("fill-leaves"), ids("np2-variety-bok-choy-mung-wraps")),
			}}},
		}},
		{"np2-variety-cauliflower-barley-soup", recipe.CreateInput{
			Name: "Chunky cauliflower barley soup", MealSlots: ids("lunch", "dinner"), CanonicalYield: "3", Groups: []string{"plant"}, Notes: note,
			Ingredients: []recipe.Ingredient{
				ingredient("cauliflower-raw", "Cauliflower", "300", "small florets"),
				ingredient("barley-pearled-cooked", "Cooked pearled barley", "240", ""),
				ingredient("onion", "Onion", "80", "diced"),
				ingredient("garlic", "Garlic", "5", "minced"),
				ingredient("lemon-juice", "Lemon juice", "20", "fresh"),
				ingredient("olive-oil", "Olive oil", "8", ""),
				ingredient("black-pepper", "Black pepper", "0.5", "ground"),
			},
			Methods: []recipe.Method{{ID: "chunky-soup", Name: "Chunky cauliflower and barley soup", PreparationMode: "cooking", RequiredAppliances: stove, Steps: []recipe.MethodStep{
				step("soften-soup-aromatics", "Soften onion and garlic", "Warm oil in a soup pot and cook onion until translucent. Add garlic and black pepper; stir for 30 seconds.", 5, 5, stove, ids("onion", "garlic", "olive-oil", "black-pepper"), nil, ids("soft-soup-aromatics")),
				step("simmer-cauliflower", "Simmer cauliflower", "Add cauliflower and 750 ml water. Cover and simmer until the florets are tender when pierced, about 15 to 18 minutes.", 3, 18, stove, ids("cauliflower-raw", "soft-soup-aromatics"), ids("soften-soup-aromatics"), ids("tender-cauliflower")),
				step("finish-barley-soup", "Add barley and finish", "Stir in cooked barley and simmer until steaming throughout. Remove from heat, stir in lemon juice, and divide among three bowls.", 3, 5, stove, ids("barley-pearled-cooked", "lemon-juice", "tender-cauliflower"), ids("simmer-cauliflower"), ids("np2-variety-cauliflower-barley-soup")),
			}}},
		}},
		{"np2-variety-butternut-navy-gratin", recipe.CreateInput{
			Name: "Butternut squash and navy bean gratin", MealSlots: ids("dinner"), CanonicalYield: "3", Groups: []string{"plant"}, Notes: note,
			Ingredients: []recipe.Ingredient{
				ingredient("butternut-squash-raw", "Butternut squash", "400", "peeled, seeded, and cut into 1.5 cm cubes"),
				ingredient("navy-beans-cooked", "Cooked navy beans", "240", "drained"),
				ingredient("spinach", "Spinach", "90", "chopped"),
				ingredient("oats", "Rolled oats", "35", ""),
				ingredient("olive-oil", "Olive oil", "10", ""),
				ingredient("garlic", "Garlic", "4", "minced"),
			},
			Methods: []recipe.Method{{ID: "gratin", Name: "Butternut and navy bean gratin", PreparationMode: "cooking", RequiredAppliances: oven, Steps: []recipe.MethodStep{
				step("roast-butternut", "Roast the squash", "Heat oven to 200 C. Toss squash with half the oil in a covered baking dish. Bake until almost tender when pierced, about 25 minutes.", 7, 25, oven, ids("butternut-squash-raw", "olive-oil"), nil, ids("nearly-tender-squash")),
				step("assemble-gratin", "Add beans and topping", "Stir in drained beans, spinach, garlic, and the remaining oil. Scatter rolled oats evenly over the top.", 6, 0, nil, ids("navy-beans-cooked", "spinach", "garlic", "olive-oil", "oats", "nearly-tender-squash"), ids("roast-butternut"), ids("assembled-gratin")),
				step("bake-gratin", "Bake until bubbling", "Return the uncovered dish to the oven until the squash is fully tender, beans are hot throughout, and the oat topping is lightly browned, about 15 minutes. Rest 5 minutes and divide into three servings.", 2, 15, oven, ids("assembled-gratin"), ids("assemble-gratin"), ids("np2-variety-butternut-navy-gratin")),
			}}},
		}},
	}
}
