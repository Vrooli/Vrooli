package drafts

import (
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	draftsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/drafts/drafts_v1connect"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/drafts"
	"vrooli-mail/internal/forwarddraft"
	"vrooli-mail/internal/mailbox"
	"vrooli-mail/internal/module"
	"vrooli-mail/internal/replydraft"
)

func Module(db *database.RoutedDB) module.Module {
	return ModuleWithBindingResolver(db, nil)
}

// ModuleWithBindingResolver requires an active Hub binding for account drafts.
func ModuleWithBindingResolver(db *database.RoutedDB, resolver accounts.BindingResolver) module.Module {
	return ModuleWithAttachmentStore(db, resolver, nil)
}

func ModuleWithAttachmentStore(db *database.RoutedDB, resolver accounts.BindingResolver, attachments *drafts.AttachmentStore, providers ...mailbox.AttachmentReader) module.Module {
	grants := accounts.BindingAwareGrants{Local: accounts.NewSQLGrantReader(db), DB: db, Bindings: resolver}
	return ModuleWithPolicy(db, resolver, attachments, grants, providers...)
}

func ModuleWithPolicy(db *database.RoutedDB, resolver accounts.BindingResolver, attachments *drafts.AttachmentStore, grants accounts.BindingAwareGrants, providers ...mailbox.AttachmentReader) module.Module {
	service := drafts.Service{Repository: drafts.NewSQLRepository(db), Grants: grants, AttachmentStorage: attachments}
	if attachments != nil {
		service.Attachments = attachments
	}
	reads := mailbox.ReadService{DB: db, Grants: grants, Now: time.Now}
	accountReader := accounts.NewSQLRepository(db)
	replies := &replydraft.Service{Messages: reads, Accounts: accountReader, Drafts: service}
	var provider mailbox.AttachmentReader
	if len(providers) > 0 {
		provider = providers[0]
	}
	forwards := &forwarddraft.Service{Messages: reads, Accounts: accountReader, Attachments: mailbox.AttachmentService{Messages: reads, Accounts: accountReader, Provider: provider}, Drafts: service}
	implementation := Handler{Service: service, Replies: replies, Forwards: forwards}
	path, handler := draftsconnect.NewDraftsServiceHandler(implementation)
	_, upload := draftsconnect.NewDraftsServiceHandler(implementation, connect.WithReadMaxBytes(90<<20))
	slots := make(chan struct{}, 2)
	bounded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "attachment uploads are busy", http.StatusServiceUnavailable)
			return
		}
		controller := http.NewResponseController(w)
		_ = controller.SetReadDeadline(time.Now().Add(10 * time.Minute))
		_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Minute))
		upload.ServeHTTP(w, r)
	})
	return module.Module{Name: "drafts", Mount: func(r *mux.Router) {
		r.Handle(draftsconnect.DraftsServiceUploadAttachmentProcedure, bounded).Methods(http.MethodPost)
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
	}, Endpoints: Endpoints}
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "drafts_create_forward", Path: draftsconnect.DraftsServiceCreateForwardDraftProcedure, Method: "POST", Summary: "Prepare a forward draft", Description: "Copies supported captured text and attachments into an unsent draft.", Category: "drafts"},
	{ID: "drafts_create_reply", Path: draftsconnect.DraftsServiceCreateReplyDraftProcedure, Method: "POST", Summary: "Prepare a reply draft", Description: "Creates an unsent draft from an authorized captured message; sender headers are untrusted.", Category: "drafts"},
	{ID: "drafts_describe_attachments", Path: draftsconnect.DraftsServiceDescribeAttachmentsProcedure, Method: "POST", Summary: "Describe outgoing draft attachments", Description: "Reads account-scoped attachment metadata for a draft preview.", Category: "drafts"},
	{ID: "drafts_upload_attachment", Path: draftsconnect.DraftsServiceUploadAttachmentProcedure, Method: "POST", Summary: "Store an outgoing draft attachment", Description: "Stores account-scoped immutable bytes for a draft; does not send email.", Category: "drafts"},
	{ID: "drafts_list", Path: draftsconnect.DraftsServiceListDraftsProcedure, Method: "POST", Summary: "List local drafts", Description: "Lists drafts within the caller's authorized account scope.", Category: "drafts"},
	{ID: "drafts_create", Path: draftsconnect.DraftsServiceCreateDraftProcedure, Method: "POST", Summary: "Create a local draft", Description: "Creates an authorized local compose buffer.", Category: "drafts"},
	{ID: "drafts_get", Path: draftsconnect.DraftsServiceGetDraftProcedure, Method: "POST", Summary: "Get a local draft", Description: "Reads a draft within the caller's authorized scope.", Category: "drafts"},
	{ID: "drafts_save", Path: draftsconnect.DraftsServiceSaveDraftProcedure, Method: "POST", Summary: "Save a local draft", Description: "Saves edits when the expected revision is current.", Category: "drafts"},
	{ID: "drafts_assign", Path: draftsconnect.DraftsServiceAssignDraftProcedure, Method: "POST", Summary: "Assign a draft account", Description: "Assigns an unassigned buffer to an authorized account.", Category: "drafts"},
	{ID: "drafts_discard", Path: draftsconnect.DraftsServiceSetDiscardedProcedure, Method: "POST", Summary: "Discard or restore a draft", Description: "Changes local recoverable discard state.", Category: "drafts"},
}
