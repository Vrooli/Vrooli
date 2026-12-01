package starter

import (
	"nutrition-planner/internal/recipe"
)

const (
	salmon    = "lemon-salmon-plate"
	tofu      = "crispy-tofu-bowls"
	chili     = "smoky-bean-chili"
	oats      = "cinnamon-pear-oats"
	yogurt    = "apple-walnut-yogurt"
	chickpeas = "lemon-chickpea-salad"
)

type meal struct {
	key   string
	input recipe.CreateInput
}

func ingredient(id, name, grams, preparation string) recipe.Ingredient {
	return recipe.Ingredient{ID: id, Name: name, Amount: grams, Unit: "g", Preparation: preparation}
}

func step(id, title, instruction string, active, passive int32, equipment, inputs, dependencies, outputs []string) recipe.MethodStep {
	return recipe.MethodStep{ID: id, Title: title, Instruction: instruction, ActiveMinutes: &active, PassiveMinutes: &passive, Equipment: equipment, Inputs: inputs, DependsOn: dependencies, Outputs: outputs}
}

func ids(ids ...string) []string { return ids }

func recipes() []meal {
	reheat := int32(4)
	oven, stove := ids("oven"), ids("stove")
	return []meal{
		{salmon, recipe.CreateInput{
			MealSlots: ids("dinner"),
			Name:      "Lemon salmon plate", CanonicalYield: "2",
			Notes:            "A warm plate with roasted broccoli and brown rice. Weigh the rice after cooking. Timing starts with a cold oven.",
			Groups:           []string{"fish"},
			AllergenEvidence: map[string]string{"fish": "declared-present"},
			Ingredients: []recipe.Ingredient{
				ingredient("salmon", "Salmon fillets", "340", "raw, patted dry"),
				ingredient("broccoli", "Broccoli", "300", "cut into florets"),
				ingredient("brown-rice", "Cooked brown rice", "300", "cooked weight"),
				ingredient("olive-oil", "Olive oil", "18", ""),
				ingredient("lemon-juice", "Lemon juice", "25", "freshly squeezed"),
				ingredient("garlic", "Garlic", "6", "minced"),
				ingredient("salt", "Fine salt", "2", ""),
				ingredient("black-pepper", "Black pepper", "1", "ground"),
			},
			Methods: []recipe.Method{{ID: "oven", Name: "Sheet pan", PreparationMode: "cooking", RequiredAppliances: oven, Steps: []recipe.MethodStep{
				step("heat-oven", "Heat the oven", "Set the oven to 425°F (220°C) and line a sheet pan.", 2, 10, oven, nil, nil, nil),
				step("season-broccoli", "Season the broccoli", "Toss the florets with the oil and spread them on half the pan.", 4, 0, nil, ids("broccoli", "olive-oil"), nil, ids("seasoned-broccoli")),
				step("season-salmon", "Season the salmon", "Stir together lemon, garlic, salt, and pepper. Rub the mixture over the fillets.", 4, 0, nil, ids("salmon", "lemon-juice", "garlic", "salt", "black-pepper"), nil, ids("seasoned-salmon")),
				step("roast-broccoli", "Start the broccoli", "Roast the broccoli on its own for 8 minutes.", 1, 8, oven, ids("seasoned-broccoli"), ids("heat-oven", "season-broccoli"), ids("part-roasted-broccoli")),
				step("roast-salmon", "Finish roasting", "Add salmon to the open half of the pan. Roast until the thickest point reaches 145°F (63°C), about 10–14 minutes.", 2, 12, oven, ids("part-roasted-broccoli", "seasoned-salmon"), ids("roast-broccoli", "season-salmon"), ids("roasted-salmon-and-broccoli")),
				step("warm-rice", "Warm the rice", "Heat the cooked rice with a splash of water in a covered oven-safe dish until steaming.", 1, 10, oven, ids("brown-rice"), ids("heat-oven"), ids("warm-rice")),
				step("plate", "Plate", "Divide the warm rice, salmon, and broccoli between two plates.", 2, 0, nil, ids("warm-rice", "roasted-salmon-and-broccoli"), ids("roast-salmon", "warm-rice"), ids("salmon-plates")),
			}}},
		}},
		{tofu, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Crispy tofu bowls", CanonicalYield: "2",
			Notes:            "Brown the tofu before adding tamari. Weigh the rice after cooking. Add the lemon vegetables just before serving for crunch.",
			Groups:           []string{"plant"},
			AllergenEvidence: map[string]string{"soy": "declared-present"},
			Ingredients: []recipe.Ingredient{
				ingredient("tofu", "Firm tofu", "360", "calcium-set, drained and cubed"),
				ingredient("brown-rice", "Cooked brown rice", "320", "cooked weight"),
				ingredient("broccoli", "Broccoli", "180", "cut into bite-size florets"),
				ingredient("carrot", "Carrot", "80", "shaved"),
				ingredient("cucumber", "Cucumber", "140", "thinly sliced"),
				ingredient("olive-oil", "Olive oil", "16", ""),
				ingredient("tamari", "Tamari", "25", ""),
				ingredient("lemon-juice", "Lemon juice", "20", "freshly squeezed"),
				ingredient("garlic", "Garlic", "5", "minced"),
			},
			Methods: []recipe.Method{{ID: "stovetop", Name: "Stovetop", PreparationMode: "cooking", RequiredAppliances: stove, Steps: []recipe.MethodStep{
				step("crisp-tofu", "Crisp the tofu", "Pat the tofu dry. Heat oil in a wide skillet over medium-high heat and brown the cubes on at least two sides.", 6, 8, stove, ids("tofu", "olive-oil"), nil, ids("crisp-tofu")),
				step("steam-broccoli", "Steam the broccoli", "Steam the florets in a covered pan with a splash of water until bright green and crisp-tender.", 2, 4, stove, ids("broccoli"), nil, ids("steamed-broccoli")),
				step("slaw", "Toss the vegetables", "Toss the broccoli, shaved carrot, and cucumber with lemon juice.", 5, 0, nil, ids("steamed-broccoli", "carrot", "cucumber", "lemon-juice"), ids("steam-broccoli"), ids("lemon-slaw")),
				step("glaze", "Glaze the tofu", "Lower the heat and stir in tamari and garlic until the cubes are coated and the garlic smells fragrant.", 2, 1, stove, ids("crisp-tofu", "garlic", "tamari"), ids("crisp-tofu"), ids("glazed-tofu")),
				step("warm-rice", "Warm the rice", "In a covered saucepan, warm the cooked rice with a splash of water until steaming.", 1, 5, stove, ids("brown-rice"), nil, ids("warm-rice")),
				step("build-bowls", "Build bowls", "Divide the rice between bowls and add glazed tofu and cold lemon slaw.", 2, 0, nil, ids("warm-rice", "lemon-slaw", "glazed-tofu"), ids("glaze", "slaw", "warm-rice"), ids("tofu-bowls")),
			}}},
		}},
		{chili, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Smoky bean chili", CanonicalYield: "4",
			Notes:  "A freezer-friendly dinner. Portion leftovers into shallow containers and chill within two hours. Reheat a serving until steaming throughout.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("sweet-potato", "Sweet potato", "420", "peeled and cut into small cubes"),
				ingredient("kidney-beans", "Canned kidney beans", "480", "drained and rinsed weight"),
				ingredient("canned-tomatoes", "Canned tomatoes", "800", "no salt added, with juice"),
				ingredient("onion", "Onion", "140", "diced"),
				ingredient("garlic", "Garlic", "10", "minced"),
				ingredient("olive-oil", "Olive oil", "18", ""),
				ingredient("paprika", "Smoked paprika", "7", ""),
				ingredient("chili-powder", "Chili powder", "6", ""),
				ingredient("salt", "Fine salt", "3", ""),
			},
			Methods: []recipe.Method{{ID: "stovetop", Name: "One-pot stovetop", PreparationMode: "cooking", RequiredAppliances: stove, Batchable: true, ReheatMinutes: &reheat, Steps: []recipe.MethodStep{
				step("slice-veg", "Cut the vegetables", "Dice the onion, mince the garlic, and cut the sweet potato into roughly ½-inch cubes.", 9, 0, nil, ids("onion", "garlic", "sweet-potato"), nil, ids("diced-onion", "minced-garlic", "sweet-potato-cubes")),
				step("aromatic-base", "Build the smoky base", "Soften the onion in oil over medium heat. Add garlic, smoked paprika, and chili powder and stir for 30 seconds.", 5, 2, stove, ids("diced-onion", "minced-garlic", "olive-oil", "paprika", "chili-powder"), ids("slice-veg"), ids("smoky-base")),
				step("simmer", "Simmer the chili", "Stir in the sweet potato, tomatoes, beans, and salt. Bring to a simmer, then cook covered until the sweet potato is tender. Stir occasionally and loosen with a splash of water if needed.", 4, 22, stove, ids("smoky-base", "sweet-potato-cubes", "kidney-beans", "canned-tomatoes", "salt"), ids("aromatic-base"), ids("cooked-chili")),
				step("portion", "Portion the batch", "Divide into four servings. Serve immediately or cool promptly in shallow containers.", 4, 0, nil, ids("cooked-chili"), ids("simmer"), ids("chili-servings")),
			}}},
		}},
		{oats, recipe.CreateInput{
			MealSlots: ids("breakfast"),
			Name:      "Cinnamon pear oats", CanonicalYield: "2",
			Notes:            "Make the night before. Use pasteurized milk and keep covered in the refrigerator.",
			Groups:           []string{"milk"},
			AllergenEvidence: map[string]string{"milk": "declared-present"},
			Ingredients: []recipe.Ingredient{
				ingredient("oats", "Rolled oats", "110", "dry"),
				ingredient("milk", "2% milk", "320", ""),
				ingredient("chia", "Chia seeds", "18", ""),
				ingredient("pear", "Pear", "220", "cored and diced"),
				ingredient("cinnamon", "Ground cinnamon", "2", ""),
				ingredient("maple-syrup", "Maple syrup", "16", ""),
			},
			Methods: []recipe.Method{{ID: "overnight", Name: "Overnight oats", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("mix", "Mix the oats", "Stir the oats, milk, chia, cinnamon, and maple syrup. Divide between two covered jars.", 5, 0, nil, ids("oats", "milk", "chia", "cinnamon", "maple-syrup"), nil, ids("oat-jars")),
				step("chill", "Chill overnight", "Refrigerate for at least 6 hours, until the oats soften and the mixture thickens.", 0, 360, nil, ids("oat-jars"), ids("mix"), ids("overnight-oats")),
				step("add-pear", "Add fresh pear", "Dice the pear and spoon it over the oats before serving.", 3, 0, nil, ids("overnight-oats", "pear"), ids("chill"), ids("pear-oats")),
			}}},
		}},
		{yogurt, recipe.CreateInput{
			MealSlots: ids("breakfast", "snack"),
			Name:      "Apple & walnut yogurt", CanonicalYield: "1",
			Notes:            "A cold breakfast or a more substantial snack. Dice the apple just before eating to keep it crisp.",
			Groups:           []string{"milk"},
			AllergenEvidence: map[string]string{"milk": "declared-present", "tree_nuts": "declared-present"},
			Ingredients: []recipe.Ingredient{
				ingredient("greek-yogurt", "Plain nonfat Greek yogurt", "200", ""),
				ingredient("apple", "Apple", "150", "cored and diced with skin"),
				ingredient("walnuts", "Walnuts", "25", "roughly chopped"),
				ingredient("cinnamon", "Ground cinnamon", "1", ""),
				ingredient("maple-syrup", "Maple syrup", "8", ""),
			},
			Methods: []recipe.Method{{ID: "assembly", Name: "Cold assembly", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("cut", "Cut the fruit and nuts", "Dice the apple and roughly chop the walnuts.", 4, 0, nil, ids("apple", "walnuts"), nil, ids("apple-and-walnuts")),
				step("build", "Build the bowl", "Spoon yogurt into a bowl, top with the apple and walnuts, and finish with maple syrup and cinnamon.", 2, 0, nil, ids("greek-yogurt", "apple-and-walnuts", "maple-syrup", "cinnamon"), ids("cut"), ids("yogurt-bowl")),
			}}},
		}},
		{chickpeas, recipe.CreateInput{
			MealSlots: ids("lunch"),
			Name:      "Lemon chickpea salad", CanonicalYield: "2",
			Notes:  "A portable lunch. Drain and rinse the chickpeas before weighing. Pack dressing separately for a crisper lunch.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("chickpeas", "Canned chickpeas", "360", "drained and rinsed weight"),
				ingredient("cucumber", "Cucumber", "180", "diced with peel"),
				ingredient("fresh-tomato", "Tomato", "180", "diced"),
				ingredient("parsley", "Flat-leaf parsley", "24", "chopped"),
				ingredient("lemon-juice", "Lemon juice", "36", "freshly squeezed"),
				ingredient("olive-oil", "Olive oil", "24", ""),
				ingredient("salt", "Fine salt", "2", ""),
				ingredient("black-pepper", "Black pepper", "1", "ground"),
			},
			Methods: []recipe.Method{{ID: "assembly", Name: "Cold assembly", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("chop", "Chop the vegetables", "Dice the cucumber and tomato and finely chop the parsley.", 7, 0, nil, ids("cucumber", "fresh-tomato", "parsley"), nil, ids("chopped-vegetables")),
				step("dressing", "Whisk the dressing", "Whisk lemon juice, olive oil, salt, and black pepper.", 2, 0, nil, ids("lemon-juice", "olive-oil", "salt", "black-pepper"), nil, ids("lemon-dressing")),
				step("toss", "Toss and serve", "Toss the chickpeas with chopped vegetables and dressing. Divide between two bowls or sealable containers.", 2, 0, nil, ids("chickpeas", "chopped-vegetables", "lemon-dressing"), ids("chop", "dressing"), ids("chickpea-salad")),
			}}},
		}},
	}
}
