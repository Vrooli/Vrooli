package profile

import (
	connect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/profile/profile_v1connect"
	"nutrition-planner/internal/module"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "profile_get", Path: connect.ProfileServiceGetProfileProcedure, Method: "POST", Summary: "Get profile", Category: "profile"},
	{ID: "profile_save_draft", Path: connect.ProfileServiceSaveProfileDraftProcedure, Method: "POST", Summary: "Save onboarding draft", Category: "profile"},
	{ID: "profile_preview", Path: connect.ProfileServicePreviewProfileProcedure, Method: "POST", Summary: "Preview profile rule fit before saving", Category: "profile"},
	{ID: "profile_apply", Path: connect.ProfileServiceApplyProfileProcedure, Method: "POST", Summary: "Apply profile rules", Category: "profile"},
	{ID: "profile_set_temporary_priorities", Path: connect.ProfileServiceSetTemporaryPrioritiesProcedure, Method: "POST", Summary: "Set or clear temporary planning priorities", Category: "profile"},
}
