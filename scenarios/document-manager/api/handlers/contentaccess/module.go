package contentaccess

import (
	"net/http"

	"connectrpc.com/connect"
	"document-manager/internal/module"
	"github.com/gorilla/mux"
	contentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/contentaccess/contentaccess_v1connect"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "content_delegate_read", Path: contentconnect.ContentAccessServiceDelegateReadProcedure, Method: "POST", Summary: "Delegate original access to an agent run", Category: "content-access"},
	{ID: "content_revoke_read", Path: contentconnect.ContentAccessServiceRevokeReadProcedure, Method: "POST", Summary: "Revoke delegated original access", Category: "content-access"},
	{ID: "content_ingest_owned", Path: contentconnect.ContentAccessServiceIngestOwnedProcedure, Method: "POST", Summary: "Ingest owner-provided original content", Category: "content-access"},
	{ID: "content_read_original", Path: contentconnect.ContentAccessServiceReadOriginalProcedure, Method: "POST", Summary: "Read an authorized original document", Category: "content-access"},
}

func Module(h Handler) module.Module {
	path, handler := contentconnect.NewContentAccessServiceHandler(h, connect.WithReadMaxBytes(90<<20), connect.WithSendMaxBytes(90<<20))
	return module.Module{Name: "contentaccess", Mount: func(r *mux.Router) { r.PathPrefix(path).Handler(http.Handler(handler)) }, Endpoints: Endpoints}
}
