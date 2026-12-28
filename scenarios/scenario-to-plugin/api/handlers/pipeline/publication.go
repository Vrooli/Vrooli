package pipeline

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	dist "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/distribution"
)

const publicationPath = "/api/v1/package/{id}/publication"

var packageIDPattern = regexp.MustCompile("^[a-f0-9]{16}$")
var channelPattern = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$")
var digestPattern = regexp.MustCompile("^sha256:[a-f0-9]{64}$")

type publicationTarget struct {
	Scenario   string `json:"scenario"`
	Revision   string `json:"source_revision"`
	Digest     string `json:"digest"`
	Channel    string `json:"channel"`
	Coordinate string `json:"coordinate"`
}

type publicationRequest struct {
	publicationTarget
	ProfileID string `json:"profile_id"`
}

type publication struct {
	publicationTarget
	PackageID string `json:"package_id"`
	Listed    bool   `json:"listed"`
}

func (p publication) annotations() map[string]string {
	return map[string]string{
		"org.opencontainers.image.revision": p.Revision,
		"io.vrooli.scenario":                p.Scenario,
		"io.vrooli.package.id":              p.PackageID,
		"io.vrooli.channel":                 p.Channel,
	}
}

func (p publication) matches(body []byte) (bool, error) {
	var manifest struct {
		SchemaVersion           int
		MediaType, ArtifactType string
		Annotations             map[string]string
		Layers                  []struct {
			MediaType, Digest string
			Size              int64
		}
	}
	if err := json.Unmarshal(body, &manifest); err != nil {
		return false, err
	}
	for k, v := range p.annotations() {
		if manifest.Annotations[k] != v {
			return false, nil
		}
	}
	return manifest.SchemaVersion == 2 &&
		manifest.MediaType == "application/vnd.oci.image.manifest.v1+json" &&
		manifest.ArtifactType == "application/vnd.agent-plugin+tar" && len(manifest.Layers) == 1 &&
		manifest.Layers[0].MediaType == "application/vnd.agent-plugin.layer.v1+tar+gzip" &&
		manifest.Layers[0].Size > 0 &&
		manifest.Layers[0].Digest == p.Digest, nil
}

func (h *handler) publicationREST(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func(code int, msg string) { writeJSON(w, map[string]string{"error": msg}, code) }
	id := mux.Vars(r)["id"]
	if !packageIDPattern.MatchString(id) {
		fail(400, "invalid package ID")
		return
	}
	if h.db == nil {
		fail(503, "publication history unavailable")
		return
	}
	if r.Method == http.MethodPost {
		var target publicationRequest
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		d.DisallowUnknownFields()
		if d.Decode(&target) != nil || d.Decode(new(any)) != io.EOF ||
			!channelPattern.MatchString(target.Channel) || !digestPattern.MatchString(target.Digest) ||
			strings.TrimSpace(target.ProfileID) == "" || target.Scenario == "" || target.Revision == "" || target.Coordinate == "" {
			fail(400, "expected profile_id, scenario, source_revision, digest, channel and coordinate")
			return
		}
		req := connect.NewRequest(&dist.PublishRequest{PackageId: id, SourceRevision: target.Revision, Channel: target.Channel})
		resp, err := h.publish(r.Context(), req, &target)
		if err != nil {
			fail(412, err.Error())
			return
		}
		writeJSON(w, resp.Msg, 200)
		return
	}
	channels := r.URL.Query()["channel"]
	if len(channels) != 1 || !channelPattern.MatchString(channels[0]) {
		fail(400, "one OCI channel is required")
		return
	}
	p := publication{PackageID: id}
	p.Channel = channels[0]
	var savedDigest string
	err := h.db.QueryRowContext(r.Context(), `SELECT p.scenario,p.source_revision,p.digest,pub.digest,pub.coordinate
 FROM plugin_publications pub JOIN plugin_packages p ON p.id=pub.package_id
 WHERE pub.package_id=? AND pub.channel=? AND pub.withdrawn=0`, id, p.Channel).Scan(&p.Scenario, &p.Revision, &p.Digest, &savedDigest, &p.Coordinate)
	if errors.Is(err, sql.ErrNoRows) {
		fail(404, "publication not found")
		return
	}
	if err != nil {
		fail(500, "publication lookup failed")
		return
	}
	registry, err := newOCIRegistry(os.Getenv("PLUGIN_REGISTRY"))
	if err != nil {
		fail(503, "registry unavailable")
		return
	}
	// Never fetch a URL supplied by a caller or stored in publication history.
	if p.Coordinate != registry.coordinate(p.Channel) || savedDigest != p.Digest || !digestPattern.MatchString(p.Digest) || p.Revision == "" || p.Scenario == "" {
		fail(409, "publication no longer matches package or configured registry")
		return
	}
	body, err := registry.getManifest(r.Context(), p.Channel)
	if err == nil {
		p.Listed, err = p.matches(body)
	}
	if err != nil && !errors.Is(err, errManifestMissing) {
		fail(502, "registry observation unavailable")
		return
	}
	writeJSON(w, p, 200)
}
