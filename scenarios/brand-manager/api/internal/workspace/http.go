package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"brand-manager/internal/assets"
	"brand-manager/internal/generation"
)

func Register(mux *http.ServeMux, db *sql.DB) error {
	root, err := Root()
	if err != nil {
		return err
	}
	s := &store{root: root, db: db}
	if err = s.migrate(); err != nil {
		return err
	}
	// A library can also arrive via offline recovery. Keep the editor usable
	// for repairs if an external asset volume is incomplete.
	if err = assets.RebasePaths(db, s.assetRoot()); err != nil {
		log.Printf("Library assets could not be rebased: %v", err)
	}
	s.routes(mux, generation.NewOllamaProvider(""))
	return nil
}

type endpoint func(http.ResponseWriter, *http.Request) error

func (s *store) routes(mux *http.ServeMux, model reviewer) {
	mount := func(method, path string, h endpoint) {
		registerEndpoint(mux, method, path, h)
	}
	mount("GET", "", s.get)
	mount("GET", "/drawing", s.drawing)
	mount("GET", "/brands/{id}", func(w http.ResponseWriter, r *http.Request) error {
		b, err := read(filepath.Join(s.root, "brands", r.PathValue("id"), "brand.json"))
		if err != nil {
			return recordError(err)
		}
		if b["archived"] == true {
			return errRecordNotFound
		}
		setRevision(w, b)
		return json.NewEncoder(w).Encode(b)
	})
	mount("PUT", "/brands/{id}", s.put)
	mount("POST", "/brands/{id}/review", s.review(model))
	mount("PUT", "/settings", s.put)
	mount("DELETE", "/brands/{id}", s.archive)
	mount("GET", "/assets/{id}", s.asset)
	mount("GET", "/brands/{id}/versions/{n}", func(w http.ResponseWriter, r *http.Request) error {
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil || n <= 0 {
			return invalidDocument("Request a positive version number.")
		}
		data, err := approved(s.root, r.PathValue("id"), n)
		if err != nil {
			return recordError(err)
		}
		_, err = w.Write(data)
		return err
	})
}

func (s *store) get(w http.ResponseWriter, r *http.Request) error {
	result, err := s.library()
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(result)
}

func (s *store) put(w http.ResponseWriter, r *http.Request) error {
	b, err := decodeDocument(w, r)
	if err != nil {
		return err
	}
	guard := preconditions(r.Header)
	id := r.PathValue("id")
	if id == "" {
		err = s.putSettings(b, guard)
	} else {
		err = s.putBrand(id, b, guard)
	}
	if err != nil {
		return err
	}
	setRevision(w, b)
	return json.NewEncoder(w).Encode(doc{"saved": true})
}

func (s *store) review(model reviewer) endpoint {
	return func(w http.ResponseWriter, r *http.Request) error {
		b, err := decodeDocument(w, r)
		if err != nil {
			return err
		}
		if err = validateBrand(r.PathValue("id"), b); err != nil {
			return err
		}
		if number(b["ver"]) < 1 {
			return invalidDocument("Review a proposed approval with a positive version number.")
		}
		ctx, cancel := context.WithTimeout(r.Context(), reviewTimeout)
		defer cancel()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(reviewTimeout + 5*time.Second))
		report, err := s.reviewProposal(ctx, model, b)
		if err != nil {
			return err
		}
		return json.NewEncoder(w).Encode(report)
	}
}

func (s *store) archive(w http.ResponseWriter, r *http.Request) error {
	b, err := s.archiveBrand(r.PathValue("id"), preconditions(r.Header), time.Now())
	if err != nil {
		return err
	}
	setRevision(w, b)
	return json.NewEncoder(w).Encode(doc{"archived": true})
}

func (s *store) asset(w http.ResponseWriter, r *http.Request) error {
	file, mime, err := s.openAsset(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errRecordNotFound
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", mime)
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
	return nil
}

func registerEndpoint(mux *http.ServeMux, method, path string, h endpoint) {
	mux.HandleFunc(method+" /api/v1/workspace"+path, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(path, "{id}") && !validID.MatchString(r.PathValue("id")) {
			writeFailure(w, errInvalidID)
			return
		}
		if r.Header.Get("X-Vrooli-Test-Mode") == "1" {
			writeFailure(w, errRoutedTest)
			return
		}
		if err := h(w, r); err != nil && r.Context().Err() == nil {
			log.Printf("workspace %s %s: %v", method, path, err)
			writeFailure(w, err)
		}
	})
}
