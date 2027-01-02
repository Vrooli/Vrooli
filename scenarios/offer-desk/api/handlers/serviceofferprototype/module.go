package serviceofferprototype

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"strconv"

	"offer-desk/internal/module"
	"offer-desk/internal/serviceoffer"

	"github.com/gorilla/mux"
)

const previewPath = "/api/v1/proposal-preview/service-offer"

type previewResponse struct {
	Offer    serviceoffer.Record   `json:"offer"`
	Surfaces serviceoffer.Surfaces `json:"surfaces"`
	Sample   string                `json:"sample"`
}

func Module() module.Module {
	return module.Module{
		Name: "service-offer-prototype",
		Mount: func(r *mux.Router) {
			r.HandleFunc(previewPath, servePreview(false)).Methods(http.MethodGet)
			r.HandleFunc(previewPath+"/sample", servePreview(true)).Methods(http.MethodGet)
		},
		Endpoints: Endpoints,
	}
}

func servePreview(sampleOnly bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		query, queryErr := url.ParseQuery(r.URL.RawQuery)
		id, version := "company-market-scan", 1
		if r.URL.RawQuery != "" {
			id = query.Get("offer_id")
			version, _ = strconv.Atoi(query.Get("offer_version"))
			if queryErr != nil || query.Get("offer_version") != strconv.Itoa(version) || len(query) != 2 || len(query["offer_id"]) != 1 || len(query["offer_version"]) != 1 || id == "" || version < 1 {
				http.Error(w, "select one offer_id and offer_version", http.StatusBadRequest)
				return
			}
		}
		if modes := r.Header.Values("X-Vrooli-Service-Quote"); len(modes) > 0 {
			if len(modes) != 1 || modes[0] != "production" || id != "website-verification" || version != 1 || sampleOnly {
				http.NotFound(w, r)
				return
			}
			record, err := serviceoffer.ReviewedVerification(os.Getenv("OFFER_DESK_VERIFICATION_REVIEW"))
			if err != nil {
				http.Error(w, "offer release unavailable", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"offer": record})
			return
		}
		record, files, err := serviceoffer.Staged(id, version)
		if errors.Is(err, fs.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "staged offer unavailable", http.StatusServiceUnavailable)
			return
		}
		surfaces, err := serviceoffer.Project(record, files)
		if err != nil {
			http.Error(w, "staged offer failed validation", http.StatusServiceUnavailable)
			return
		}
		sample, err := fs.ReadFile(files, record.Sample.Path)
		if err != nil {
			http.Error(w, "staged sample unavailable", http.StatusServiceUnavailable)
			return
		}
		if sampleOnly {
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			_, _ = w.Write(sample)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(previewResponse{Offer: record, Surfaces: surfaces, Sample: string(sample)})
	}
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "service_offer_prototype", Path: previewPath, Method: http.MethodGet, Summary: "Preview a single staged service offer and its derived purchase/discovery door contracts", Category: "proposal", RESTException: proposalPreviewRESTException},
	{ID: "service_offer_sample", Path: previewPath + "/sample", Method: http.MethodGet, Summary: "Read the public-data sample attached to the proposed service offer", Category: "proposal", RESTException: proposalPreviewRESTException},
}

var proposalPreviewRESTException = &module.RESTException{
	Reason: module.RESTReasonOpsProbe,
	Note:   "Read-only, local operator preview for a proposed Offer Desk extension; it does not create an order, publish content, or authorize an external effect.",
}
