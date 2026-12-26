package componenttests

import (
	"net/http"
	domain "react-component-library/internal/componenttests"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/browsercapture"
)

func mountReportArtifacts(r *mux.Router, db sqlExecutor, archive browsercapture.Client) {
	r.HandleFunc(domain.ReportArtifactPrefix+"{report:[a-zA-Z0-9_-]+}/{resource:.+}", func(w http.ResponseWriter, req *http.Request) {
		if req.URL.RawQuery != "" || req.URL.RawPath != "" {
			http.NotFound(w, req)
			return
		}
		var saved bool
		err := db.QueryRowContext(req.Context(), `SELECT EXISTS (
   SELECT 1 FROM component_test_reports AS r, json_each(r.results_json,'$.artifacts') AS a
   WHERE r.id=? AND json_extract(a.value,'$.Reference')=?
  )`, mux.Vars(req)["report"], req.URL.Path).Scan(&saved)
		if err != nil {
			http.Error(w, "Could not read the report", http.StatusInternalServerError)
			return
		}
		if !saved {
			http.NotFound(w, req)
			return
		}
		data, png, err := archive.Published(req.Context(), mux.Vars(req)["resource"])
		if err != nil {
			http.Error(w, "Evidence file unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if png {
			w.Header().Set("Content-Type", "image/png")
		} else {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", "attachment")
		}
		w.Write(data)
	}).Methods(http.MethodGet)
}
