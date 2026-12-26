package listing

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"context"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/listing"
	"deployment-manager/shared"

	"github.com/gorilla/mux"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

type ContactReader interface {
	LatestContacts(context.Context, string) ([]ramp.WalkContacts, error)
}

type Handler struct {
	artwork func(string) listing.Artwork
	walks   ContactReader
	s       *listing.Service
	permit  listing.Permit
}

func New(s *listing.Service) *Handler { return &Handler{s: s, artwork: listing.ScenarioArtwork} }

func (h *Handler) WithArtwork(source func(string) listing.Artwork) *Handler {
	h.artwork = source
	return h
}

func (h *Handler) WithWalks(w ContactReader) *Handler { h.walks = w; return h }

func (h *Handler) WithPermissions(permit listing.Permit) *Handler { h.permit = permit; return h }

func (h *Handler) RegisterRoutes(router *mux.Router) {
	router.HandleFunc("/api/v1/shops/listing", h.handle).Methods("GET", "PUT")
}

func (h *Handler) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	if r.Method == http.MethodGet {
		h.read(w, r)
		return
	}
	h.edit(w, r)
}

func (h *Handler) read(w http.ResponseWriter, r *http.Request) {
	d, err := h.s.Get(r.Context(), r.URL.Query().Get("app"))
	if err == nil && r.URL.Query().Get("view") == "editor" {
		capture, e := h.s.LastCapture(r.Context(), d.App)
		if e != nil {
			shared.JSONError(w, "Could not read the last picture set.", 500)
			return
		}
		var contacts []ramp.WalkContacts
		if h.walks != nil {
			contacts, e = h.walks.LatestContacts(r.Context(), d.App)
		}
		shared.JSONOK(w, map[string]any{"listing": d, "artwork": h.artwork(d.App), "capture": capture, "contacts": contacts, "contacts_error": e != nil})
		return
	}
	if err == nil && r.URL.Query().Get("view") == "pages" {
		var fragment map[string]any
		fragment, err = listing.PublicPages(d)
		if err == nil {
			shared.JSONOK(w, fragment)
			return
		}
	}

	respond(w, d, err)
}

func (h *Handler) edit(w http.ResponseWriter, r *http.Request) {
	if authz.RequireWrite(r.Context()) != nil {
		shared.JSONError(w, "Permission to edit listings is required.", 403)
		return
	}
	var input ramp.Listing
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 12<<20))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		shared.JSONError(w, "Expected one listing under 12 MiB.", 400)
		return
	}

	var d *ramp.Listing
	var err error
	if authz.RequireReleaseDecision(r.Context()) == nil {
		d, err = h.s.Save(r.Context(), input)
	} else {
		d, err = h.s.SaveDelegated(r.Context(), input, h.permit)
	}
	respond(w, d, err)
}

func respond(w http.ResponseWriter, d *ramp.Listing, err error) {
	switch {
	case errors.Is(err, listing.ErrRulesUnavailable):
		shared.JSONError(w, err.Error(), http.StatusServiceUnavailable)
	case errors.Is(err, listing.ErrHumanAnswers), errors.Is(err, listing.ErrAsk):
		shared.JSONError(w, err.Error(), http.StatusForbidden)
	case errors.Is(err, listing.ErrConflict):
		shared.JSONError(w, err.Error(), 409)
	case errors.Is(err, listing.ErrInvalid):
		shared.JSONError(w, err.Error(), 400)
	case err != nil:
		shared.JSONError(w, "Could not access this listing.", 500)
	default:
		shared.JSONOK(w, d)
	}
}
