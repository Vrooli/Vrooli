package recipe

import (
	connect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe/recipe_v1connect"
	"nutrition-planner/internal/module"
)

var Endpoints = []module.EndpointDescriptor{{ID: "recipe_list", Path: connect.RecipeServiceListRecipesProcedure, Method: "POST", Summary: "List recipes", Category: "recipe"}, {ID: "recipe_create", Path: connect.RecipeServiceCreateRecipeProcedure, Method: "POST", Summary: "Create a recipe draft", Category: "recipe"}, {ID: "recipe_get", Path: connect.RecipeServiceGetRecipeProcedure, Method: "POST", Summary: "Get a recipe", Category: "recipe"}, {ID: "recipe_get_revision", Path: connect.RecipeServiceGetRecipeRevisionProcedure, Method: "POST", Summary: "Get an immutable recipe revision", Category: "recipe"}, {ID: "recipe_update", Path: connect.RecipeServiceUpdateRecipeProcedure, Method: "POST", Summary: "Create a new recipe revision", Category: "recipe"}, {ID: "recipe_set_favorite", Path: connect.RecipeServiceSetRecipeFavoriteProcedure, Method: "POST", Summary: "Set personal recipe favorite", Category: "recipe"}, {ID: "recipe_set_archived", Path: connect.RecipeServiceSetRecipeArchivedProcedure, Method: "POST", Summary: "Archive or restore a recipe", Category: "recipe"}, {ID: "recipe_fork_draft", Path: connect.RecipeServiceForkRecipeDraftProcedure, Method: "POST", Summary: "Adapt a pinned recipe as a draft", Category: "recipe"},
	{ID: "recipe_get_starter", Path: connect.RecipeServiceGetStarterRecipeProcedure, Method: "POST", Summary: "Review a pinned starter recipe", Category: "recipe"},
	{ID: "recipe_save_starter", Path: connect.RecipeServiceSaveStarterRecipeProcedure, Method: "POST", Summary: "Save a starter recipe in a private collection", Category: "recipe"},
}
