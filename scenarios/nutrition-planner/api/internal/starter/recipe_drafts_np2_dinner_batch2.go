package starter

import "nutrition-planner/internal/recipe"

// np2DinnerBatch2Drafts adds six distinct dinner compositions for owner review.
func np2DinnerBatch2Drafts() []meal {
	oven, stove := ids("oven"), ids("stove")
	note := "Nooch original AI-assisted draft; requires owner culinary and provenance review. Check product labels and cross-contact details before use. Nutrient evidence is limited to linked food records."
	return []meal{
		{"cauliflower-chickpea-flatbreads", recipe.CreateInput{
			Name: "Spiced cauliflower chickpea flatbreads", MealSlots: ids("dinner"), CanonicalYield: "3", Groups: []string{"plant"}, Notes: note,
			Ingredients: []recipe.Ingredient{
				ingredient("cauliflower-raw", "Cauliflower", "500", "small florets"), ingredient("chickpeas", "Chickpeas", "240", "drained and rinsed"),
				ingredient("whole-wheat-flour", "Whole-wheat flour", "180", "plus 120 g water for the dough"), ingredient("olive-oil", "Olive oil", "18", "divided"),
				ingredient("cumin-seed", "Ground cumin", "3", "ground"), ingredient("lemon-juice", "Lemon juice", "20", "fresh"), ingredient("parsley", "Parsley", "12", "chopped"),
			},
			Methods: []recipe.Method{{ID: "roasted-flatbread", Name: "Roasted cauliflower flatbreads", PreparationMode: "cooking", RequiredAppliances: ids("oven", "stove"), Steps: []recipe.MethodStep{
				step("roast", "Roast the filling", "Heat the oven to 220 C. Toss cauliflower and chickpeas with 9 g oil and the cumin. Spread on a tray and roast until cauliflower is tender and browned at the edges, about 25 minutes.", 5, 25, oven, ids("cauliflower-raw", "chickpeas", "olive-oil", "cumin-seed"), nil, ids("roasted-veg")),
				step("breads", "Cook the flatbreads", "Mix flour with 120 g water to make a soft dough. Divide into six pieces and roll thinly. Cook each on a dry hot skillet, turning once, until spotted and cooked through, about 2 minutes per side.", 12, 12, stove, ids("whole-wheat-flour"), nil, ids("flatbreads")),
				step("serve", "Fill and finish", "Divide roasted vegetables between the flatbreads. Add lemon juice and parsley, drizzle with the remaining oil, and serve two flatbreads per person.", 4, 0, nil, ids("roasted-veg", "flatbreads", "lemon-juice", "parsley", "olive-oil"), ids("roast", "breads"), ids("cauliflower-chickpea-flatbreads")),
			}}},
		}},
		{"shiitake-barley-stuffed-peppers", recipe.CreateInput{
			Name: "Shiitake barley stuffed peppers", MealSlots: ids("dinner"), CanonicalYield: "4", Groups: []string{"plant"}, Notes: note,
			Ingredients: []recipe.Ingredient{
				ingredient("red-bell-pepper", "Red bell peppers", "600", "halved and seeded"), ingredient("barley-pearled-cooked", "Cooked pearled barley", "400", "cooked"),
				ingredient("navy-beans-cooked", "Cooked navy beans", "240", "drained"), ingredient("shiitake-mushrooms", "Shiitake mushrooms", "180", "chopped"),
				ingredient("onion", "Onion", "100", "diced"), ingredient("spinach", "Spinach", "100", "chopped"), ingredient("olive-oil", "Olive oil", "12", ""), ingredient("paprika", "Paprika", "2", ""),
			},
			Methods: []recipe.Method{{ID: "pepper-bake", Name: "Baked stuffed peppers", PreparationMode: "cooking", RequiredAppliances: ids("oven", "stove"), Steps: []recipe.MethodStep{
				step("fill", "Prepare the barley filling", "Heat oil in a skillet. Cook onion and mushrooms until softened, about 8 minutes. Fold in barley, beans, spinach, and paprika; stir until spinach wilts and beans are hot.", 8, 8, stove, ids("onion", "shiitake-mushrooms", "olive-oil", "barley-pearled-cooked", "navy-beans-cooked", "spinach", "paprika"), nil, ids("barley-filling")),
				step("bake", "Stuff and bake", "Heat the oven to 190 C. Fill pepper halves and arrange cut-side up in a baking dish with 60 g water. Cover and bake until peppers are tender, about 35 minutes. Divide one pepper half per serving.", 6, 35, oven, ids("red-bell-pepper", "barley-filling"), ids("fill"), ids("shiitake-barley-stuffed-peppers")),
			}}},
		}},
		{"mung-bean-cauliflower-cakes", recipe.CreateInput{
			Name: "Mung bean cauliflower cakes with beet salad", MealSlots: ids("dinner"), CanonicalYield: "3", Groups: []string{"plant"}, Notes: note,
			Ingredients: []recipe.Ingredient{
				ingredient("mung-beans-cooked", "Cooked mung beans", "420", "drained"), ingredient("cauliflower-raw", "Cauliflower", "300", "coarsely grated"),
				ingredient("oats", "Rolled oats", "60", "ground"), ingredient("chia", "Chia seeds", "10", "stirred with 30 g water"), ingredient("beets-cooked", "Cooked beets", "240", "diced"),
				ingredient("red-wine-vinegar", "Red wine vinegar", "15", ""), ingredient("olive-oil", "Olive oil", "15", "for the skillet and salad"), ingredient("parsley", "Parsley", "10", "chopped"),
			},
			Methods: []recipe.Method{{ID: "cakes", Name: "Mung bean patties with beet salad", PreparationMode: "cooking", RequiredAppliances: stove, Steps: []recipe.MethodStep{
				step("mix", "Form the patties", "Stir chia with 30 g water and leave until gelled, about 10 minutes. Mash beans coarsely, then mix with cauliflower, oats, and chia gel. Shape into six patties and let stand 5 minutes so the oats hydrate.", 8, 15, nil, ids("chia", "mung-beans-cooked", "cauliflower-raw", "oats"), nil, ids("pattie-mix")),
				step("pan", "Cook the patties", "Heat half the oil in a skillet over medium heat. Cook patties in batches until browned on both sides and hot through, about 5 minutes per side.", 5, 12, stove, ids("olive-oil", "pattie-mix"), ids("mix"), ids("mung-bean-cakes")),
				step("salad", "Dress the beets and serve", "Toss beets with vinegar, parsley, and remaining oil. Serve two patties per person with beet salad.", 4, 0, nil, ids("beets-cooked", "red-wine-vinegar", "parsley", "olive-oil", "mung-bean-cakes"), ids("pan"), ids("mung-bean-cauliflower-cakes")),
			}}},
		}},
		{"red-cabbage-lentil-savory-tart", recipe.CreateInput{
			Name: "Red cabbage and lentil savory tart", MealSlots: ids("dinner"), CanonicalYield: "4", Groups: []string{"plant"}, Notes: note,
			Ingredients: []recipe.Ingredient{
				ingredient("whole-wheat-flour", "Whole-wheat flour", "220", "plus flour for dusting"), ingredient("olive-oil", "Olive oil", "35", "divided"), ingredient("red-cabbage", "Red cabbage", "300", "shredded"),
				ingredient("lentils-cooked", "Cooked lentils", "400", "drained"), ingredient("onion", "Onion", "90", "sliced"), ingredient("balsamic-vinegar", "Balsamic vinegar", "15", ""),
				ingredient("silk-unsweet-soymilk", "Unsweetened soy milk", "200", ""), ingredient("oats", "Rolled oats", "30", "ground"),
			},
			Methods: []recipe.Method{{ID: "tart", Name: "Cabbage lentil tart", PreparationMode: "cooking", RequiredAppliances: ids("oven", "stove"), Steps: []recipe.MethodStep{
				step("crust", "Make and blind-bake the crust", "Heat oven to 190 C. Mix flour with 25 g oil and 90 g cold water until a firm dough forms. Press into a 23 cm tart tin, prick the base, line with baking paper and weights, and bake 15 minutes. Remove weights and bake 3 minutes more.", 10, 18, oven, ids("whole-wheat-flour", "olive-oil"), nil, ids("tart-shell")),
				step("fill", "Cook the filling", "Heat the remaining oil in a pan. Cook onion and cabbage with a splash of water until tender, about 15 minutes. Stir in lentils and balsamic vinegar and cook until most liquid has evaporated.", 8, 15, stove, ids("red-cabbage", "onion", "lentils-cooked", "balsamic-vinegar", "olive-oil"), nil, ids("tart-filling")),
				step("bake", "Set the tart", "Whisk soy milk with ground oats. Fold into the filling, spoon into the crust, and bake until the center is set and the edge is browned, about 25 minutes. Rest 10 minutes before cutting into four slices.", 5, 25, oven, ids("silk-unsweet-soymilk", "oats", "tart-filling", "tart-shell"), ids("crust", "fill"), ids("red-cabbage-lentil-savory-tart")),
			}}},
		}},
		{"black-eyed-pea-romaine-citrus-wraps", recipe.CreateInput{
			Name: "Black-eyed pea romaine citrus wraps", MealSlots: ids("dinner"), CanonicalYield: "2", Groups: []string{"plant"}, Notes: note,
			Ingredients: []recipe.Ingredient{
				ingredient("black-eyed-peas", "Black-eyed peas", "300", "cooked and drained"), ingredient("brown-rice", "Cooked brown rice", "300", "cooked and cooled"), ingredient("romaine", "Romaine leaves", "180", "whole leaves"),
				ingredient("orange", "Orange", "180", "segmented"), ingredient("avocado", "Avocado", "120", "diced"), ingredient("scallion", "Scallion", "25", "sliced"),
				ingredient("red-wine-vinegar", "Red wine vinegar", "12", ""), ingredient("cumin-seed", "Ground cumin", "2", "ground"),
			},
			Methods: []recipe.Method{{ID: "wraps", Name: "Citrus pea lettuce wraps", PreparationMode: "assembly", Steps: []recipe.MethodStep{
				step("season", "Season the peas", "Toss peas with vinegar, cumin, and sliced scallion. Fold in the cooked brown rice.", 4, 0, nil, ids("black-eyed-peas", "red-wine-vinegar", "cumin-seed", "scallion", "brown-rice"), nil, ids("seasoned-peas")),
				step("assemble", "Assemble wraps", "Spoon the rice and pea mixture into romaine leaves. Add orange and avocado and serve immediately.", 5, 0, nil, ids("romaine", "seasoned-peas", "orange", "avocado"), ids("season"), ids("black-eyed-pea-romaine-citrus-wraps")),
			}}},
		}},
		{"butternut-squash-millet-gratin", recipe.CreateInput{
			Name: "Butternut squash millet gratin", MealSlots: ids("dinner"), CanonicalYield: "4", Groups: []string{"plant"}, Notes: note,
			Ingredients: []recipe.Ingredient{
				ingredient("butternut-squash-raw", "Butternut squash", "650", "peeled and cut into 2 cm cubes"), ingredient("millet-cooked", "Cooked millet", "480", "cooked"),
				ingredient("chickpeas", "Chickpeas", "240", "drained and rinsed"), ingredient("silk-unsweet-soymilk", "Unsweetened soy milk", "250", ""), ingredient("spinach", "Spinach", "120", "chopped"),
				ingredient("nutmeg-ground", "Ground nutmeg", "0.5", ""), ingredient("sunflower-seeds", "Sunflower seeds", "20", ""), ingredient("olive-oil", "Olive oil", "10", "for the baking dish"),
			},
			Methods: []recipe.Method{{ID: "gratin", Name: "Squash millet gratin", PreparationMode: "cooking", RequiredAppliances: ids("oven", "stove"), Steps: []recipe.MethodStep{
				step("sauce", "Make the millet sauce", "Blend 160 g cooked millet with soy milk and nutmeg until smooth. Warm gently in a saucepan, stirring, until it thickens slightly.", 5, 6, stove, ids("millet-cooked", "silk-unsweet-soymilk", "nutmeg-ground"), nil, ids("millet-sauce")),
				step("layer", "Layer the gratin", "Heat oven to 190 C and oil a baking dish. Layer squash, the remaining 320 g millet, chickpeas, and spinach. Pour the sauce over the dish, cover, and bake until squash is tender, about 40 minutes.", 10, 40, oven, ids("olive-oil", "butternut-squash-raw", "millet-cooked", "chickpeas", "spinach", "millet-sauce"), ids("sauce"), ids("baked-gratin")),
				step("finish", "Brown and serve", "Uncover, scatter sunflower seeds over the top, and bake until lightly browned, about 8 minutes. Rest 5 minutes and divide into four portions.", 2, 8, oven, ids("sunflower-seeds", "baked-gratin"), ids("layer"), ids("butternut-squash-millet-gratin")),
			}}},
		}},
	}
}
