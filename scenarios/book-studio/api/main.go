package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
)

type reviewWorker func(context.Context, io.Reader, ...string) ([]byte, error)

// review.py reserves this exit status for publisher artifact binding failures.
const publisherPacketBindingExitCode = 3

var editionID = regexp.MustCompile(`^[0-9a-f]{64}$`)

var noteID = regexp.MustCompile(`^[0-9a-f]{32}$`)

var findingID = regexp.MustCompile(`^[0-9a-f]{32}$`)

var qualityFilter = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

const revisionBuildBudget = 100 * time.Second

const retainedRebuildBudget = 10 * time.Minute

const maxFixedPDFIntakeBytes = 80 << 20

var revisionVersion = regexp.MustCompile(`^[0-9]{1,12}\.[0-9]{1,12}\.[0-9]{1,12}$`)

const localActor = "local"

func noStore(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

type rendererConfig struct {
	Directory string `json:"directory"`
	EPUBCheck string `json:"epubcheck_jar"`
	Python    string `json:"python"`
}

func rendererFromEnv() rendererConfig {
	return rendererConfig{
		Directory: os.Getenv("BOOK_STUDIO_RENDERER_DIR"),
		EPUBCheck: os.Getenv("BOOK_STUDIO_EPUBCHECK_JAR"),
		Python:    os.Getenv("BOOK_STUDIO_RENDERER_PYTHON"),
	}
}

type proofSupport struct {
	worker reviewWorker
	dir    string
}

type qualitySupport struct {
	worker reviewWorker
	// dir is the quality ledger root; attachment content is served only from dir/attachments.
	dir string
}

var proofAssetPath = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(?:/[A-Za-z0-9][A-Za-z0-9._-]*)*$`)

func proofAssetHandler(dir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, asset := r.PathValue("proof"), r.PathValue("asset")
		if !editionID.MatchString(id) || !proofAssetPath.MatchString(asset) ||
			strings.Contains(asset, "..") || strings.HasPrefix(asset, "/") {
			http.NotFound(w, r)
			return
		}
		base := filepath.Join(dir, id, "assets")
		target := filepath.Join(base, filepath.FromSlash(asset))
		rel, err := filepath.Rel(base, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			http.NotFound(w, r)
			return
		}
		info, err := os.Lstat(target)
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		file, err := os.Open(target)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		contentType := mime.TypeByExtension(filepath.Ext(target))
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", "inline; filename="+filepath.Base(target))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, filepath.Base(target), info.ModTime(), file)
	}
}

func (renderer rendererConfig) ready() bool {
	info, err := os.Stat(renderer.Directory)
	if err != nil || !info.IsDir() {
		return false
	}
	for _, path := range []string{renderer.EPUBCheck, filepath.Join(renderer.Directory, "import_edition.py"),
		filepath.Join(renderer.Directory, "page_map.py"), filepath.Join(renderer.Directory, "pdf_page_map.py")} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

func reviewHandler(worker reviewWorker, renderer rendererConfig, proofSupports ...proofSupport) http.Handler {
	return reviewHandlerWithQuality(worker, renderer, nil, nil, proofSupports...)
}

func reviewHandlerWithQuality(worker reviewWorker, renderer rendererConfig, quality *qualitySupport, portfolio *portfolioSupport, proofSupports ...proofSupport) http.Handler {
	mux := http.NewServeMux()
	registerPortfolioRoutes(mux, portfolio)
	registerQualityAttachmentRoutes(mux, quality)
	var proofs *proofSupport
	if len(proofSupports) > 0 {
		proofs = &proofSupports[0]
	}
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("GET /api/revision-renderer", noStore(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"available": renderer.ready()})
	}))
	mux.HandleFunc("GET /api/editions", noStore(func(w http.ResponseWriter, r *http.Request) {
		data, err := worker(r.Context(), nil, "editions")
		if err != nil || !json.Valid(data) {
			http.Error(w, "Edition catalog unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	mux.HandleFunc("GET /api/proofs", noStore(func(w http.ResponseWriter, r *http.Request) {
		if proofs == nil {
			http.Error(w, "Proof library unavailable", http.StatusServiceUnavailable)
			return
		}
		data, err := proofs.worker(r.Context(), nil, "list")
		if err != nil || !json.Valid(data) {
			http.Error(w, "Proof library unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	mux.HandleFunc("GET /api/proofs/{proof}", noStore(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("proof")
		if !editionID.MatchString(id) || proofs == nil {
			http.NotFound(w, r)
			return
		}
		data, err := proofs.worker(r.Context(), nil, "show", id)
		if err != nil || !json.Valid(data) {
			http.Error(w, "Proof unavailable", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	mux.HandleFunc("GET /api/proofs/{proof}/asset/{asset...}", noStore(func(w http.ResponseWriter, r *http.Request) {
		if proofs == nil {
			http.NotFound(w, r)
			return
		}
		proofAssetHandler(proofs.dir)(w, r)
	}))
	qualityRoute := func(w http.ResponseWriter, r *http.Request, failureStatus int, args ...string) {
		if quality == nil {
			http.Error(w, "Quality ledger unavailable", http.StatusServiceUnavailable)
			return
		}
		data, err := quality.worker(r.Context(), nil, args...)
		if err != nil || !json.Valid(data) {
			http.Error(w, "Quality ledger unavailable", failureStatus)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}
	mux.HandleFunc("GET /api/quality/resources", noStore(func(w http.ResponseWriter, r *http.Request) {
		args := []string{"resources"}
		if proofs != nil && proofs.dir != "" {
			args = append(args, "--proofs", proofs.dir)
		}
		qualityRoute(w, r, http.StatusInternalServerError, args...)
	}))
	mux.HandleFunc("GET /api/quality/requests", noStore(func(w http.ResponseWriter, r *http.Request) {
		qualityRoute(w, r, http.StatusInternalServerError, "requests")
	}))
	mux.HandleFunc("POST /api/quality/requests", noStore(func(w http.ResponseWriter, r *http.Request) {
		if quality == nil {
			http.Error(w, "Quality ledger unavailable", http.StatusServiceUnavailable)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil || !json.Valid(body) {
			http.Error(w, "Expected JSON request", http.StatusBadRequest)
			return
		}
		args := []string{"commission"}
		if r.URL.Query().Get("save") == "true" {
			args = append(args, "--save")
		}
		data, err := quality.worker(r.Context(), bytes.NewReader(body), args...)
		if err != nil || !json.Valid(data) {
			writeQualityFailure(w, err, http.StatusUnprocessableEntity, "Could not compose request")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	mux.HandleFunc("GET /api/quality/config", noStore(func(w http.ResponseWriter, r *http.Request) {
		qualityRoute(w, r, http.StatusInternalServerError, "config")
	}))
	mux.HandleFunc("GET /api/quality/snapshots", noStore(func(w http.ResponseWriter, r *http.Request) {
		qualityRoute(w, r, http.StatusInternalServerError, "snapshots")
	}))
	mux.HandleFunc("GET /api/quality/snapshots/{edition}", noStore(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("edition")
		if !editionID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		qualityRoute(w, r, http.StatusNotFound, "snapshot", id)
	}))
	mux.HandleFunc("GET /api/quality/check/{edition}", noStore(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("edition")
		if !editionID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		qualityRoute(w, r, http.StatusNotFound, "check", id)
	}))
	mux.HandleFunc("GET /api/quality/causes", noStore(func(w http.ResponseWriter, r *http.Request) {
		qualityRoute(w, r, http.StatusInternalServerError, "causes")
	}))
	mux.HandleFunc("GET /api/quality/verify/{finding}", noStore(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("finding")
		if !findingID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		qualityRoute(w, r, http.StatusNotFound, "verify", id)
	}))
	mux.HandleFunc("GET /api/quality/compare/{from}/{to}", noStore(func(w http.ResponseWriter, r *http.Request) {
		from, to := r.PathValue("from"), r.PathValue("to")
		if !editionID.MatchString(from) || !editionID.MatchString(to) {
			http.NotFound(w, r)
			return
		}
		qualityRoute(w, r, http.StatusNotFound, "compare", from, to)
	}))
	mux.HandleFunc("GET /api/quality/findings", noStore(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		args := []string{"findings"}
		for _, field := range []string{"edition", "facet", "status", "severity", "kind"} {
			value := strings.TrimSpace(query.Get(field))
			if value == "" {
				continue
			}
			valid := qualityFilter.MatchString(value)
			if field == "edition" {
				valid = editionID.MatchString(value)
			}
			if !valid {
				http.Error(w, "Invalid quality filter", http.StatusBadRequest)
				return
			}
			args = append(args, "--"+field, value)
		}
		qualityRoute(w, r, http.StatusInternalServerError, args...)
	}))
	mux.HandleFunc("POST /api/quality/findings", func(w http.ResponseWriter, r *http.Request) {
		if quality == nil {
			http.Error(w, "Quality ledger unavailable", http.StatusServiceUnavailable)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<10))
		var probe struct {
			EditionID string `json:"edition_id"`
		}
		if err != nil || !json.Valid(body) || json.Unmarshal(body, &probe) != nil || !editionID.MatchString(probe.EditionID) {
			http.Error(w, "Expected a JSON finding with a valid edition_id", http.StatusBadRequest)
			return
		}
		actor := requestActor(r)
		data, err := quality.worker(r.Context(), bytes.NewReader(body), "create", "--actor", actor)
		log.Printf("book-studio.quality.finding.create source=%q actor=%q edition=%s success=%t",
			localActor, actor, probe.EditionID, err == nil && json.Valid(data))
		if err != nil || !json.Valid(data) {
			writeQualityFailure(w, err, http.StatusUnprocessableEntity, "Could not create finding")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /api/quality/findings/{finding}", noStore(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("finding")
		if !findingID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		qualityRoute(w, r, http.StatusNotFound, "finding", id)
	}))
	mux.HandleFunc("PATCH /api/quality/findings/{finding}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("finding")
		if !findingID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		if quality == nil {
			http.Error(w, "Quality ledger unavailable", http.StatusServiceUnavailable)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<10))
		var object map[string]json.RawMessage
		if err != nil || json.Unmarshal(body, &object) != nil || object == nil {
			http.Error(w, "Expected a JSON finding patch", http.StatusBadRequest)
			return
		}
		actor := requestActor(r)
		data, err := quality.worker(r.Context(), bytes.NewReader(body), "update", id, "--actor", actor)
		log.Printf("book-studio.quality.finding.update source=%q actor=%q finding=%s success=%t",
			localActor, actor, id, err == nil && json.Valid(data))
		if err != nil || !json.Valid(data) {
			writeQualityFailure(w, err, http.StatusUnprocessableEntity, "Could not update finding")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /api/quality/findings/{finding}/propagation", noStore(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("finding")
		if !findingID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		qualityRoute(w, r, http.StatusNotFound, "propagation", id)
	}))
	mux.HandleFunc("GET /api/quality/flags", noStore(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		args := []string{"flags"}
		for _, field := range []string{"status", "edition", "finding"} {
			value := strings.TrimSpace(query.Get(field))
			if value == "" {
				continue
			}
			valid := qualityFilter.MatchString(value)
			if field == "edition" || field == "finding" {
				valid = findingID.MatchString(value) || editionID.MatchString(value)
			}
			if !valid {
				http.Error(w, "Invalid flag filter", http.StatusBadRequest)
				return
			}
			args = append(args, "--"+field, value)
		}
		qualityRoute(w, r, http.StatusInternalServerError, args...)
	}))
	mux.HandleFunc("PATCH /api/quality/flags/{flag}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("flag")
		if !findingID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		if quality == nil {
			http.Error(w, "Quality ledger unavailable", http.StatusServiceUnavailable)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
		var object map[string]json.RawMessage
		if err != nil || json.Unmarshal(body, &object) != nil || object == nil {
			http.Error(w, "Expected a JSON flag patch", http.StatusBadRequest)
			return
		}
		data, err := quality.worker(r.Context(), bytes.NewReader(body), "flag-update", id, "--actor", localActor)
		log.Printf("book-studio.quality.flag.update source=%q actor=%q flag=%s success=%t",
			localActor, localActor, id, err == nil && json.Valid(data))
		if err != nil || !json.Valid(data) {
			writeQualityFailure(w, err, http.StatusUnprocessableEntity, "Could not update flag")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /api/quality/prompt", noStore(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		args := []string{"prompt"}
		for _, field := range []string{"posture", "template", "book_type", "ambition"} {
			value := strings.TrimSpace(query.Get(field))
			if value == "" {
				continue
			}
			if field != "ambition" && !qualityFilter.MatchString(value) {
				http.Error(w, "Invalid prompt argument", http.StatusBadRequest)
				return
			}
			args = append(args, "--"+field, value)
		}
		if edition := strings.TrimSpace(query.Get("edition")); edition != "" {
			if !editionID.MatchString(edition) {
				http.Error(w, "Invalid prompt edition", http.StatusBadRequest)
				return
			}
			args = append(args, "--edition", edition)
		}
		for _, raw := range strings.Split(query.Get("skills"), ",") {
			skill := strings.TrimSpace(raw)
			if skill == "" {
				continue
			}
			if !qualityFilter.MatchString(skill) {
				http.Error(w, "Invalid prompt skill", http.StatusBadRequest)
				return
			}
			args = append(args, "--skills", skill)
		}
		for _, raw := range strings.Split(query.Get("deviations"), ",") {
			note := strings.TrimSpace(raw)
			if note != "" {
				args = append(args, "--deviations", note)
			}
		}
		qualityRoute(w, r, http.StatusInternalServerError, args...)
	}))
	mux.HandleFunc("GET /api/quality/trust", noStore(func(w http.ResponseWriter, r *http.Request) {
		qualityRoute(w, r, http.StatusInternalServerError, "trust")
	}))
	mux.HandleFunc("PUT /api/quality/credits/{edition}", noStore(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("edition")
		if !editionID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		if quality == nil {
			http.Error(w, "Quality ledger unavailable", http.StatusServiceUnavailable)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil || !json.Valid(body) {
			http.Error(w, "Expected JSON credits", http.StatusBadRequest)
			return
		}
		data, err := quality.worker(r.Context(), bytes.NewReader(body), "credits", id, "--actor", requestActor(r))
		if err != nil || !json.Valid(data) {
			writeQualityFailure(w, err, http.StatusUnprocessableEntity, "Could not record PDF credits")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	mux.HandleFunc("POST /api/quality/sync", func(w http.ResponseWriter, r *http.Request) {
		if quality == nil {
			http.Error(w, "Quality ledger unavailable", http.StatusServiceUnavailable)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
		if err != nil || len(bytes.TrimSpace(body)) != 0 || r.URL.RawQuery != "" {
			http.Error(w, "Quality sync does not accept caller-supplied options", http.StatusBadRequest)
			return
		}
		data, err := quality.worker(r.Context(), nil, "sync")
		log.Printf("book-studio.quality.sync source=%q actor=%q success=%t", localActor, localActor, err == nil && json.Valid(data))
		if err != nil || !json.Valid(data) {
			http.Error(w, "Could not sync production snapshots", http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("POST /api/quality/import-verdicts", func(w http.ResponseWriter, r *http.Request) {
		if quality == nil {
			http.Error(w, "Quality ledger unavailable", http.StatusServiceUnavailable)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
		if err != nil || len(bytes.TrimSpace(body)) != 0 || r.URL.RawQuery != "" {
			http.Error(w, "Verdict import does not accept caller-supplied options", http.StatusBadRequest)
			return
		}
		data, err := quality.worker(r.Context(), nil, "import-verdicts", "--actor", localActor)
		log.Printf("book-studio.quality.import_verdicts source=%q actor=%q success=%t", localActor, localActor, err == nil && json.Valid(data))
		if err != nil || !json.Valid(data) {
			http.Error(w, "Could not import review verdicts", http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("POST /api/editions/intake-pdf", func(w http.ResponseWriter, r *http.Request) {
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		var request struct {
			SHA256 string `json:"pdf_sha256"`
			PDF    string `json:"pdf_base64"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 110<<20))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&request) != nil || !editionID.MatchString(request.SHA256) || request.PDF == "" ||
			decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "Expected one PDF payload and SHA-256", http.StatusBadRequest)
			return
		}
		pdf, err := base64.StdEncoding.DecodeString(request.PDF)
		if err != nil || len(pdf) > maxFixedPDFIntakeBytes {
			http.Error(w, "Invalid or oversized PDF payload", http.StatusBadRequest)
			return
		}
		if actual := fmt.Sprintf("%x", sha256.Sum256(pdf)); actual != request.SHA256 {
			http.Error(w, "PDF SHA-256 does not match payload", http.StatusBadRequest)
			return
		}
		data, err := worker(r.Context(), bytes.NewReader(pdf), "intake-pdf", request.SHA256)
		log.Printf("book-studio.editions.intake_pdf source=%q actor=%q pdf_sha256=%s success=%t", localActor, localActor, request.SHA256, err == nil && json.Valid(data))
		if err != nil || !json.Valid(data) {
			http.Error(w, "Could not validate and retain PDF edition", http.StatusUnprocessableEntity)
			return
		}
		// The portfolio reads the snapshot index. Make the retained edition
		// discoverable even when the importer does not supply a credit sheet.
		if quality != nil {
			var receipt struct {
				ID string `json:"edition_id"`
			}
			if json.Unmarshal(data, &receipt) != nil || !editionID.MatchString(receipt.ID) {
				http.Error(w, "Invalid PDF intake receipt", http.StatusInternalServerError)
				return
			}
			if _, err := quality.worker(r.Context(), nil, "snapshot", receipt.ID); err != nil {
				http.Error(w, "PDF retained but indexing failed. Retry intake or run quality sync.", http.StatusInternalServerError)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /api/editions/{edition}/preview.jpg", previewHandler(worker))
	mux.HandleFunc("GET /api/editions/{edition}/proof/{format}", noStore(func(w http.ResponseWriter, r *http.Request) {
		id, format := r.PathValue("edition"), r.PathValue("format")
		if !editionID.MatchString(id) || (format != "pdf" && format != "epub" && format != "publisher-epub" && format != "publisher-listing" && format != "publisher-packet" && format != "reader-sample" && format != "whole-book" && format != "interactive") {
			http.NotFound(w, r)
			return
		}
		folder, err := storage.CreateTempDir(os.TempDir(), "book-studio-proof-")
		if err != nil {
			http.Error(w, "Proof unavailable", http.StatusInternalServerError)
			return
		}
		defer storage.RemoveTree(folder)
		filename := id + "." + format
		switch format {
		case "publisher-epub":
			filename = id + "-publisher.epub"
		case "publisher-listing":
			filename = id + "-listing.md"
		case "publisher-packet":
			filename = id + "-publisher-packet.zip"
		case "reader-sample":
			filename = id + "-reader-sample.pdf"
		case "whole-book":
			filename = id + "-whole-book.pdf"
		}
		destination := filepath.Join(folder, filename)
		if _, err := worker(r.Context(), nil, "download", id, format, destination); err != nil {
			var exitError *exec.ExitError
			if errors.As(err, &exitError) && exitError.ExitCode() == publisherPacketBindingExitCode {
				switch format {
				case "publisher-packet":
					http.Error(w, "Publisher packet has an incomplete or mismatched cover or reader sample receipt", http.StatusConflict)
					return
				case "reader-sample":
					http.Error(w, "Reader sample has an incomplete or mismatched receipt", http.StatusConflict)
					return
				}
			}
			http.Error(w, "Verified proof unavailable", http.StatusNotFound)
			return
		}
		proof, err := os.Open(destination)
		if err != nil {
			http.Error(w, "Proof unavailable", http.StatusInternalServerError)
			return
		}
		defer proof.Close()
		contentType := "application/epub+zip"
		switch format {
		case "interactive":
			contentType = "text/html; charset=utf-8"
			w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; base-uri 'none'; form-action 'none'")
			w.Header().Set("Referrer-Policy", "no-referrer")
		case "pdf", "reader-sample", "whole-book":
			contentType = "application/pdf"
		case "publisher-listing":
			contentType = "text/markdown; charset=utf-8"
		case "publisher-packet":
			contentType = "application/zip"
		}
		w.Header().Set("Content-Type", contentType)
		disposition := "attachment"
		if format == "interactive" || (format == "pdf" || format == "whole-book") && r.URL.Query().Get("view") == "inline" {
			disposition = "inline"
		}
		w.Header().Set("Content-Disposition", disposition+"; filename="+filename)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, filename, time.Time{}, proof)
	}))
	mux.HandleFunc("GET /api/editions/{edition}/anchors", noStore(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("edition")
		if !editionID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		data, err := worker(r.Context(), nil, "anchors", id)
		if err != nil || !json.Valid(data) {
			http.Error(w, "Review anchors unavailable", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	mux.HandleFunc("GET /api/editions/{edition}/revision-pages", noStore(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("edition")
		if !editionID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		data, err := worker(r.Context(), nil, "revision-pages", id)
		if err != nil || !json.Valid(data) {
			http.Error(w, "Revision comparison unavailable", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	mux.HandleFunc("GET /api/editions/{edition}/notes", noStore(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("edition")
		if !editionID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		data, err := worker(r.Context(), nil, "list", id)
		if err != nil || !json.Valid(data) {
			http.Error(w, "Review history unavailable", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	mux.HandleFunc("POST /api/preflight", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			EditionID string `json:"edition_id"`
			PDFSHA256 string `json:"pdf_sha256"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&request) != nil || (request.EditionID == "") == (request.PDFSHA256 == "") || decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "Expected one edition_id or pdf_sha256", http.StatusBadRequest)
			return
		}
		id := request.EditionID
		if id == "" {
			if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(request.PDFSHA256) {
				http.Error(w, "Invalid PDF SHA-256", http.StatusBadRequest)
				return
			}
			data, err := worker(r.Context(), nil, "resolve-pdf", request.PDFSHA256)
			var resolved struct {
				EditionID string `json:"edition_id"`
			}
			if err != nil || json.Unmarshal(data, &resolved) != nil || !editionID.MatchString(resolved.EditionID) {
				http.Error(w, "PDF does not identify one retained edition", http.StatusUnprocessableEntity)
				return
			}
			id = resolved.EditionID
		}
		if !editionID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		data, err := worker(r.Context(), nil, "preflight", id)
		log.Printf("book-studio.preflight.run source=%q actor=%q edition=%s success=%t", localActor, localActor, id, err == nil && json.Valid(data))
		if err != nil || !json.Valid(data) {
			http.Error(w, "Preflight could not inspect the retained edition", http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("POST /api/editions/{edition}/notes", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("edition")
		if !editionID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		var note struct {
			Page    int    `json:"page"`
			BlockID string `json:"block_id"`
			Text    string `json:"text"`
		}
		reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		reader.DisallowUnknownFields()
		if err := reader.Decode(&note); err != nil || note.Page < 1 ||
			strings.TrimSpace(note.Text) == "" || utf8.RuneCountInString(note.Text) > 2000 {
			http.Error(w, "Invalid note", http.StatusBadRequest)
			return
		}
		if err := reader.Decode(new(any)); !errors.Is(err, io.EOF) {
			http.Error(w, "Expected one note", http.StatusBadRequest)
			return
		}
		args := []string{"add", id, "--page", strconv.Itoa(note.Page), "--stdin"}
		if note.BlockID != "" {
			args = append(args, "--block-id="+note.BlockID)
		}
		data, err := worker(r.Context(), strings.NewReader(note.Text), args...)
		log.Printf("book-studio.notes.add source=%q actor=%q edition=%s success=%t", localActor, localActor, id, err == nil && json.Valid(data))
		if err != nil || !json.Valid(data) {
			http.Error(w, "Could not save note for this edition and anchor", http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(data)
	})
	mux.HandleFunc("POST /api/editions/{edition}/promote", noStore(func(w http.ResponseWriter, r *http.Request) {
		candidate := r.PathValue("edition")
		if !editionID.MatchString(candidate) {
			http.NotFound(w, r)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		var body struct {
			Base string `json:"base_edition_id"`
		}
		reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		reader.DisallowUnknownFields()
		if err := reader.Decode(&body); err != nil || !editionID.MatchString(body.Base) || body.Base == candidate {
			http.Error(w, "Expected a distinct base edition", http.StatusBadRequest)
			return
		}
		if err := reader.Decode(new(any)); !errors.Is(err, io.EOF) {
			http.Error(w, "Expected one promotion", http.StatusBadRequest)
			return
		}
		data, err := worker(r.Context(), nil, "promote", body.Base, candidate)
		var result struct {
			Selected string `json:"selected_edition_id"`
		}
		success := err == nil && json.Unmarshal(data, &result) == nil && result.Selected == candidate
		log.Printf("book-studio.editions.promote source=%q actor=%q base=%s candidate=%s success=%t",
			localActor, localActor, body.Base, candidate, success)
		if !success {
			http.Error(w, "Could not promote this revision against the supplied base", http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	draftHandler := func(build bool) http.HandlerFunc {
		return noStore(func(w http.ResponseWriter, r *http.Request) {
			id, note := r.PathValue("edition"), r.PathValue("note")
			if !editionID.MatchString(id) || !noteID.MatchString(note) {
				http.NotFound(w, r)
				return
			}
			media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || media != "application/json" {
				http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
				return
			}
			var body struct {
				Replacement string `json:"replacement"`
				Version     string `json:"version"`
			}
			reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
			reader.DisallowUnknownFields()
			if err := reader.Decode(&body); err != nil || strings.TrimSpace(body.Replacement) == "" ||
				utf8.RuneCountInString(body.Replacement) > 4000 {
				http.Error(w, "Expected replacement text of 1–4000 characters", http.StatusBadRequest)
				return
			}
			if err := reader.Decode(new(any)); !errors.Is(err, io.EOF) {
				http.Error(w, "Expected one draft", http.StatusBadRequest)
				return
			}
			args := []string{"draft", id, note}
			if build {
				if !revisionVersion.MatchString(body.Version) {
					http.Error(w, "Expected a three-part revision version", http.StatusBadRequest)
					return
				}
				if !renderer.ready() {
					http.Error(w, "Revision renderer unavailable", http.StatusServiceUnavailable)
					return
				}
				args = append(args, "--build-version", body.Version)
			} else if body.Version != "" {
				http.Error(w, "Version is only accepted for proof builds", http.StatusBadRequest)
				return
			}
			data, err := worker(r.Context(), strings.NewReader(body.Replacement), args...)
			if err != nil || !json.Valid(data) {
				http.Error(w, "Could not draft replacement for this note", http.StatusUnprocessableEntity)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if build {
				w.WriteHeader(http.StatusCreated)
			} else {
				w.Header().Set("Content-Disposition", "attachment; filename=chapter-draft.json")
			}
			_, _ = w.Write(data)
		})
	}
	mux.HandleFunc("POST /api/editions/{edition}/notes/{note}/draft", draftHandler(false))
	buildHandler, err := server.WithOperationBudget(draftHandler(true), revisionBuildBudget)
	if err != nil {
		panic(err)
	}
	mux.Handle("POST /api/editions/{edition}/notes/{note}/build", buildHandler)
	rebuildHandler, err := server.WithOperationBudget(retainedRebuildHandler(worker), retainedRebuildBudget)
	if err != nil {
		panic(err)
	}
	mux.Handle("POST /api/editions/{edition}/rebuild", rebuildHandler)
	return mux
}

func retainedRebuildHandler(worker reviewWorker) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("edition")
		if !editionID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
		if err != nil || len(bytes.TrimSpace(body)) != 0 || r.URL.RawQuery != "" {
			http.Error(w, "Rebuild requests do not accept caller-supplied paths or options", http.StatusBadRequest)
			return
		}
		data, err := worker(r.Context(), nil, "rebuild-retained", id)
		var receipt struct {
			EditionID string `json:"edition_id"`
			SHA256    string `json:"sha256"`
		}
		if err != nil || json.Unmarshal(data, &receipt) != nil ||
			receipt.EditionID != id || !editionID.MatchString(receipt.SHA256) {
			log.Printf("book-studio.editions.rebuild source=%q actor=%q edition=%s success=false",
				localActor, localActor, id)
			http.Error(w, "Retained edition rebuild unavailable", http.StatusUnprocessableEntity)
			return
		}
		log.Printf("book-studio.editions.rebuild source=%q actor=%q edition=%s success=true",
			localActor, localActor, id)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(receipt)
	}
}

func main() {
	if preflight.Run(preflight.Config{ScenarioName: "book-studio"}) {
		return
	}
	namespace, err := storage.ScenarioNamespace("book-studio")
	if err != nil {
		log.Fatal(err)
	}
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		log.Fatal(err)
	}
	paths, err := resolver.Resolve(storage.Options{ScenarioID: namespace})
	if err != nil {
		log.Fatal(err)
	}
	store := filepath.Join(paths.DataDir, "editions")
	proofsDir := filepath.Join(paths.CacheDir, "proofs")
	qualityDir := filepath.Join(paths.DataDir, "quality")
	portfolioDir := filepath.Join(paths.DataDir, "portfolio")
	renderer := rendererFromEnv()
	if renderer == (rendererConfig{}) {
		raw, err := os.ReadFile(filepath.Join(paths.DataDir, "renderer.json"))
		if err == nil {
			if err := json.Unmarshal(raw, &renderer); err != nil {
				log.Printf("Book Studio renderer configuration is invalid: %v", err)
				renderer = rendererConfig{}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			log.Printf("Book Studio renderer configuration unavailable: %v", err)
		}
	}
	log.Printf("Book Studio revision renderer available=%t", renderer.ready())
	portfolioWorker := pythonPortfolioWorker(portfolioDir, store, qualityDir, proofsDir, renderer)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := server.Run(server.Config{Handler: withReviewSchedule(ctx, paths.DataDir, portfolioWorker, reviewHandlerWithQuality(
		pythonReviewWorker(store, renderer), renderer,
		&qualitySupport{worker: pythonQualityWorker(qualityDir, store, renderer), dir: qualityDir},
		&portfolioSupport{worker: portfolioWorker},
		proofSupport{worker: pythonProofWorker(proofsDir, renderer), dir: proofsDir},
	))}); err != nil {
		log.Fatal(err)
	}
}

func pythonQualityWorker(qualityDir, store string, renderer rendererConfig) reviewWorker {
	return func(ctx context.Context, input io.Reader, args ...string) ([]byte, error) {
		timeout := 20 * time.Second
		executable := "uv"
		base := []string{"run", "--no-project", "python", "-m", "book_studio.quality",
			"--quality-dir", qualityDir, "--store-dir", store}
		if renderer.Python != "" {
			executable = renderer.Python
			base = []string{"-m", "book_studio.quality", "--quality-dir", qualityDir, "--store-dir", store}
		}
		if len(args) > 0 && (args[0] == "sync" || args[0] == "attach") {
			timeout = 2 * time.Minute
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		command := exec.CommandContext(ctx, executable, append(base, args...)...)
		command.Stdin = input
		command.Env = append(os.Environ(), "PYTHONPATH=src")
		data, err := command.Output()
		if err != nil {
			return data, qualityWorkerFailure(err)
		}
		return data, nil
	}
}

func pythonProofWorker(proofsDir string, renderer rendererConfig) reviewWorker {
	return func(ctx context.Context, input io.Reader, args ...string) ([]byte, error) {
		timeout := 15 * time.Second
		executable := "uv"
		base := []string{"run", "--no-project", "python", "-m", "book_studio.proofs", "--proofs-dir", proofsDir}
		if renderer.Python != "" {
			executable = renderer.Python
			base = []string{"-m", "book_studio.proofs", "--proofs-dir", proofsDir}
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		command := exec.CommandContext(ctx, executable, append(base, args...)...)
		command.Stdin = input
		command.Env = append(os.Environ(), "PYTHONPATH=src")
		return command.Output()
	}
}

func pythonReviewWorker(store string, renderer rendererConfig) reviewWorker {
	return func(ctx context.Context, input io.Reader, args ...string) ([]byte, error) {
		timeout := 15 * time.Second
		executable := "uv"
		base := []string{"run", "--no-project", "python", "-m", "book_studio.review", "--store-dir", store}
		if len(args) == 2 && (args[0] == "preflight" || args[0] == "resolve-pdf") {
			executable = renderer.Python
			if executable == "" {
				executable = "python3"
			}
			base = []string{"-m", "book_studio.review", "--store-dir", store}
		}
		if len(args) == 4 && args[0] == "download" && args[2] == "whole-book" {
			// Whole-book proof derivation uses pypdf from the configured renderer Python.
			timeout = 30 * time.Second
			executable = renderer.Python
			if executable == "" {
				executable = "python3"
			}
			base = []string{"-m", "book_studio.review", "--store-dir", store}
		}
		if len(args) == 2 && args[0] == "intake-pdf" {
			timeout = 2 * time.Minute
			executable = renderer.Python
			if executable == "" {
				executable = "python3"
			}
			base = []string{"-m", "book_studio.intake_pdf", "--store-dir", store, "--sha256", args[1]}
			args = nil
		}
		if len(args) == 2 && args[0] == "rebuild-retained" && editionID.MatchString(args[1]) {
			timeout = retainedRebuildBudget
			executable = renderer.Python
			if executable == "" {
				executable = "python3"
			}
			base = []string{"-m", "book_studio.retained_rebuild", "--store-dir", store}
			args = args[1:]
		}
		if len(args) == 5 && args[0] == "draft" && args[3] == "--build-version" {
			timeout = revisionBuildBudget
			executable = renderer.Python
			if executable == "" {
				executable = "python3"
			}
			base = []string{"-m", "book_studio.review", "--store-dir", store}
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		command := exec.CommandContext(ctx, executable, append(base, args...)...)
		command.Stdin = input
		command.Env = append(os.Environ(), "PYTHONPATH=src",
			"BOOK_STUDIO_RENDERER_DIR="+renderer.Directory,
			"BOOK_STUDIO_EPUBCHECK_JAR="+renderer.EPUBCheck)
		return command.Output()
	}
}
