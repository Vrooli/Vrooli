// Package storepackage handles signing identity setup, package evidence and manual dashboard reports.
package storepackage

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"deployment-manager/internal/authz"
	"deployment-manager/internal/office"
	"deployment-manager/internal/storepackage"
	"deployment-manager/shared"
	"github.com/gorilla/mux"
)

type Handler struct {
	store  storepackage.Store
	linux  linuxSigning
	apple  appleHost
	office *office.Service
}

func New(db shared.RoutedDBTX) *Handler {
	return &Handler{store: storepackage.Store{DB: db}}
}

func (h *Handler) WithOffice(service *office.Service) *Handler {
	h.office = service
	return h
}

func (h *Handler) RegisterRoutes(router *mux.Router) {
	router.HandleFunc("/api/v1/shops/ios/export", h.iosExport).Methods("GET", "POST")
	router.HandleFunc("/api/v1/shops/signer", h.signer).Methods("GET", "PUT")
	router.HandleFunc("/api/v1/shops/submissions", h.submissions).Methods("GET", "POST")
	router.HandleFunc("/api/v1/shops/{shop}/packages", h.handle).Methods("GET", "POST")
}

func (h *Handler) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	app, shop, version := r.URL.Query().Get("app"), mux.Vars(r)["shop"], r.URL.Query().Get("version")
	var report *storepackage.Receipt
	var err error
	if r.Method == http.MethodPost {
		if authz.RequireWrite(r.Context()) != nil {
			shared.JSONError(w, "Deployment permission is required.", 403)
			return
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		dec.DisallowUnknownFields()
		if dec.Decode(&report) != nil || report == nil || dec.Decode(new(any)) != io.EOF {
			shared.JSONError(w, "Send one local package report.", 400)
			return
		}
		err = h.store.Import(r.Context(), app, shop, version, *report)
	} else {
		if authz.RequireRead(r.Context()) != nil {
			shared.JSONError(w, "Deployment read permission is required.", 403)
			return
		}
		report, err = h.store.Latest(r.Context(), app, shop, version)
	}
	respond(w, report, err)
}

func respond(w http.ResponseWriter, report *storepackage.Receipt, err error) {
	switch {
	case errors.Is(err, storepackage.ErrInvalid):
		shared.JSONError(w, "Check the app, shop, version and local package report.", 400)
	case errors.Is(err, storepackage.ErrConflict):
		shared.JSONError(w, err.Error(), 409)
	case err != nil:
		shared.JSONError(w, "Package history is unavailable.", 503)
	case report == nil:
		shared.JSONOK(w, map[string]string{"status": "unverified"})
	default:
		shared.JSONOK(w, report)
	}
}
