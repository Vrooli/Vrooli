package office

import (
	"deployment-manager/internal/authz"
	"deployment-manager/internal/office"
	"deployment-manager/shared"
	"encoding/json"
	"errors"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"io"
	"net/http"
)

func Register(r *mux.Router, s *office.Service) {
	r.HandleFunc("/api/v1/office", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx := r.Context()
		if authz.RequireRead(ctx) != nil {
			shared.JSONError(w, "Office read permission is required.", 403)
			return
		}
		if r.Method == "PUT" {
			if authz.RequireReleaseDecision(ctx) != nil {
				shared.JSONError(w, "Only the operator can change Office.", 403)
				return
			}
			var e office.Edit
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
			dec.DisallowUnknownFields()
			if dec.Decode(&e) != nil || dec.Decode(new(any)) != io.EOF {
				shared.JSONError(w, "Expected one Office edit.", 400)
				return
			}
			p, _ := identity.PrincipalFromContext(ctx)
			err := s.Save(ctx, p.Subject, e)
			switch {
			case errors.Is(err, office.ErrInvalid):
				shared.JSONError(w, err.Error(), 400)
				return
			case errors.Is(err, office.ErrConflict):
				shared.JSONError(w, err.Error(), 409)
				return
			case err != nil:
				shared.JSONError(w, "Could not save Office.", 503)
				return
			}
		}
		v, err := s.View(ctx)
		if err != nil {
			shared.JSONError(w, "Could not read Office.", 503)
			return
		}
		p, _ := identity.PrincipalFromContext(ctx)
		for i, e := range v.Diary {
			v.Diary[i].Mine = e.Source == "office" && p.Subject != "" && p.Subject == e.Actor
		}
		shared.JSONOK(w, v)
	}).Methods("GET", "PUT")
}
