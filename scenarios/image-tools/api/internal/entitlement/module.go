package entitlement

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	client "github.com/vrooli/vrooli/packages/entitlementclient-go"
	"image-tools/internal/access"
	"image-tools/internal/httpx"
	"image-tools/internal/module"
)

const path = "/api/v1/license"

var Endpoints = []module.EndpointDescriptor{
	{ID: "license_offer", Path: path + "/offer", Method: "POST", Category: "license", Summary: "Check the household price", Description: "Read the public shop catalog on request without sharing photos or license details.", RESTException: module.BrowserRESTException("The desktop owner explicitly asks the packaged shop for a current offer.")},
	{ID: "license_status", Path: path, Method: "GET", Category: "license", Summary: "Read desktop license status", Description: "Report eligibility on this release without exposing the receipt.", RESTException: module.BrowserRESTException("Desktop Settings reads local eligibility for the packaged release.")},
	{ID: "license_import", Path: path, Method: "POST", Category: "license", Summary: "Import a signed household license", Description: "Check the shop's signed file offline and keep it in private application state.", RESTException: module.BrowserRESTException("Desktop Settings imports the signed file from the owner's computer.")},
}

func Module(s *Store) module.Module {
	return module.Module{Name: "license", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		r.HandleFunc(path+"/offer", s.offer).Methods("POST")
		r.HandleFunc(path, s.serve).Methods("GET", "POST")
	}}
}

type status struct {
	Enabled    bool   `json:"enabled"`
	ShopOrigin string `json:"shop_origin,omitempty"`
	Status     string `json:"status,omitempty"`
	Batch      bool   `json:"batch"`
	Updates    string `json:"updates_through,omitempty"`
}

func owner(ctx context.Context) bool {
	return access.Caller(ctx).Kind == "owner" && !access.Shared(ctx) && !access.Guest(ctx) && !database.IsTestMode(ctx)
}

// Local Vrooli installations have no store and retain their normal features.
func (s *Store) AllowsBatch(ctx context.Context) bool {
	if s == nil {
		return true
	}
	if !owner(ctx) {
		return false
	}
	l, err := s.Load()
	return err == nil && l.Allows(Batch)
}

func (s *Store) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/json")
	if s == nil && r.Method == http.MethodGet {
		_ = json.NewEncoder(w).Encode(status{Batch: true})
		return
	}
	if s == nil || !owner(r.Context()) {
		httpx.WriteError(w, 403, httpx.CodeForbidden, "Only the owner of a desktop edition can manage this file.")
		return
	}
	if r.Method == http.MethodPost {
		kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		var request struct {
			Token string `json:"token"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, (64<<10)+256))
		dec.DisallowUnknownFields()
		if kind != "application/json" || dec.Decode(&request) != nil || dec.Decode(new(any)) != io.EOF || len(request.Token) > 64<<10 {
			httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "Choose an Image Tools license file.")
			return
		}
		if _, err := s.Import(request.Token); err != nil {
			switch {
			case errors.Is(err, ErrRefunded):
				httpx.WriteError(w, 409, httpx.CodeInvalidRequest, "This purchase was refunded.")
			case errors.Is(err, errNotCovered):
				httpx.WriteError(w, 409, httpx.CodeConflict, "This file does not cover batch editing here. Your current license is still active.")
			case errors.Is(err, errFile):
				httpx.WriteError(w, 422, httpx.CodeInvalidRequest, "Could not verify this file. Choose the license from your purchase.")
			default:
				httpx.WriteError(w, 503, httpx.CodeUnavailable, "Could not save the license. Check available space and try again.")
			}
			return
		}
	}
	result := status{Enabled: true, Status: "free", ShopOrigin: s.shopOrigin}
	l, err := s.Load()
	switch {
	case errors.Is(err, client.ErrLeaseUnavailable):
	case err != nil:
		result.Status = "unavailable"
	default:
		result.Status = l.Status
		result.Batch = l.Allows(Batch)
		result.Updates = l.UpdatesThrough.Format(time.RFC3339)
		if l.Status == "active" && !l.eligible {
			result.Status = "newer_release"
		} else if l.Status == "active" && !result.Batch {
			result.Status = "not_included"
		}
	}
	_ = json.NewEncoder(w).Encode(result)
}
