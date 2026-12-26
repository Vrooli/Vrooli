package library

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/vrooli/cli-core/cliapp"
)

func (h *handlers) facePolicy(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/face-policy", nil)
}

func (h *handlers) facePolicySet(ctx cliapp.RunContext) error {
	enabled, err := strconv.ParseBool(ctx.Flag("enabled"))
	if err != nil {
		return fmt.Errorf("--enabled must be true or false")
	}
	return h.request(ctx, http.MethodPut,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/face-policy",
		map[string]bool{"face_detection_enabled": enabled})
}

func (h *handlers) faceDetect(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPost, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+
		"/assets/"+url.PathEscape(ctx.Positional("asset-id"))+"/faces", nil)
}

func (h *handlers) faces(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+
		"/assets/"+url.PathEscape(ctx.Positional("asset-id"))+"/faces", nil)
}

func (h *handlers) faceAssign(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPut, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+
		"/assets/"+url.PathEscape(ctx.Positional("asset-id"))+"/faces/"+url.PathEscape(ctx.Positional("face-id"))+"/subject",
		map[string]string{"subject_id": ctx.Positional("subject-id")})
}

func (h *handlers) faceUnassign(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodDelete, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+
		"/assets/"+url.PathEscape(ctx.Positional("asset-id"))+"/faces/"+url.PathEscape(ctx.Positional("face-id"))+"/subject", nil)
}

func (h *handlers) petPolicy(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/pet-policy", nil)
}

func (h *handlers) petPolicySet(ctx cliapp.RunContext) error {
	enabled, err := strconv.ParseBool(ctx.Flag("enabled"))
	if err != nil {
		return fmt.Errorf("--enabled must be true or false")
	}
	return h.request(ctx, http.MethodPut,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/pet-policy",
		map[string]bool{"pet_detection_enabled": enabled})
}

func (h *handlers) petDetect(ctx cliapp.RunContext) error {
	basePath := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/pets"
	client, baseURL := cliapp.NewConnectHTTPClientWithTimeout(h.core, 0)
	submitted, err := runLibraryJob(context.Background(), client, baseURL, basePath, ctx.Flag("operation-id"), true)
	if err != nil {
		return err
	}
	return h.request(ctx, http.MethodPost, basePath, map[string]any{
		"revision": submitted.Revision, "model_id": submitted.ModelID, "source_job_id": submitted.JobID,
	})
}

func (h *handlers) pets(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+
		"/assets/"+url.PathEscape(ctx.Positional("asset-id"))+"/pets", nil)
}

func (h *handlers) petAssign(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPut, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+
		"/assets/"+url.PathEscape(ctx.Positional("asset-id"))+"/pets/"+url.PathEscape(ctx.Positional("detection-id"))+"/subject",
		map[string]string{"subject_id": ctx.Positional("subject-id")})
}

func (h *handlers) petUnassign(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodDelete, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+
		"/assets/"+url.PathEscape(ctx.Positional("asset-id"))+"/pets/"+url.PathEscape(ctx.Positional("detection-id"))+"/subject", nil)
}
