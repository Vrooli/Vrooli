package library

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
)

type transferRequest struct {
	req                 *http.Request
	w                   http.ResponseWriter
	repo                *SQLRepository
	owner, library, run string
}

type transferAction func(context.Context, transferRequest) (any, error)

func (h *HTTPHandler) registerTransfers(mux *http.ServeMux, library string) {
	bind := func(method, path string, status int, action transferAction) {
		capability := WriteCapability
		if method == http.MethodGet {
			capability = ReadCapability
		}
		mux.HandleFunc(method+" "+library+path, func(w http.ResponseWriter, r *http.Request) {
			owner, ok := h.owner(w, r, capability)
			if !ok {
				return
			}
			value, err := action(r.Context(), transferRequest{r, w, h.repository, owner, r.PathValue("library"), r.PathValue("id")})
			if err != nil {
				writeLibraryError(w, err)
				return
			}
			if status == http.StatusNoContent {
				w.WriteHeader(status)
				return
			}
			writeJSON(w, status, value)
		})
	}
	const imports = "/data-import-runs"
	const run = imports + "/{id}"
	bind("POST", imports, 201, func(ctx context.Context, q transferRequest) (any, error) {
		var input PhotoDataImportRunCreateRequest
		if !q.decode(1<<20, &input) {
			return nil, ErrInvalid
		}
		return q.repo.CreatePhotoDataImportRun(ctx, q.owner, q.library, input)
	})
	bind("GET", imports, 200, func(ctx context.Context, q transferRequest) (any, error) {
		limit, cursor := q.page()
		runs, next, err := q.repo.ListPhotoDataImportRuns(ctx, q.owner, q.library, limit, cursor)
		return map[string]any{"runs": runs, "next_cursor": next}, err
	})
	get := func(ctx context.Context, q transferRequest) (any, error) {
		run, err := q.repo.GetPhotoDataImportRun(ctx, q.owner, q.library, q.run)
		return map[string]any{"run": run}, err
	}
	bind("GET", run, 200, get)
	bind("POST", run+"/cancel", 200, func(ctx context.Context, q transferRequest) (any, error) {
		if err := q.repo.CancelPhotoDataImportRun(ctx, q.owner, q.library, q.run); err != nil {
			return nil, err
		}
		return get(ctx, q)
	})
	bind("POST", run+"/resume", 200, func(ctx context.Context, q transferRequest) (any, error) {
		return q.repo.ResumePhotoDataImportRun(ctx, q.owner, q.library, q.run)
	})
	bind("POST", run+"/finish", 204, func(ctx context.Context, q transferRequest) (any, error) {
		var input ImportRunLeaseRequest
		if !q.decode(4<<10, &input) {
			return nil, ErrInvalid
		}
		return nil, q.repo.FinishPhotoDataImportRun(ctx, q.owner, q.library, q.run, input.LeaseToken)
	})
	bind("POST", run+"/assets", 200, func(ctx context.Context, q transferRequest) (any, error) {
		var input PhotoDataImportAssetManifestBatch
		if !q.decode(1<<20, &input) {
			return nil, ErrInvalid
		}
		items, err := q.repo.RegisterPhotoDataImportAssets(ctx, q.owner, q.library, q.run, input)
		return map[string]any{"items": items}, err
	})
	bind("POST", run+"/assets/{sequence}/link", 200, func(ctx context.Context, q transferRequest) (any, error) {
		var input PhotoDataImportAssetLinkRequest
		seq, err := strconv.Atoi(q.req.PathValue("sequence"))
		if err != nil || !q.decode(4<<10, &input) {
			return nil, ErrInvalid
		}
		item, err := q.repo.LinkExistingPhotoDataImportAsset(ctx, q.owner, q.library, q.run, seq, input)
		return map[string]any{"item": item}, err
	})
	bind("POST", run+"/records", 200, func(ctx context.Context, q transferRequest) (any, error) {
		var input PhotoDataImportRecordBatch
		if !q.decode(4<<20, &input) {
			return nil, ErrInvalid
		}
		results, err := q.repo.ApplyPhotoDataImportRecords(ctx, q.owner, q.library, q.run, input)
		return map[string]any{"results": results}, err
	})
	bind("GET", run+"/assets", 200, checkpoints(h.repository.ListPhotoDataImportAssets))
	bind("GET", run+"/records", 200, checkpoints(h.repository.ListPhotoDataImportRecords))
	h.registerExports(mux, library, bind)
}

func (q transferRequest) decode(limit int64, dest any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(q.w, q.req.Body, limit))
	decoder.DisallowUnknownFields()
	return decoder.Decode(dest) == nil && decoder.Decode(new(any)) == io.EOF
}

func (q transferRequest) page() (int, string) {
	query := q.req.URL.Query()
	limit := 50
	if raw := query.Get("limit"); raw != "" {
		limit, _ = strconv.Atoi(raw)
	}
	return limit, query.Get("cursor")
}

func checkpoints[T any](fetch func(context.Context, string, string, string, int, int) ([]T, error)) transferAction {
	return func(ctx context.Context, q transferRequest) (any, error) {
		query := q.req.URL.Query()
		limit := maxPageSize
		if raw := query.Get("limit"); raw != "" {
			limit, _ = strconv.Atoi(raw)
		}
		if limit < 1 || limit > maxPageSize {
			return nil, ErrInvalid
		}
		after, err := strconv.Atoi(query.Get("after_sequence"))
		if err != nil && query.Get("after_sequence") != "" || after < 0 {
			return nil, ErrInvalidCursor
		}
		items, err := fetch(ctx, q.owner, q.library, q.run, limit, after)
		return map[string]any{"items": items}, err
	}
}
