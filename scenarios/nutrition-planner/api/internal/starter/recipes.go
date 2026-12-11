package starter

import (
	"strings"

	"nutrition-planner/internal/recipe"
)

const (
	salmon              = "lemon-salmon-plate"
	sesameTofu          = "sesame-tofu-bowl"
	tofu                = "crispy-tofu-bowls"
	scramble            = "savory-tofu-scramble"
	lentilPilaf         = "lentil-quinoa-spinach-pilaf"
	lentilRicePilaf     = "lemon-lentil-rice-pilaf"
	lentilStew          = "tomato-carrot-lentil-stew"
	chili               = "smoky-bean-chili"
	oats                = "cinnamon-pear-oats"
	yogurt              = "apple-walnut-yogurt"
	chickpeas           = "lemon-chickpea-salad"
	curry               = "tomato-chickpea-curry"
	chiaPudding         = "chia-pear-pudding"
	bakedOats           = "apple-walnut-baked-oats"
	blackTacos          = "black-bean-tacos"
	misoNoodles         = "miso-mushroom-noodles"
	lentilPasta         = "lentil-tomato-pasta"
	beanHash            = "black-bean-sweet-potato-hash"
	roastedBowl         = "roasted-chickpea-sweet-potato-bowls"
	quinoaChickpeas     = "tomato-spinach-chickpeas-over-quinoa"
	lentilQuinoaSalad   = "lemon-lentil-quinoa-salad"
	edamameRiceSalad    = "edamame-brown-rice-salad"
	tofuEdamameBowl     = "tofu-edamame-crunch-bowl"
	blackBeanQuinoa     = "black-bean-edamame-quinoa-bowl"
	savoryTofuBowl      = "savory-tofu-edamame-breakfast"
	proteinOvernight    = "soy-oat-protein-overnight"
	bananaOatmeal       = "banana-walnut-oatmeal"
	sunflowerSeeds      = "sunflower-seeds"
	potatoPepperSkillet = "potato-red-pepper-kidney-bean-skillet"
	eggplantRiceBowl    = "eggplant-red-pepper-rice-bowl"
	cabbageLentilSlaw   = "red-cabbage-apple-lentil-slaw"
)

type meal struct {
	key   string
	input recipe.CreateInput
}

func withOwnerReview(items []meal) []meal {
	for i := range items {
		items[i].input.CuratedSource = &recipe.CuratedSource{
			Attribution: "Nooch original draft; AI-assisted, owner review required",
			Rights:      "original_recipe_owner_review_required",
		}
	}
	return items
}

func ingredient(id, name, grams, preparation string) recipe.Ingredient {
	return recipe.Ingredient{ID: id, Name: name, Amount: grams, Unit: "g", Preparation: preparation}
}

func ingredientUnit(id, name, amount, unit, preparation string) recipe.Ingredient {
	return recipe.Ingredient{ID: id, Name: name, Amount: amount, Unit: unit, Preparation: preparation}
}

func step(id, title, instruction string, active, passive int32, equipment, inputs, dependencies, outputs []string) recipe.MethodStep {
	return recipe.MethodStep{ID: id, Title: title, Instruction: instruction, ActiveMinutes: &active, PassiveMinutes: &passive, Equipment: equipment, Inputs: inputs, DependsOn: dependencies, Outputs: outputs}
}

func ids(ids ...string) []string { return ids }

var starterFoodAllergens = map[string][]string{
	"apple": nil, "avocado": nil, "banana": nil, "black-pepper": nil, "black-beans": nil,
	"potato-raw": nil, "red-bell-pepper": nil, "celery": nil, "red-cabbage": nil, "eggplant": nil,
	"green-peas": nil, "navy-beans-cooked": nil, "pinto-beans-cooked": nil, "black-eyed-peas": nil,
	"corn-canned-drained": nil, "corn-frozen-cooked": nil, "orange": nil, "romaine": nil,
	"beets-cooked": nil, "beets-canned-drained": nil, "celery-raw": nil, "cilantro": nil,
	"scallion": nil, "basil-dried": nil, "nutmeg-ground": nil, "oregano-dried": nil,
	"mustard-yellow": {"mustard"}, "red-wine-vinegar": nil, "balsamic-vinegar": nil,
	"french-bread": {"gluten", "wheat"}, "whole-wheat-bread": {"gluten", "wheat"}, "cumin-seed": nil,
	"split-peas-cooked": nil, "mung-beans-cooked": nil, "cauliflower-raw": nil, "zucchini-raw": nil,
	"butternut-squash-raw": nil, "green-bell-pepper-raw": nil, "bok-choy-raw": nil,
	"millet-cooked": nil, "barley-pearled-cooked": {"gluten"}, "whole-wheat-flour": {"gluten", "wheat"},
	"corn-tortilla": nil, "curry-powder": nil, "broccoli": nil, "brown-rice": nil,
	"rice-dry": nil, "canned-tomatoes": nil, "carrot": nil, "chia": nil,
	"chickpeas": nil, "chili-powder": nil, "cinnamon": nil, "cucumber": nil, "edamame": {"soy"},
	"fresh-tomato": nil, "garlic": nil, "greek-yogurt": {"milk"}, "kidney-beans": nil,
	"lemon-juice": nil, "lentils-cooked": nil, "lentils-dry": nil, "maple-syrup": nil, "miso": {"soy"},
	"milk": {"milk"}, "oats": nil, "olive-oil": nil, "onion": nil,
	"paprika": nil, "parsley": nil, "pasta-whole-grain-dry": {"gluten", "wheat"},
	"pear": nil, "quinoa-cooked": nil, "salmon": {"fish"}, "soy-milk": {"soy"},
	"silk-unsweet-soymilk": {"soy"},
	"spinach":              nil, "salt": nil, "iodized-salt": nil, "sesame-seeds": {"sesame"}, "sunflower-seeds": nil, "shiitake-mushrooms": nil,
	"sweet-potato": nil, "tamari": {"soy"}, "tofu": {"soy"}, "walnuts": {"tree_nuts"}, "water": nil,
	"soy-sauce": {"gluten", "soy", "wheat"},
}

var starterAllergenKeys = []string{"eggs", "fish", "gluten", "milk", "peanut", "peanuts", "sesame", "shellfish", "soy", "tree_nuts", "wheat"}

var starterFoodUnknownAllergens = map[string][]string{
	// USDA's generic miso identity does not distinguish rice- and barley-based products.
	"miso": {"gluten", "wheat"},
}

// starterAllergenEvidence returns ingredient-scope evidence only when every
// ingredient uses a food identity with an explicit allergen mapping. An
// unrecognized food fails closed to unknown evidence for the whole recipe.
func starterAllergenEvidence(ingredients []recipe.Ingredient) map[string]string {
	if len(ingredients) == 0 {
		return map[string]string{}
	}
	present := make(map[string]bool)
	unknown := make(map[string]bool)
	for _, ingredient := range ingredients {
		allergens, ok := starterFoodAllergens[ingredient.ID]
		if !ok {
			return map[string]string{}
		}
		for _, allergen := range allergens {
			present[allergen] = true
		}
		for _, allergen := range starterFoodUnknownAllergens[ingredient.ID] {
			unknown[allergen] = true
		}
	}
	evidence := make(map[string]string, len(starterAllergenKeys))
	for _, allergen := range starterAllergenKeys {
		if present[allergen] {
			evidence[allergen] = "declared-present"
		} else if !unknown[allergen] {
			evidence[allergen] = "declared-absent-within-scope"
		}
	}
	return evidence
}

func recipes() []meal {
	reheat := int32(4)
	oven, stove := ids("oven"), ids("stove")
	items := []meal{
		{misoNoodles, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Miso mushroom noodles", CanonicalYield: "2",
			Notes:  "Use the whole-grain pasta listed here; reserve a little cooking water to loosen the miso sauce. Miso, tamari, and tofu contain soy; the pasta contains wheat.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("pasta-whole-grain-dry", "Whole-grain pasta", "140", "dry; USDA record is 51% whole wheat and 49% unenriched semolina"),
				ingredient("tofu", "Firm tofu", "300", "drained and cut into cubes"),
				ingredient("shiitake-mushrooms", "Shiitake mushrooms", "150", "sliced"),
				ingredient("miso", "Miso", "24", "stirred smooth with reserved pasta water"),
				ingredient("tamari", "Tamari", "16", ""),
				ingredient("spinach", "Spinach", "80", "washed and roughly chopped"),
				ingredient("garlic", "Garlic", "5", "minced"),
				ingredient("olive-oil", "Olive oil", "8", ""),
			},
			Methods: []recipe.Method{{ID: "stovetop", Name: "Stovetop", PreparationMode: "cooking", RequiredAppliances: stove, Steps: []recipe.MethodStep{
				step("cook-noodles", "Cook the noodles", "Boil the pasta in water until just tender, following the package time. Reserve about 60 g of pasta water, then drain.", 2, 9, stove, ids("pasta-whole-grain-dry"), nil, ids("cooked-noodles", "reserved-pasta-water")),
				step("prep-noodle-toppings", "Prepare tofu and mushrooms", "Drain and cube the tofu, slice the shiitake mushrooms, mince the garlic, and roughly chop the spinach.", 7, 0, nil, ids("tofu", "shiitake-mushrooms", "garlic", "spinach"), nil, ids("prepped-noodle-toppings")),
				step("sear-noodle-toppings", "Brown tofu and mushrooms", "Heat oil in a wide skillet. Brown the tofu, add the mushrooms and cook until tender, then stir in the garlic for 30 seconds.", 6, 6, stove, ids("prepped-noodle-toppings", "olive-oil"), ids("prep-noodle-toppings"), ids("seared-noodle-toppings")),
				step("finish-noodles", "Toss with miso and spinach", "Whisk miso and tamari with reserved pasta water. Add drained noodles and sauce to the skillet, fold in spinach until wilted, and loosen with more pasta water as needed.", 4, 2, stove, ids("cooked-noodles", "reserved-pasta-water", "miso", "tamari", "seared-noodle-toppings", "spinach"), ids("cook-noodles", "sear-noodle-toppings"), ids("miso-mushroom-noodles")),
			}}},
		}},
		{lentilPasta, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Lentil tomato pasta", CanonicalYield: "2",
			Notes:  "A pantry-friendly, filling pasta with cooked lentils and a quick tomato sauce. Reserve pasta water to loosen the sauce; the pasta contains wheat.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("pasta-whole-grain-dry", "Whole-grain pasta", "160", "dry; USDA record is 51% whole wheat and 49% unenriched semolina"),
				ingredient("lentils-cooked", "Cooked lentils", "240", "boiled without salt and drained"),
				ingredient("canned-tomatoes", "No-salt-added canned tomatoes", "300", "with juice"),
				ingredient("onion", "Onion", "80", "finely diced"),
				ingredient("carrot", "Carrot", "70", "finely diced"),
				ingredient("garlic", "Garlic", "6", "minced"),
				ingredient("olive-oil", "Olive oil", "10", ""),
				ingredient("parsley", "Flat-leaf parsley", "8", "chopped"),
				ingredient("iodized-salt", "Iodized table salt", "1", "check package label; iodine varies by product"),
				ingredient("black-pepper", "Black pepper", "0.5", "ground"),
			},
			Methods: []recipe.Method{{ID: "stovetop", Name: "Stovetop", PreparationMode: "cooking", RequiredAppliances: stove, Steps: []recipe.MethodStep{
				step("cook-pasta", "Cook the pasta", "Boil the pasta in water until just tender, following the package time. Reserve about 100 g of pasta water, then drain.", 2, 10, stove, ids("pasta-whole-grain-dry"), nil, ids("cooked-pasta", "reserved-pasta-water")),
				step("prepare-aromatics", "Prepare the vegetables", "Finely dice the onion and carrot, mince the garlic, and chop the parsley.", 6, 0, nil, ids("onion", "carrot", "garlic", "parsley"), nil, ids("pasta-aromatics")),
				step("simmer-lentils", "Simmer the lentil sauce", "Warm the oil in a skillet over medium heat. Soften the onion and carrot, add garlic, then stir in tomatoes, lentils, salt, and pepper. Simmer until thickened and hot throughout.", 6, 12, stove, ids("olive-oil", "pasta-aromatics", "canned-tomatoes", "lentils-cooked", "iodized-salt", "black-pepper"), ids("prepare-aromatics"), ids("lentil-tomato-sauce")),
				step("finish-pasta", "Toss and serve", "Add the pasta to the sauce with a splash of reserved pasta water. Toss until coated, loosen as needed, and finish with parsley. Divide into two servings.", 3, 1, stove, ids("cooked-pasta", "reserved-pasta-water", "lentil-tomato-sauce", "parsley"), ids("cook-pasta", "simmer-lentils"), ids("lentil-tomato-pasta")),
			}}},
		}},
		{lentilRicePilaf, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Lemon lentil rice pilaf", CanonicalYield: "2",
			Notes:  "Uses fully cooked, drained lentils and rice weighed dry. If cooking lentils for this meal, prepare them separately and weigh 300 g after cooking and draining; no dry-to-cooked conversion is assumed. The listed recipe makes two servings. For a larger batch, divide the final cooked yield into the number of servings actually prepared.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("lentils-cooked", "Cooked lentils", "300", "boiled without salt, fully cooked and drained; weigh after cooking"),
				ingredient("rice-dry", "Long-grain white rice", "120", "dry weight; rinse before cooking"),
				ingredient("onion", "Onion", "80", "finely diced"),
				ingredient("carrot", "Carrot", "80", "finely diced"),
				ingredient("olive-oil", "Olive oil", "12", ""),
				ingredient("garlic", "Garlic", "5", "minced"),
				ingredient("lemon-juice", "Lemon juice", "25", "freshly squeezed"),
				ingredient("parsley", "Flat-leaf parsley", "8", "chopped"),
				ingredient("paprika", "Paprika", "2", ""),
				ingredient("black-pepper", "Black pepper", "0.5", "ground"),
				ingredient("iodized-salt", "Iodized table salt", "1.5", "check package label; iodine varies by product"),
			},
			Methods: []recipe.Method{{ID: "stovetop", Name: "Covered pot and skillet", PreparationMode: "cooking", RequiredAppliances: stove, Batchable: true, ReheatMinutes: &reheat, MaxBatchServings: "4", Steps: []recipe.MethodStep{
				step("rinse-rice", "Rinse the rice", "Rinse the rice under cool water until the water runs mostly clear, then drain well.", 2, 0, nil, ids("rice-dry"), nil, ids("rinsed-rice")),
				step("cook-rice", "Cook the rice", "Combine the rinsed rice with the amount of water listed on the package. Bring to a boil, cover, reduce to low, and cook until tender and the water is absorbed, following the package time. Remove from the heat and rest covered for 5 minutes.", 3, 20, stove, ids("rinsed-rice"), ids("rinse-rice"), ids("cooked-rice")),
				step("prepare-lentil-vegetables", "Prepare the vegetables", "Finely dice the onion and carrot, mince the garlic, chop the parsley, and measure 300 g fully cooked, drained lentils.", 7, 0, nil, ids("onion", "carrot", "garlic", "parsley", "lentils-cooked"), nil, ids("prepared-lentil-vegetables")),
				step("soften-lentil-vegetables", "Soften the vegetables", "Warm the oil in a wide skillet over medium heat. Add the onion and carrot and cook, stirring, until softened, about 6 minutes. Add the garlic and paprika and stir for 30 seconds.", 7, 0, stove, ids("olive-oil", "prepared-lentil-vegetables", "paprika"), ids("prepare-lentil-vegetables"), ids("softened-lentil-vegetables")),
				step("warm-lentil-rice", "Warm the lentils and rice", "Add the cooked lentils and cooked rice. Fold gently and cook until steaming hot throughout, about 5 minutes; add a splash of water if the pan is dry.", 5, 5, stove, ids("softened-lentil-vegetables", "lentils-cooked", "cooked-rice"), ids("soften-lentil-vegetables", "cook-rice"), ids("warm-lentil-rice")),
				step("finish-lentil-rice", "Finish and serve", "Remove from the heat. Fold in the lemon juice, parsley, salt, and black pepper. Divide evenly between two plates.", 3, 0, nil, ids("warm-lentil-rice", "lemon-juice", "parsley", "iodized-salt", "black-pepper"), ids("warm-lentil-rice"), ids("lemon-lentil-rice-pilaf")),
			}}},
		}},
		{lentilStew, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Tomato carrot lentil stew", CanonicalYield: "4",
			Notes:     "Adapted from USDA's Lentil Stew in Healthy Eating on a Budget (Maryland Food Supplement Nutrition Education Program, 2009). The original uses one 16-ounce bag of dry lentils, one 16-ounce bag of frozen sliced carrots, three 14.5-ounce cans of diced tomatoes, water, oil, onion, garlic powder, and chili powder for ten servings. This four-serving version uses weighed amounts, fresh garlic (an allowed source substitution), and no-salt-added tomatoes. Simmer until the lentils are tender; older lentils may need more water and time.",
			SourceURL: "https://myplate-prod.azureedge.us/sites/default/files/cookbooks/HealthyEatingonaBudgetCookbook_0.pdf#page=19",
			Groups:    []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("lentils-dry", "Dry lentils", "181.4", "rinsed, drained, and checked for stones; USDA 16-ounce package scaled from 10 to 4 servings"),
				ingredient("carrot", "Carrots", "181.4", "frozen sliced carrots, thawed or added frozen; USDA 16-ounce package scaled from 10 to 4 servings"),
				ingredient("canned-tomatoes", "No-salt-added canned tomatoes", "493.2", "diced tomatoes with juice; equivalent to 1.2 USDA 14.5-ounce cans, scaled by weight"),
				ingredient("onion", "Onion", "90", "chopped; a medium-large onion"),
				ingredient("garlic", "Garlic", "3", "minced; replaces garlic powder as permitted by USDA source note"),
				ingredient("olive-oil", "Olive oil", "5", ""),
				ingredient("chili-powder", "Chili powder", "1.2", ""),
			},
			Methods: []recipe.Method{{ID: "stovetop", Name: "One-pot stovetop", PreparationMode: "cooking", RequiredAppliances: stove, Batchable: true, ReheatMinutes: &reheat, MaxBatchServings: "8", Steps: []recipe.MethodStep{
				step("prepare-stew", "Rinse and prepare", "Rinse the dry lentils and pick out any stones. Chop the onion and mince the garlic. Keep the carrots frozen if preferred; measure the tomatoes with their juice.", 7, 0, nil, ids("lentils-dry", "onion", "garlic", "carrot", "canned-tomatoes"), nil, ids("prepared-stew-ingredients")),
				step("soften-stew-onion", "Soften the onion", "Heat the oil in a large pot over medium heat. Add the onion and cook, stirring, until tender, about 3 to 5 minutes.", 4, 0, stove, ids("olive-oil", "prepared-stew-ingredients"), ids("prepare-stew"), ids("softened-stew-onion")),
				step("simmer-lentil-stew", "Simmer until lentils are tender", "Stir in the garlic, carrots, rinsed lentils, tomatoes with their juice, 710 g water, and chili powder. Bring to a boil, then reduce to a steady simmer uncovered. Simmer for about 20 minutes, stirring occasionally, then check the lentils every 5 minutes until tender. Add hot water if the pot becomes too thick before the lentils soften.", 5, 30, stove, ids("softened-stew-onion", "prepared-stew-ingredients", "chili-powder"), ids("soften-stew-onion"), ids("tomato-carrot-lentil-stew")),
				step("portion-lentil-stew", "Portion and cool leftovers", "Taste and adjust seasoning if needed. Divide into four equal portions. Serve hot, or cool leftovers promptly in shallow containers and refrigerate.", 4, 0, nil, ids("tomato-carrot-lentil-stew"), ids("simmer-lentil-stew"), ids("lentil-stew-portions")),
			}}},
		}},
		{blackTacos, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Black bean tacos", CanonicalYield: "2",
			Notes:  "Makes four small tacos. Four medium corn tortillas weigh about 104 g using USDA's 26 g measure; the drained black beans are about 1¼ cups using the 240 g USDA cup measure.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("black-beans", "Canned low-sodium black beans", "300", "drained and rinsed; about 1¼ USDA cups"),
				ingredient("corn-tortilla", "Medium corn tortillas", "104", "4 tortillas at 26 g each per USDA measure"),
				ingredient("avocado", "Avocado", "100", "peeled, pitted, and mashed"),
				ingredient("fresh-tomato", "Tomato", "120", "diced"),
				ingredient("onion", "Onion", "40", "finely diced"),
				ingredient("spinach", "Spinach", "40", "washed and thinly sliced"),
				ingredient("olive-oil", "Olive oil", "5", ""),
				ingredient("chili-powder", "Chili powder", "3", ""),
				ingredient("lemon-juice", "Lemon juice", "20", "freshly squeezed"),
			},
			Methods: []recipe.Method{{ID: "stovetop", Name: "Stovetop", PreparationMode: "cooking", RequiredAppliances: stove, Steps: []recipe.MethodStep{
				step("prep-tacos", "Prepare the toppings", "Dice the tomato and onion, slice the spinach, and mash the avocado with the lemon juice.", 6, 0, nil, ids("fresh-tomato", "onion", "spinach", "avocado", "lemon-juice"), nil, ids("taco-toppings")),
				step("warm-beans", "Warm the black beans", "Warm the oil in a skillet. Soften the onion, stir in chili powder and drained beans with a splash of water, then heat through and lightly mash a few beans.", 5, 4, stove, ids("olive-oil", "onion", "chili-powder", "black-beans"), nil, ids("warm-black-beans")),
				step("warm-tortillas", "Warm the tortillas", "Warm the tortillas briefly in a dry skillet, turning once, until pliable.", 2, 1, stove, ids("corn-tortilla"), ids("warm-beans"), ids("warm-corn-tortillas")),
				step("assemble-tacos", "Fill and serve", "Divide the warm beans among the tortillas and add avocado, tomato, and spinach. Serve four tacos across two plates.", 3, 0, nil, ids("warm-black-beans", "warm-corn-tortillas", "taco-toppings"), ids("prep-tacos", "warm-tortillas"), ids("black-bean-tacos")),
			}}},
		}},
		{chiaPudding, recipe.CreateInput{
			MealSlots: ids("breakfast", "snack"),
			Name:      "Chia pear pudding", CanonicalYield: "2",
			Notes:  "Stir again after the first few minutes so the chia seeds hydrate evenly. Chill covered for at least four hours; add the pear just before serving.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("soy-milk", "Unsweetened soy milk", "300", "plain"),
				ingredient("chia", "Chia seeds", "30", ""),
				ingredient("pear", "Pear", "150", "cored and diced"),
				ingredient("maple-syrup", "Maple syrup", "16", ""),
				ingredient("cinnamon", "Ground cinnamon", "1.4", ""),
			},
			Methods: []recipe.Method{{ID: "overnight", Name: "Make-ahead pudding", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("mix-pudding", "Mix the pudding", "Whisk soy milk, chia seeds, maple syrup, and cinnamon in a bowl. Stir again after 5 minutes, then divide between two covered jars.", 5, 0, nil, ids("soy-milk", "chia", "maple-syrup", "cinnamon"), nil, ids("chia-jars")),
				step("chill-pudding", "Chill until thick", "Cover and refrigerate for at least 4 hours or overnight, until the chia has thickened the mixture.", 0, 240, nil, ids("chia-jars"), ids("mix-pudding"), ids("thickened-chia-pudding")),
				step("top-pudding", "Add pear and serve", "Dice the pear and divide it over the chilled puddings just before eating.", 3, 0, nil, ids("thickened-chia-pudding", "pear"), ids("chill-pudding"), ids("chia-pear-puddings")),
			}}},
		}},
		{bananaOatmeal, recipe.CreateInput{
			MealSlots: ids("breakfast"),
			Name:      "Banana walnut oatmeal", CanonicalYield: "4",
			Notes:     "Adapted from USDA's Banana Walnut Oatmeal in the Healthy Eating on a Budget cookbook (p. 7). The USDA ingredient list uses nonfat dry milk, but its note explicitly allows replacing the reconstituted milk with 2 cups of water. This recipe uses that plant-based option plus the listed 2¾ cups of water. Quantities are converted to grams for the pinned food records: 2 cups of oats at 81 g per cup and two medium bananas at 118 g edible weight each; maple syrup and chopped walnuts are approximate tablespoon weights.",
			SourceURL: "https://myplate-prod.azureedge.us/sites/default/files/cookbooks/HealthyEatingonaBudgetCookbook_0.pdf#page=7",
			Groups:    []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("oats", "Quick-cooking oats", "162", "dry; 2 USDA cups at 81 g each"),
				ingredient("banana", "Banana", "236", "two medium bananas, peeled; USDA edible portion 118 g each, mashed very ripe"),
				ingredient("maple-syrup", "Maple syrup", "40", "about 2 tablespoons"),
				ingredient("walnuts", "Walnuts", "14", "chopped; about 2 tablespoons"),
				ingredient("iodized-salt", "Iodized table salt", "0.3", "a pinch; check package label because iodine varies"),
			},
			Methods: []recipe.Method{{ID: "stovetop", Name: "Stovetop oatmeal", PreparationMode: "cooking", RequiredAppliances: stove, Steps: []recipe.MethodStep{
				step("prepare-oatmeal-toppings", "Mash the banana and chop the walnuts", "Peel and mash the very ripe bananas. Chop the walnuts and measure the maple syrup and oats.", 5, 0, nil, ids("banana", "walnuts", "maple-syrup", "oats"), nil, ids("prepared-oatmeal-toppings")),
				step("heat-oatmeal-water", "Heat the water", "Combine 1,124 g water (4¾ cups total) and the pinch of iodized salt in a small saucepan. Heat over medium until steaming hot but not boiling.", 1, 4, stove, ids("iodized-salt"), nil, ids("steaming-water")),
				step("cook-banana-oatmeal", "Cook until creamy", "Stir in the oats. Cook, stirring, until creamy, about 1 to 2 minutes.", 3, 2, stove, ids("steaming-water", "oats"), ids("heat-oatmeal-water"), ids("cooked-oatmeal")),
				step("finish-banana-oatmeal", "Finish and serve", "Remove from the heat and stir in the mashed banana and maple syrup. Divide into four bowls and top with the chopped walnuts.", 3, 0, nil, ids("cooked-oatmeal", "prepared-oatmeal-toppings"), ids("prepare-oatmeal-toppings", "cook-banana-oatmeal"), ids("banana-walnut-oatmeal")),
			}}},
		}},
		{bakedOats, recipe.CreateInput{
			MealSlots: ids("breakfast", "snack"),
			Name:      "Apple walnut baked oats", CanonicalYield: "2",
			Notes:  "A make-ahead warm breakfast. Dice the apple small so it softens as the oats bake; let the dish rest briefly before serving.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("oats", "Rolled oats", "100", "dry; use certified gluten-free oats if needed"),
				ingredient("soy-milk", "Unsweetened soy milk", "240", "plain"),
				ingredient("apple", "Apple", "150", "cored and finely diced with skin"),
				ingredient("walnuts", "Walnuts", "20", "roughly chopped"),
				ingredient("chia", "Chia seeds", "10", ""),
				ingredient("maple-syrup", "Maple syrup", "12", ""),
				ingredient("cinnamon", "Ground cinnamon", "1", ""),
			},
			Methods: []recipe.Method{{ID: "bake", Name: "Baked oats", PreparationMode: "cooking", RequiredAppliances: oven, Steps: []recipe.MethodStep{
				step("prepare-dish", "Heat the oven and prepare the dish", "Heat the oven to 190°C (375°F). Lightly grease a small baking dish or line it with parchment. Core and finely dice the apple.", 5, 0, oven, ids("apple"), nil, ids("prepared-dish", "diced-apple")),
				step("mix-oats", "Mix the oats", "Stir the oats, chia seeds, and cinnamon together in the dish. Pour in the soy milk and maple syrup, then fold in the diced apple and half of the walnuts.", 4, 0, nil, ids("oats", "chia", "cinnamon", "soy-milk", "maple-syrup", "diced-apple", "walnuts"), ids("prepare-dish"), ids("oat-mixture")),
				step("bake-oats", "Bake until set", "Scatter the remaining walnuts over the top. Bake until the center is set and the edges are lightly golden, about 28 minutes.", 1, 28, oven, ids("oat-mixture", "walnuts"), ids("mix-oats"), ids("baked-oats")),
				step("rest-oats", "Rest and serve", "Let the baked oats stand for 5 minutes, then divide into two servings. Refrigerate leftovers promptly.", 2, 5, nil, ids("baked-oats"), ids("bake-oats"), ids("apple-walnut-oat-servings")),
			}}},
		}},
		{curry, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Tomato chickpea curry", CanonicalYield: "4",
			Notes:  "A batchable one-pot curry served on its own. Chickpeas are weighed drained and rinsed; canned tomatoes include their juice.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("chickpeas", "Canned chickpeas", "480", "drained and rinsed weight"),
				ingredient("sweet-potato", "Sweet potato", "400", "peeled and cut into small cubes"),
				ingredient("canned-tomatoes", "Canned tomatoes", "600", "no salt added, with juice"),
				ingredient("onion", "Onion", "140", "diced"),
				ingredient("garlic", "Garlic", "10", "minced"),
				ingredient("olive-oil", "Olive oil", "18", ""),
				ingredient("curry-powder", "Curry powder", "8", ""),
				ingredient("spinach", "Spinach", "120", "washed and roughly chopped"),
			},
			Methods: []recipe.Method{{ID: "stovetop", Name: "One-pot stovetop", PreparationMode: "cooking", RequiredAppliances: stove, Batchable: true, ReheatMinutes: &reheat, Steps: []recipe.MethodStep{
				step("prep-curry", "Prepare the vegetables", "Dice the onion, mince the garlic, peel and cube the sweet potato, and roughly chop the spinach.", 8, 0, nil, ids("onion", "garlic", "sweet-potato", "spinach"), nil, ids("prepared-curry-vegetables")),
				step("bloom-curry", "Bloom the curry spices", "Warm the oil in a heavy pot over medium heat. Soften the onion, then stir in the garlic and curry powder for 30 seconds until fragrant.", 5, 2, stove, ids("prepared-curry-vegetables", "olive-oil", "curry-powder"), ids("prep-curry"), ids("curry-base")),
				step("simmer-curry", "Simmer until tender", "Stir in sweet potato, chickpeas, and tomatoes with their juice. Bring to a gentle simmer, cover, and cook until the sweet potato is tender, about 22 minutes; stir occasionally and add water if it gets too thick.", 3, 22, stove, ids("curry-base", "sweet-potato", "chickpeas", "canned-tomatoes"), ids("bloom-curry"), ids("cooked-curry")),
				step("finish-curry", "Wilt the spinach and portion", "Fold in the spinach until just wilted. Divide into four servings; serve now or cool promptly in shallow containers for later.", 3, 2, stove, ids("cooked-curry", "spinach"), ids("simmer-curry"), ids("chickpea-curry-servings")),
			}}},
		}},
		{sesameTofu, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Sesame tofu bowl", CanonicalYield: "2",
			Notes:  "Broccoli is recorded as 608 g using the USDA FoodData Central bunch measure; actual head size varies. Dry rice, soy sauce, oil, and sesame use USDA SR Legacy portion weights for the stated cup or tablespoon amounts.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("tofu", "Firm tofu", "400", "calcium-set, drained and cut into cubes"),
				ingredient("broccoli", "Broccoli", "608", "one USDA-reported bunch, cut into florets"),
				ingredient("rice-dry", "Dry white rice", "150", "long-grain and unenriched, rinsed; 150 g is about 0.8 US cup per USDA measure"),
				ingredient("soy-sauce", "Soy sauce", "32", "2 tbsp; USDA measure 16 g per tbsp; contains wheat and soy"),
				ingredient("olive-oil", "Cooking oil", "13.5", "1 tbsp; USDA measure 13.5 g per tbsp"),
				ingredient("sesame-seeds", "Sesame seeds", "9", "1 tbsp; USDA measure 9 g per tbsp"),
			},
			RequiredAppliances: stove,
			Methods: []recipe.Method{{ID: "stovetop", Name: "Stovetop", PreparationMode: "cooking", RequiredAppliances: stove, Steps: []recipe.MethodStep{
				step("cook-rice", "Cook the rice", "Rinse the dry rice. Combine it with water in a covered saucepan and simmer until tender, about 20 minutes; let stand briefly and fluff.", 2, 18, stove, ids("rice-dry"), nil, ids("cooked-rice")),
				step("prep-tofu-broccoli", "Prep tofu and broccoli", "Drain and cube the tofu. Cut the broccoli bunch into bite-size florets.", 5, 0, nil, ids("tofu", "broccoli"), nil, ids("prepared-tofu", "prepared-broccoli")),
				step("cook-tofu", "Cook the tofu", "Heat the olive oil in a skillet. Add the tofu and brown on several sides until hot throughout.", 4, 0, stove, ids("prepared-tofu", "olive-oil"), ids("prep-tofu-broccoli"), ids("cooked-tofu")),
				step("finish-bowls", "Finish and serve", "Steam the broccoli in a covered pan with a splash of water until crisp-tender. Stir in the soy sauce, divide over the cooked rice with the tofu, and finish with sesame seeds.", 4, 2, stove, ids("prepared-broccoli", "soy-sauce", "cooked-rice", "cooked-tofu", "sesame-seeds"), ids("cook-rice", "cook-tofu"), ids("sesame-tofu-bowls")),
			}}},
		}},
		{salmon, recipe.CreateInput{
			MealSlots: ids("dinner"),
			Name:      "Lemon salmon plate", CanonicalYield: "2",
			Notes:  "A warm plate with roasted broccoli and brown rice. Weigh the rice after cooking. Timing starts with a cold oven.",
			Groups: []string{"fish"},
			Ingredients: []recipe.Ingredient{
				ingredient("salmon", "Salmon fillets", "340", "raw, patted dry"),
				ingredient("broccoli", "Broccoli", "300", "cut into florets"),
				ingredient("brown-rice", "Cooked brown rice", "300", "cooked weight"),
				ingredient("olive-oil", "Olive oil", "18", ""),
				ingredient("lemon-juice", "Lemon juice", "25", "freshly squeezed"),
				ingredient("garlic", "Garlic", "6", "minced"),
				ingredient("iodized-salt", "Iodized table salt", "2", "check package label; iodine varies by product"),
				ingredient("black-pepper", "Black pepper", "1", "ground"),
			},
			Methods: []recipe.Method{{ID: "oven", Name: "Sheet pan", PreparationMode: "cooking", RequiredAppliances: oven, Steps: []recipe.MethodStep{
				step("heat-oven", "Heat the oven", "Set the oven to 425°F (220°C) and line a sheet pan.", 2, 10, oven, nil, nil, nil),
				step("season-broccoli", "Season the broccoli", "Toss the florets with the oil and spread them on half the pan.", 4, 0, nil, ids("broccoli", "olive-oil"), nil, ids("seasoned-broccoli")),
				step("season-salmon", "Season the salmon", "Stir together lemon, garlic, salt, and pepper. Rub the mixture over the fillets.", 4, 0, nil, ids("salmon", "lemon-juice", "garlic", "iodized-salt", "black-pepper"), nil, ids("seasoned-salmon")),
				step("roast-broccoli", "Start the broccoli", "Roast the broccoli on its own for 8 minutes.", 1, 8, oven, ids("seasoned-broccoli"), ids("heat-oven", "season-broccoli"), ids("part-roasted-broccoli")),
				step("roast-salmon", "Finish roasting", "Add salmon to the open half of the pan. Roast until the thickest point reaches 145°F (63°C), about 10–14 minutes.", 2, 12, oven, ids("part-roasted-broccoli", "seasoned-salmon"), ids("roast-broccoli", "season-salmon"), ids("roasted-salmon-and-broccoli")),
				step("warm-rice", "Warm the rice", "Heat the cooked rice with a splash of water in a covered oven-safe dish until steaming.", 1, 10, oven, ids("brown-rice"), ids("heat-oven"), ids("warm-rice")),
				step("plate", "Plate", "Divide the warm rice, salmon, and broccoli between two plates.", 2, 0, nil, ids("warm-rice", "roasted-salmon-and-broccoli"), ids("roast-salmon", "warm-rice"), ids("salmon-plates")),
			}}},
		}},
		{tofu, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Crispy tofu bowls", CanonicalYield: "2",
			Notes:  "Brown the tofu before adding tamari. Weigh the rice after cooking. Add the lemon vegetables just before serving for crunch.",
			Groups: []string{"plant"},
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
				ingredient("iodized-salt", "Iodized table salt", "3", "check package label; iodine varies by product"),
			},
			Methods: []recipe.Method{{ID: "stovetop", Name: "One-pot stovetop", PreparationMode: "cooking", RequiredAppliances: stove, Batchable: true, ReheatMinutes: &reheat, Steps: []recipe.MethodStep{
				step("slice-veg", "Cut the vegetables", "Dice the onion, mince the garlic, and cut the sweet potato into roughly ½-inch cubes.", 9, 0, nil, ids("onion", "garlic", "sweet-potato"), nil, ids("diced-onion", "minced-garlic", "sweet-potato-cubes")),
				step("aromatic-base", "Build the smoky base", "Soften the onion in oil over medium heat. Add garlic, smoked paprika, and chili powder and stir for 30 seconds.", 5, 2, stove, ids("diced-onion", "minced-garlic", "olive-oil", "paprika", "chili-powder"), ids("slice-veg"), ids("smoky-base")),
				step("simmer", "Simmer the chili", "Stir in the sweet potato, tomatoes, beans, and salt. Bring to a simmer, then cook covered until the sweet potato is tender. Stir occasionally and loosen with a splash of water if needed.", 4, 22, stove, ids("smoky-base", "sweet-potato-cubes", "kidney-beans", "canned-tomatoes", "iodized-salt"), ids("aromatic-base"), ids("cooked-chili")),
				step("portion", "Portion the batch", "Divide into four servings. Serve immediately or cool promptly in shallow containers.", 4, 0, nil, ids("cooked-chili"), ids("simmer"), ids("chili-servings")),
			}}},
		}},
		{oats, recipe.CreateInput{
			MealSlots: ids("breakfast"),
			Name:      "Cinnamon pear oats", CanonicalYield: "2",
			Notes:  "Make the night before with unsweetened soy milk and keep covered in the refrigerator.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("oats", "Rolled oats", "110", "dry"),
				ingredient("soy-milk", "Unsweetened soy milk", "320", ""),
				ingredient("chia", "Chia seeds", "18", ""),
				ingredient("pear", "Pear", "220", "cored and diced"),
				ingredient("cinnamon", "Ground cinnamon", "2", ""),
				ingredient("maple-syrup", "Maple syrup", "16", ""),
			},
			Methods: []recipe.Method{{ID: "overnight", Name: "Overnight oats", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("mix", "Mix the oats", "Stir the oats, soy milk, chia, cinnamon, and maple syrup. Divide between two covered jars.", 5, 0, nil, ids("oats", "soy-milk", "chia", "cinnamon", "maple-syrup"), nil, ids("oat-jars")),
				step("chill", "Chill overnight", "Refrigerate for at least 6 hours, until the oats soften and the mixture thickens.", 0, 360, nil, ids("oat-jars"), ids("mix"), ids("overnight-oats")),
				step("add-pear", "Add fresh pear", "Dice the pear and spoon it over the oats before serving.", 3, 0, nil, ids("overnight-oats", "pear"), ids("chill"), ids("pear-oats")),
			}}},
		}},
		{scramble, recipe.CreateInput{
			MealSlots: ids("breakfast", "lunch"),
			Name:      "Savory tofu scramble", CanonicalYield: "2",
			Notes:  "Crumble the tofu into small curds and cook the broccoli until just tender. Fold in the tomato at the end so it stays bright.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("tofu", "Firm tofu", "300", "drained and crumbled into bite-size pieces"),
				ingredient("broccoli", "Broccoli", "120", "finely chopped into small florets"),
				ingredient("fresh-tomato", "Tomato", "120", "diced"),
				ingredient("onion", "Onion", "50", "finely diced"),
				ingredient("olive-oil", "Olive oil", "10", ""),
				ingredient("tamari", "Tamari", "10", ""),
				ingredient("garlic", "Garlic", "4", "minced"),
				ingredient("iodized-salt", "Iodized table salt", "1", "check package label; iodine varies by product"),
				ingredient("black-pepper", "Black pepper", "0.5", "ground"),
			},
			Methods: []recipe.Method{{ID: "stovetop", Name: "Stovetop", PreparationMode: "cooking", RequiredAppliances: stove, Steps: []recipe.MethodStep{
				step("prep", "Prepare the tofu and vegetables", "Crumble the tofu into small curds. Finely chop the broccoli, dice the tomato and onion, and mince the garlic.", 8, 0, nil, ids("tofu", "broccoli", "fresh-tomato", "onion", "garlic"), nil, ids("prepped-scramble")),
				step("cook-vegetables", "Cook the broccoli and onion", "Warm the oil in a skillet over medium heat. Add the broccoli and onion and cook, stirring, until the broccoli is bright green and just tender, about 5 minutes.", 5, 0, stove, ids("broccoli", "onion", "olive-oil"), ids("prep"), ids("tender-vegetables")),
				step("warm-tofu", "Season and warm the tofu", "Add the crumbled tofu, garlic, and tamari. Stir gently until hot throughout and lightly golden in spots, 5–7 minutes.", 6, 6, stove, ids("prepped-scramble", "garlic", "tamari"), ids("cook-vegetables"), ids("seasoned-tofu")),
				step("finish", "Finish and serve", "Fold in the diced tomato. Season with salt and black pepper, then divide into two servings.", 2, 0, nil, ids("seasoned-tofu", "fresh-tomato", "iodized-salt", "black-pepper"), ids("warm-tofu"), ids("tofu-scramble")),
			}}},
		}},
		{lentilPilaf, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Lentil quinoa spinach pilaf", CanonicalYield: "2",
			Notes:  "Weights are for cooked, drained lentils and cooked quinoa. Fold the spinach in at the end so it wilts without losing its color.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("lentils-cooked", "Cooked lentils", "320", "boiled without salt, drained"),
				ingredient("quinoa-cooked", "Cooked quinoa", "300", "cooked weight"),
				ingredient("spinach", "Spinach", "120", "washed and roughly chopped"),
				ingredient("onion", "Onion", "50", "finely diced"),
				ingredient("garlic", "Garlic", "5", "minced"),
				ingredient("olive-oil", "Olive oil", "12", ""),
				ingredient("lemon-juice", "Lemon juice", "20", "freshly squeezed"),
				ingredient("paprika", "Paprika", "2", ""),
				ingredient("black-pepper", "Black pepper", "0.5", "ground"),
				ingredient("iodized-salt", "Iodized table salt", "1.5", "check package label; iodine varies by product"),
			},
			Methods: []recipe.Method{{ID: "stovetop", Name: "Stovetop", PreparationMode: "cooking", RequiredAppliances: stove, Steps: []recipe.MethodStep{
				step("prepare-aromatics", "Prepare the aromatics", "Finely dice the onion and mince the garlic. Rinse and drain the cooked lentils if they were stored in cooking liquid.", 5, 0, nil, ids("onion", "garlic", "lentils-cooked"), nil, ids("prepared-aromatics", "drained-lentils")),
				step("soften-onion", "Soften the onion", "Warm the oil in a wide skillet over medium heat. Add the onion and cook, stirring, until translucent, about 4 minutes.", 4, 0, stove, ids("onion", "olive-oil"), ids("prepare-aromatics"), ids("softened-onion")),
				step("bloom-spices", "Bloom the garlic and paprika", "Stir in the garlic, paprika, and black pepper. Cook for 30 seconds, just until fragrant.", 1, 0, stove, ids("garlic", "paprika", "black-pepper"), ids("soften-onion"), ids("spiced-onion")),
				step("warm-grains", "Warm the lentils and quinoa", "Add the drained lentils and cooked quinoa. Stir gently until evenly coated and hot throughout, about 5 minutes.", 5, 0, stove, ids("drained-lentils", "quinoa-cooked"), ids("bloom-spices"), ids("warm-pilaf")),
				step("finish-pilaf", "Wilt the spinach and finish", "Fold in the spinach, lemon juice, and salt. Stir until the spinach is just wilted, then divide into two servings.", 3, 0, stove, ids("warm-pilaf", "spinach", "lemon-juice", "iodized-salt"), ids("warm-grains"), ids("lentil-quinoa-pilaf")),
			}}},
		}},
		{beanHash, recipe.CreateInput{
			MealSlots: ids("breakfast", "lunch"),
			Name:      "Black bean sweet potato hash", CanonicalYield: "2",
			Notes:  "A filling, soy-free savory breakfast. The listed ingredients contain no soy; check product labels for cross-contact information. Weigh the beans after draining and rinsing; add the avocado just before serving.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("black-beans", "Canned low-sodium black beans", "300", "drained and rinsed"),
				ingredient("sweet-potato", "Sweet potato", "300", "peeled and cut into 1 cm cubes"),
				ingredient("onion", "Onion", "80", "diced"),
				ingredient("fresh-tomato", "Tomato", "100", "diced"),
				ingredient("spinach", "Spinach", "60", "washed and roughly chopped"),
				ingredient("avocado", "Avocado", "70", "peeled, pitted, and diced"),
				ingredient("olive-oil", "Olive oil", "8", ""),
				ingredient("garlic", "Garlic", "4", "minced"),
				ingredient("chili-powder", "Chili powder", "2", ""),
				ingredient("lemon-juice", "Lemon juice", "10", "freshly squeezed"),
			},
			Methods: []recipe.Method{{ID: "stovetop", Name: "One-pan breakfast hash", PreparationMode: "cooking", RequiredAppliances: stove, Steps: []recipe.MethodStep{
				step("prep-hash", "Prepare the vegetables", "Dice the onion and tomato, mince the garlic, cut the peeled sweet potato into small cubes, and roughly chop the spinach.", 8, 0, nil, ids("onion", "fresh-tomato", "garlic", "sweet-potato", "spinach"), nil, ids("prepared-hash-vegetables")),
				step("cook-sweet-potato", "Soften the sweet potato", "Warm the oil in a covered skillet over medium-low heat. Add the sweet potato with 2 tablespoons of water, cover, and cook until nearly tender, stirring once or twice, about 12 minutes.", 3, 12, stove, ids("olive-oil", "prepared-hash-vegetables"), ids("prep-hash"), ids("soft-sweet-potato")),
				step("warm-beans", "Season and warm the beans", "Stir in the onion and garlic and cook until fragrant. Add the drained black beans, tomato, and chili powder; cook uncovered until hot and the tomato softens, about 6 minutes.", 4, 6, stove, ids("soft-sweet-potato", "black-beans", "prepared-hash-vegetables", "chili-powder"), ids("cook-sweet-potato"), ids("seasoned-breakfast-hash")),
				step("finish-hash", "Wilt the spinach and serve", "Fold in the spinach until just wilted. Finish with lemon juice and serve with the diced avocado.", 3, 1, stove, ids("seasoned-breakfast-hash", "spinach", "lemon-juice", "avocado"), ids("warm-beans"), ids("black-bean-sweet-potato-hash")),
			}}},
		}},
		{roastedBowl, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Roasted chickpea and sweet potato bowls", CanonicalYield: "4",
			Notes:  "Use cooked quinoa prepared ahead or saved from another meal. Dry the rinsed chickpeas well so they roast instead of steam; keep extra portions chilled and reheat until hot throughout.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("chickpeas", "Canned chickpeas", "480", "drained, rinsed, and dried well"),
				ingredient("sweet-potato", "Sweet potato", "500", "cut into 2 cm cubes"),
				ingredient("quinoa-cooked", "Cooked quinoa", "400", "cooked weight; prepared ahead"),
				ingredient("spinach", "Spinach", "100", "washed and roughly chopped"),
				ingredient("onion", "Onion", "120", "cut into wedges"),
				ingredient("olive-oil", "Olive oil", "18", "divided"),
				ingredient("lemon-juice", "Lemon juice", "32", "freshly squeezed"),
				ingredient("garlic", "Garlic", "8", "minced"),
				ingredient("paprika", "Paprika", "3", "ground"),
				ingredient("iodized-salt", "Iodized table salt", "3", "divided"),
				ingredient("black-pepper", "Black pepper", "1", "ground"),
			},
			Methods: []recipe.Method{{ID: "sheet-pan", Name: "Sheet pan", PreparationMode: "cooking", RequiredAppliances: oven, Batchable: true, ReheatMinutes: &reheat, Steps: []recipe.MethodStep{
				step("heat-oven", "Heat the oven", "Heat the oven to 220°C (425°F) and line a rimmed baking sheet.", 2, 8, oven, nil, nil, ids("hot-lined-sheet")),
				step("season-tray", "Season the chickpeas and vegetables", "Pat the chickpeas dry. Toss them with the sweet potato, onion, half the oil, paprika, garlic, half the salt, and black pepper.", 8, 0, nil, ids("chickpeas", "sweet-potato", "onion", "olive-oil", "paprika", "garlic", "iodized-salt", "black-pepper"), nil, ids("seasoned-tray")),
				step("roast-tray", "Roast until browned and tender", "Spread the mixture in one layer on the hot sheet. Roast, stirring once, until the sweet potato is tender and chickpeas are browned at the edges, 25–30 minutes.", 2, 27, oven, ids("seasoned-tray", "hot-lined-sheet"), ids("heat-oven", "season-tray"), ids("roasted-chickpeas-and-vegetables")),
				step("dress-quinoa", "Dress the quinoa", "Warm the cooked quinoa. Stir in the remaining oil, lemon juice, and salt.", 3, 2, nil, ids("quinoa-cooked", "olive-oil", "lemon-juice", "iodized-salt"), nil, ids("lemon-quinoa")),
				step("serve-bowls", "Build the bowls", "Divide the quinoa and spinach among four bowls. Top with the hot roasted chickpeas and vegetables; the heat will soften the spinach. Serve now or pack portions for later.", 4, 0, nil, ids("lemon-quinoa", "spinach", "roasted-chickpeas-and-vegetables"), ids("roast-tray", "dress-quinoa"), ids("roasted-chickpea-sweet-potato-bowls")),
			}}},
		}},
		{yogurt, recipe.CreateInput{
			MealSlots: ids("breakfast", "snack"),
			Name:      "Apple & walnut yogurt", CanonicalYield: "1",
			Notes:  "A cold breakfast or a more substantial snack. Dice the apple just before eating to keep it crisp.",
			Groups: []string{"milk"},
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
				ingredient("iodized-salt", "Iodized table salt", "2", "check package label; iodine varies by product"),
				ingredient("black-pepper", "Black pepper", "1", "ground"),
			},
			Methods: []recipe.Method{{ID: "assembly", Name: "Cold assembly", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("chop", "Chop the vegetables", "Dice the cucumber and tomato and finely chop the parsley.", 7, 0, nil, ids("cucumber", "fresh-tomato", "parsley"), nil, ids("chopped-vegetables")),
				step("dressing", "Whisk the dressing", "Whisk lemon juice, olive oil, salt, and black pepper.", 2, 0, nil, ids("lemon-juice", "olive-oil", "iodized-salt", "black-pepper"), nil, ids("lemon-dressing")),
				step("toss", "Toss and serve", "Toss the chickpeas with chopped vegetables and dressing. Divide between two bowls or sealable containers.", 2, 0, nil, ids("chickpeas", "chopped-vegetables", "lemon-dressing"), ids("chop", "dressing"), ids("chickpea-salad")),
			}}},
		}},
		{quinoaChickpeas, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Tomato spinach chickpeas over quinoa", CanonicalYield: "2",
			Notes:  "A warm, quick pantry meal with cooked quinoa and canned chickpeas. The listed ingredients contain no soy; check product labels for cross-contact information.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("chickpeas", "Canned chickpeas", "240", "drained and rinsed weight"),
				ingredient("quinoa-cooked", "Cooked quinoa", "300", "cooked weight"),
				ingredient("fresh-tomato", "Tomato", "180", "diced"),
				ingredient("spinach", "Spinach", "80", "washed and roughly chopped"),
				ingredient("onion", "Onion", "60", "finely diced"),
				ingredient("garlic", "Garlic", "5", "minced"),
				ingredient("olive-oil", "Olive oil", "10", ""),
				ingredient("lemon-juice", "Lemon juice", "20", "freshly squeezed"),
				ingredient("iodized-salt", "Iodized table salt", "1", "check package label; iodine varies by product"),
			},
			Methods: []recipe.Method{{ID: "stovetop", Name: "Stovetop", PreparationMode: "cooking", RequiredAppliances: stove, Steps: []recipe.MethodStep{
				step("prep-skillet", "Prepare the vegetables", "Dice the tomato and onion, mince the garlic, and roughly chop the spinach.", 6, 0, nil, ids("fresh-tomato", "onion", "garlic", "spinach"), nil, ids("prepared-skillet-vegetables")),
				step("soften-tomato", "Soften the onion and tomato", "Warm the olive oil in a skillet over medium heat. Add the onion and tomato and cook, stirring, until the onion softens and the tomato releases its juices.", 5, 5, stove, ids("onion", "fresh-tomato", "olive-oil"), ids("prep-skillet"), ids("tomato-base")),
				step("simmer-chickpeas", "Warm the chickpeas", "Stir in the garlic, drained chickpeas, and a splash of water. Simmer until the chickpeas are hot and the tomato forms a light sauce.", 3, 8, stove, ids("garlic", "chickpeas", "tomato-base"), ids("soften-tomato"), ids("warm-chickpeas")),
				step("finish-bowls", "Wilt the spinach and serve", "Fold in the spinach, lemon juice, and salt until the greens just wilt. Warm the cooked quinoa, divide it between two bowls, and spoon the chickpea skillet over the top.", 4, 2, stove, ids("warm-chickpeas", "spinach", "lemon-juice", "iodized-salt", "quinoa-cooked"), ids("simmer-chickpeas"), ids("chickpea-quinoa-bowls")),
			}}},
		}},
		{lentilQuinoaSalad, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Lemon lentil quinoa salad", CanonicalYield: "2",
			Notes:  "A no-cook lunch when the lentils and quinoa are already cooked. Chill promptly and keep the lemon dressing separate if packing ahead. The listed ingredients contain no soy; check packaged-food labels and cross-contact information.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("lentils-cooked", "Cooked lentils", "300", "cooled; cooked without salt"),
				ingredient("quinoa-cooked", "Cooked quinoa", "260", "cooled"),
				ingredient("cucumber", "Cucumber", "160", "diced with peel"),
				ingredient("fresh-tomato", "Tomato", "160", "diced"),
				ingredient("spinach", "Spinach", "50", "washed and thinly sliced"),
				ingredient("parsley", "Flat-leaf parsley", "16", "chopped"),
				ingredient("lemon-juice", "Lemon juice", "30", "freshly squeezed"),
				ingredient("olive-oil", "Olive oil", "16", ""),
				ingredient(sunflowerSeeds, "Sunflower seed kernels", "30", "plain, unsalted; divide between two servings"),
				ingredient("iodized-salt", "Iodized table salt", "1", "check package label; iodine varies by product"),
			},
			Methods: []recipe.Method{{ID: "assembly", Name: "Cold assembly", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("prep-salad-vegetables", "Prepare the vegetables", "Dice the cucumber and tomato, thinly slice the spinach, and chop the parsley.", 6, 0, nil, ids("cucumber", "fresh-tomato", "spinach", "parsley"), nil, ids("salad-vegetables")),
				step("whisk-salad-dressing", "Whisk the lemon dressing", "Whisk the lemon juice, olive oil, and salt until combined.", 2, 0, nil, ids("lemon-juice", "olive-oil", "iodized-salt"), nil, ids("lemon-dressing")),
				step("toss-lentil-quinoa-salad", "Toss and serve", "Fold the cooked lentils and quinoa together with the vegetables and dressing. Divide between two bowls and top with sunflower seed kernels; taste and adjust the lemon before serving.", 3, 0, nil, ids("lentils-cooked", "quinoa-cooked", "salad-vegetables", "lemon-dressing", sunflowerSeeds), ids("prep-salad-vegetables", "whisk-salad-dressing"), ids("lentil-quinoa-salad")),
			}}},
		}},
		{edamameRiceSalad, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"),
			Name:      "Edamame brown rice salad", CanonicalYield: "2",
			Notes:  "Use fully cooked, cooled brown rice and prepared edamame. Keep chilled until serving. Edamame and tamari contain soy; sesame seeds contain sesame. Check package labels and cross-contact information.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("edamame", "Prepared edamame", "240", "thawed and drained; USDA record is frozen, prepared edamame"),
				ingredient("brown-rice", "Cooked brown rice", "260", "cooked weight and cooled promptly"),
				ingredient("cucumber", "Cucumber", "140", "diced with peel"),
				ingredient("carrot", "Carrot", "80", "coarsely grated"),
				ingredient("spinach", "Spinach", "40", "washed and thinly sliced"),
				ingredient("sesame-seeds", "Sesame seeds", "10", "toasted if desired"),
				ingredient(sunflowerSeeds, "Sunflower seed kernels", "30", "plain, unsalted; divide between two servings"),
				ingredient("tamari", "Tamari", "18", "check the package label for ingredients and allergens"),
				ingredient("lemon-juice", "Lemon juice", "20", "freshly squeezed"),
				ingredient("olive-oil", "Olive oil", "8", ""),
			},
			Methods: []recipe.Method{{ID: "cold-assembly", Name: "Cold assembly", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("prepare-edamame", "Thaw and drain the edamame", "Thaw the prepared edamame according to its package directions, then drain it well.", 2, 0, nil, ids("edamame"), nil, ids("thawed-edamame")),
				step("prepare-salad-vegetables", "Prepare the vegetables", "Dice the cucumber, coarsely grate the carrot, and thinly slice the spinach.", 5, 0, nil, ids("cucumber", "carrot", "spinach"), nil, ids("salad-vegetables")),
				step("whisk-edamame-dressing", "Whisk the dressing", "Whisk the tamari, lemon juice, and olive oil together.", 2, 0, nil, ids("tamari", "lemon-juice", "olive-oil"), nil, ids("salad-dressing")),
				step("toss-edamame-salad", "Toss and portion", "Fold the cooled brown rice and drained edamame together with the vegetables and dressing. Divide between two bowls and sprinkle with sesame and sunflower seed kernels.", 4, 0, nil, ids("brown-rice", "thawed-edamame", "salad-vegetables", "salad-dressing", "sesame-seeds", sunflowerSeeds), ids("prepare-edamame", "prepare-salad-vegetables", "whisk-edamame-dressing"), ids("edamame-brown-rice-salad")),
			}}},
		}},
		{tofuEdamameBowl, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"), Name: "Tofu edamame crunch bowl", CanonicalYield: "2",
			Notes:  "A high-protein cold bowl using fully cooked rice and ready-to-eat tofu. If the tofu package does not identify it as ready-to-eat, cook it using the package directions, cool it promptly, then assemble. Keep refrigerated until serving.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("tofu", "Firm tofu", "360", "use ready-to-eat tofu, or cook according to package directions and cool promptly"),
				ingredient("edamame", "Prepared edamame", "200", "fully cooked, thawed and drained"),
				ingredient("brown-rice", "Cooked brown rice", "260", "fully cooked and cooled promptly"),
				ingredient("cucumber", "Cucumber", "160", "diced with peel"),
				ingredient("carrot", "Carrot", "100", "coarsely grated"),
				ingredient("broccoli", "Broccoli", "100", "finely chopped; serve raw in the bowl"),
				ingredient("spinach", "Spinach", "60", "washed and thinly sliced"),
				ingredient("lemon-juice", "Lemon juice", "30", "freshly squeezed"),
				ingredient("tamari", "Tamari", "20", "check the package label for ingredients and allergens"),
				ingredient("sesame-seeds", "Sesame seeds", "12", "sprinkle over the bowls"),
				ingredient(sunflowerSeeds, "Sunflower seed kernels", "30", "plain, unsalted; divide between two servings"),
			},
			Methods: []recipe.Method{{ID: "cold-assembly", Name: "Cold assembly", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("prepare-bowl-vegetables", "Prepare the vegetables", "Dice the cucumber, grate the carrot, finely chop the broccoli, and thinly slice the washed spinach.", 7, 0, nil, ids("cucumber", "carrot", "broccoli", "spinach"), nil, ids("bowl-vegetables")),
				step("mix-bowl-sauce", "Mix the lemon tamari dressing", "Stir the lemon juice and tamari together.", 1, 0, nil, ids("lemon-juice", "tamari"), nil, ids("lemon-tamari-dressing")),
				step("assemble-tofu-edamame-bowls", "Assemble and serve", "Divide the fully cooked, cooled brown rice, tofu, edamame, and vegetables between two bowls. Spoon over the dressing and finish with sesame and sunflower seed kernels.", 4, 0, nil, ids("brown-rice", "tofu", "edamame", "bowl-vegetables", "lemon-tamari-dressing", "sesame-seeds", sunflowerSeeds), ids("prepare-bowl-vegetables", "mix-bowl-sauce"), ids("tofu-edamame-bowls")),
			}}},
		}},
		{blackBeanQuinoa, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"), Name: "Black bean edamame quinoa bowl", CanonicalYield: "2",
			Notes:  "A no-cook protein and fiber bowl. Use fully cooked, cooled quinoa and beans that have been drained and rinsed; keep refrigerated until serving.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("black-beans", "Canned low-sodium black beans", "300", "drained and rinsed"),
				ingredient("edamame", "Prepared edamame", "180", "fully cooked, thawed and drained"),
				ingredient("quinoa-cooked", "Cooked quinoa", "300", "fully cooked and cooled promptly"),
				ingredient("fresh-tomato", "Tomato", "160", "diced"),
				ingredient("cucumber", "Cucumber", "120", "diced with peel"),
				ingredient("broccoli", "Broccoli", "100", "finely chopped; serve raw in the bowl"),
				ingredient("avocado", "Avocado", "100", "peeled, pitted, and diced just before serving"),
				ingredient("lemon-juice", "Lemon juice", "30", "freshly squeezed"),
				ingredient("olive-oil", "Olive oil", "10", ""),
				ingredient("chili-powder", "Chili powder", "2", ""),
				ingredient("iodized-salt", "Iodized table salt", "1", "check package label; iodine varies by product"),
				ingredient(sunflowerSeeds, "Sunflower seed kernels", "30", "plain, unsalted; divide between two servings"),
			},
			Methods: []recipe.Method{{ID: "cold-assembly", Name: "Cold assembly", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("prepare-bean-bowl-vegetables", "Prepare the vegetables", "Dice the tomato and cucumber, finely chop the broccoli, and dice the avocado just before serving.", 6, 0, nil, ids("fresh-tomato", "cucumber", "broccoli", "avocado"), nil, ids("bean-bowl-vegetables")),
				step("mix-bean-bowl-dressing", "Mix the dressing", "Stir the lemon juice, olive oil, chili powder, and salt together.", 1, 0, nil, ids("lemon-juice", "olive-oil", "chili-powder", "iodized-salt"), nil, ids("bean-bowl-dressing")),
				step("assemble-black-bean-quinoa", "Assemble and serve", "Divide the cooled quinoa, drained beans, and edamame between two bowls. Add the vegetables and dressing, fold gently, and finish with sunflower seed kernels.", 3, 0, nil, ids("quinoa-cooked", "black-beans", "edamame", "bean-bowl-vegetables", "bean-bowl-dressing", sunflowerSeeds), ids("prepare-bean-bowl-vegetables", "mix-bean-bowl-dressing"), ids("black-bean-edamame-quinoa-bowls")),
			}}},
		}},
		{savoryTofuBowl, recipe.CreateInput{
			MealSlots: ids("breakfast"), Name: "Savory tofu edamame breakfast bowl", CanonicalYield: "2",
			Notes:  "A savory, high-protein cold breakfast. Use ready-to-eat tofu and fully cooked edamame; if the tofu is not ready-to-eat, cook it according to the package directions and cool promptly before assembly.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("tofu", "Firm tofu", "320", "use ready-to-eat tofu, or cook according to package directions and cool promptly"),
				ingredient("edamame", "Prepared edamame", "160", "fully cooked, thawed and drained"),
				ingredientUnit("silk-unsweet-soymilk", "Silk Unsweet Soymilk", "500", "ml", "current manufacturer label; check the carton because formulations can change"),
				ingredient("spinach", "Spinach", "60", "washed and thinly sliced"),
				ingredient("fresh-tomato", "Tomato", "140", "diced"),
				ingredient("avocado", "Avocado", "80", "peeled, pitted, and diced just before serving"),
				ingredient("lemon-juice", "Lemon juice", "20", "freshly squeezed"),
				ingredient("sesame-seeds", "Sesame seeds", "10", ""),
				ingredient("black-pepper", "Black pepper", "0.5", "ground"),
				ingredient(sunflowerSeeds, "Sunflower seed kernels", "30", "plain, unsalted; divide between two servings"),
			},
			Methods: []recipe.Method{{ID: "cold-assembly", Name: "Cold assembly", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("prepare-tofu-breakfast-vegetables", "Prepare the vegetables", "Thinly slice the washed spinach, dice the tomato, and dice the avocado just before serving.", 5, 0, nil, ids("spinach", "fresh-tomato", "avocado"), nil, ids("tofu-breakfast-vegetables")),
				step("assemble-savory-tofu-bowls", "Assemble and serve", "Divide the tofu and edamame between two bowls. Add the vegetables, drizzle with lemon juice, and finish with sesame seeds, sunflower seed kernels, and black pepper. Serve each bowl with 250 ml of the fortified soy milk; its nutrient values are specific to the named product label.", 4, 0, nil, ids("tofu", "edamame", "silk-unsweet-soymilk", "tofu-breakfast-vegetables", "lemon-juice", "sesame-seeds", sunflowerSeeds, "black-pepper"), ids("prepare-tofu-breakfast-vegetables"), ids("savory-tofu-edamame-bowls")),
			}}},
		}},
		{proteinOvernight, recipe.CreateInput{
			MealSlots: ids("breakfast", "snack"), Name: "Soy oat protein overnight jars", CanonicalYield: "2",
			Notes:  "A make-ahead breakfast with soy milk, oats, chia, and walnuts. Stir again after five minutes so the chia hydrates evenly; cover and refrigerate overnight.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredientUnit("silk-unsweet-soymilk", "Silk Unsweet Soymilk", "700", "ml", "current manufacturer label; check the carton because formulations can change"),
				ingredient("oats", "Rolled oats", "180", "dry; use certified gluten-free oats if needed"),
				ingredient("chia", "Chia seeds", "30", ""),
				ingredient("walnuts", "Walnuts", "20", "roughly chopped"),
				ingredient(sunflowerSeeds, "Sunflower seed kernels", "30", "plain, unsalted; divide between two servings"),
				ingredient("pear", "Pear", "150", "cored and diced"),
				ingredient("maple-syrup", "Maple syrup", "12", ""),
				ingredient("cinnamon", "Ground cinnamon", "1", ""),
			},
			Methods: []recipe.Method{{ID: "overnight", Name: "Make-ahead overnight jars", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("mix-protein-oats", "Mix the oats", "Stir the soy milk, oats, chia, maple syrup, and cinnamon together. Stir again after five minutes, then divide between two covered jars.", 4, 0, nil, ids("silk-unsweet-soymilk", "oats", "chia", "maple-syrup", "cinnamon"), nil, ids("protein-oat-jars")),
				step("chill-protein-oats", "Chill overnight", "Cover and refrigerate overnight until thickened.", 0, 480, nil, ids("protein-oat-jars"), ids("mix-protein-oats"), ids("chilled-protein-oat-jars")),
				step("top-protein-oats", "Top and serve", "Top each jar with walnuts, sunflower seed kernels, and diced pear just before serving.", 2, 0, nil, ids("chilled-protein-oat-jars", "walnuts", sunflowerSeeds, "pear"), ids("chill-protein-oats"), ids("soy-oat-protein-jars")),
			}}},
		}},
		{potatoPepperSkillet, recipe.CreateInput{
			MealSlots: ids("breakfast", "lunch"), Name: "Potato and red pepper kidney bean skillet", CanonicalYield: "3",
			Notes:         "A crisp-edged, filling skillet with tender potatoes, red pepper, kidney beans, and spinach. Cut the potatoes small and cover the pan briefly so they cook through before browning.",
			CuratedSource: &recipe.CuratedSource{Attribution: "Nooch original draft; AI-assisted, owner review required", Rights: "original_recipe_owner_review_required"},
			Groups:        []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("potato-raw", "Potato", "450", "scrubbed and cut into 1.5 cm cubes; skin on"),
				ingredient("red-bell-pepper", "Red bell pepper", "180", "seeded and diced"),
				ingredient("kidney-beans", "Kidney beans", "240", "canned, drained and rinsed"),
				ingredient("celery", "Celery", "80", "finely diced"),
				ingredient("onion", "Onion", "90", "diced"),
				ingredient("spinach", "Spinach", "60", "washed and roughly chopped"),
				ingredient("garlic", "Garlic", "6", "minced"),
				ingredient("olive-oil", "Olive oil", "15", "divided"),
				ingredient("paprika", "Paprika", "2", "smoked paprika if available"),
				ingredient("lemon-juice", "Lemon juice", "15", "freshly squeezed"),
				ingredient("iodized-salt", "Iodized table salt", "1.2", "check package label; iodine varies by product"),
				ingredient("black-pepper", "Black pepper", "0.5", "ground"),
			},
			Methods: []recipe.Method{{ID: "skillet", Name: "Covered skillet", PreparationMode: "cooking", RequiredAppliances: stove, Steps: []recipe.MethodStep{
				step("cook-skillet-potatoes", "Soften and brown the potatoes", "Heat 10 g olive oil in a wide lidded skillet over medium heat. Add the potatoes, salt, and 30 g water. Cover and cook, stirring every few minutes, until nearly tender, about 12 minutes. Uncover and cook until the cut sides begin to brown.", 5, 12, stove, ids("potato-raw", "olive-oil", "iodized-salt"), nil, ids("tender-browned-potatoes")),
				step("soften-skillet-vegetables", "Soften the vegetables", "Push the potatoes to the edges. Add the remaining oil, onion, celery, and red pepper to the center. Cook until softened, about 5 minutes. Stir in the garlic and paprika for 30 seconds.", 5, 5, stove, ids("onion", "celery", "red-bell-pepper", "garlic", "paprika", "olive-oil", "tender-browned-potatoes"), ids("cook-skillet-potatoes"), ids("softened-skillet-vegetables")),
				step("finish-skillet", "Warm the beans and wilt the spinach", "Fold in the drained kidney beans and cook until hot. Add spinach and stir until just wilted. Remove from the heat, add lemon juice and black pepper, and divide into three portions.", 4, 4, stove, ids("kidney-beans", "spinach", "lemon-juice", "black-pepper", "softened-skillet-vegetables"), ids("soften-skillet-vegetables"), ids("potato-pepper-skillet-portions")),
			}}},
		}},
		{eggplantRiceBowl, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"), Name: "Eggplant and walnut tomato rice bowls", CanonicalYield: "3",
			Notes:  "Roasted eggplant and red pepper are folded into a tomato and celery skillet, then served over brown rice with walnuts and parsley. Use fully cooked brown rice; the food evidence is for cooked rice.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("eggplant", "Eggplant", "400", "cut into 2 cm cubes"),
				ingredient("red-bell-pepper", "Red bell pepper", "160", "seeded and cut into strips"),
				ingredient("celery", "Celery", "70", "thinly sliced"),
				ingredient("canned-tomatoes", "No-salt-added canned tomatoes", "300", "with juice"),
				ingredient("brown-rice", "Cooked brown rice", "450", "fully cooked and hot"),
				ingredient("walnuts", "Walnuts", "30", "roughly chopped"),
				ingredient("onion", "Onion", "70", "thinly sliced"),
				ingredient("garlic", "Garlic", "6", "minced"),
				ingredient("olive-oil", "Olive oil", "18", "divided"),
				ingredient("parsley", "Flat-leaf parsley", "10", "chopped"),
				ingredient("paprika", "Paprika", "2", "sweet or smoked"),
				ingredient("iodized-salt", "Iodized table salt", "1.2", "check package label; iodine varies by product"),
				ingredient("black-pepper", "Black pepper", "0.5", "ground"),
			},
			Methods: []recipe.Method{{ID: "roast-and-simmer", Name: "Roast eggplant and simmer tomato vegetables", PreparationMode: "cooking", RequiredAppliances: ids("oven", "stove"), Steps: []recipe.MethodStep{
				step("roast-eggplant", "Roast the eggplant and pepper", "Heat the oven to 220°C (425°F). Toss the eggplant and red pepper with 10 g olive oil, half the salt, and black pepper. Spread in one layer on a sheet pan and roast, turning once, until the eggplant is browned and tender, about 25 minutes.", 7, 25, ids("oven"), ids("eggplant", "red-bell-pepper", "olive-oil", "iodized-salt", "black-pepper"), nil, ids("roasted-eggplant-pepper")),
				step("simmer-rice-bowl-sauce", "Simmer the tomato and celery", "While the vegetables roast, warm the remaining oil in a saucepan. Add onion and celery and cook until softened, about 5 minutes. Stir in garlic and paprika for 30 seconds, then add tomatoes and a splash of water. Simmer until slightly thickened, about 10 minutes.", 6, 10, stove, ids("onion", "celery", "garlic", "paprika", "olive-oil", "canned-tomatoes"), nil, ids("tomato-celery-sauce")),
				step("assemble-rice-bowls", "Finish and serve", "Fold the roasted vegetables into the tomato sauce and heat through. Warm the cooked brown rice. Divide rice among three bowls, spoon the eggplant mixture over it, and finish with walnuts and parsley.", 4, 3, stove, ids("roasted-eggplant-pepper", "tomato-celery-sauce", "brown-rice", "walnuts", "parsley"), ids("roast-eggplant", "simmer-rice-bowl-sauce"), ids("eggplant-walnut-rice-bowls")),
			}}},
		}},
		{cabbageLentilSlaw, recipe.CreateInput{
			MealSlots: ids("lunch", "dinner"), Name: "Red cabbage apple and lentil crunch salad", CanonicalYield: "3",
			Notes:  "A crisp meal-prep salad with cabbage, apple, lentils, celery, and walnuts. Keep the dressing separate if packing ahead; add the seeds just before eating.",
			Groups: []string{"plant"},
			Ingredients: []recipe.Ingredient{
				ingredient("red-cabbage", "Red cabbage", "240", "cored and thinly shredded"),
				ingredient("lentils-cooked", "Cooked lentils", "300", "boiled without salt, drained and chilled"),
				ingredient("apple", "Apple", "140", "cored and thinly sliced with skin"),
				ingredient("celery", "Celery", "100", "thinly sliced"),
				ingredient("carrot", "Carrot", "100", "coarsely grated"),
				ingredient("walnuts", "Walnuts", "25", "roughly chopped"),
				ingredient("sunflower-seeds", "Sunflower seed kernels", "20", "plain and unsalted"),
				ingredient("lemon-juice", "Lemon juice", "30", "freshly squeezed"),
				ingredient("olive-oil", "Olive oil", "15", "for the dressing"),
				ingredient("parsley", "Flat-leaf parsley", "10", "chopped"),
				ingredient("iodized-salt", "Iodized table salt", "1", "check package label; iodine varies by product"),
				ingredient("black-pepper", "Black pepper", "0.5", "ground"),
			},
			Methods: []recipe.Method{{ID: "cold-assembly", Name: "Cold meal-prep salad", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("prepare-cabbage-salad", "Prepare the produce", "Shred the cabbage thinly, slice the celery and apple, grate the carrot, and chop the parsley. Rinse the sliced apple with a little of the lemon juice to slow browning.", 8, 0, nil, ids("red-cabbage", "celery", "apple", "carrot", "parsley", "lemon-juice"), nil, ids("prepared-slaw-vegetables")),
				step("mix-lentil-dressing", "Season the lentils and dressing", "Whisk the remaining lemon juice with olive oil, salt, and black pepper. Toss the chilled lentils with half the dressing so they are seasoned throughout.", 3, 0, nil, ids("lentils-cooked", "lemon-juice", "olive-oil", "iodized-salt", "black-pepper"), nil, ids("dressed-lentils")),
				step("assemble-lentil-slaw", "Assemble and portion", "Toss the cabbage, celery, carrot, apple, and parsley with the remaining dressing. Fold in the lentils. Divide into three portions and top with walnuts and sunflower seeds; for meal prep, pack the nuts and seeds separately until serving.", 4, 0, nil, ids("prepared-slaw-vegetables", "dressed-lentils", "walnuts", "sunflower-seeds"), ids("prepare-cabbage-salad", "mix-lentil-dressing"), ids("red-cabbage-lentil-salad-portions")),
			}}},
		}},
	}
	items = append(items, withOwnerReview(originalReviewDrafts())...)
	items = append(items, withOwnerReview(np2BatchDrafts())...)
	items = append(items, withOwnerReview(np2Batch2Drafts())...)
	items = append(items, withOwnerReview(np2BreakfastDrafts())...)
	items = append(items, withOwnerReview(np2DinnerDrafts())...)
	items = append(items, withOwnerReview(np2PortableLunchDrafts())...)
	items = append(items, withOwnerReview(np2VarietyDrafts())...)
	items = append(items, np2USDARecipeDrafts()...)
	items = append(items, withOwnerReview(np2BreakfastBatch3Drafts())...)
	items = append(items, withOwnerReview(np2PortableLunchBatch2Drafts())...)
	items = append(items, withOwnerReview(np2DinnerBatch2Drafts())...)
	for i := range items {
		items[i].input.AllergenEvidence = starterAllergenEvidence(items[i].input.Ingredients)
		if len(items[i].input.AllergenEvidence) > 0 && !strings.Contains(items[i].input.Notes, "cross-contact") {
			items[i].input.Notes += " Allergen evidence covers only the listed ingredients; check product labels and cross-contact information."
		}
	}
	return items
}
