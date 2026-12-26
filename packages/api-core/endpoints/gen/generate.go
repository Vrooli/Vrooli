// Package gen renders a scenario's .vrooli/endpoints.json from the
// endpoint descriptors its handler modules export, and enforces that the
// API surface is covered by the scenario's cli/manifest.json.
//
// This is the one shared generator body that replaces the ~285-line
// gen-endpoints/main.go copy that used to live (and drift) in every
// proto-first scenario. Each scenario's api/cmd/gen-endpoints/main.go is
// now a thin wrapper:
//
//	package main
//
//	import (
//		"flag"
//		"fmt"
//		"os"
//
//		gen "github.com/vrooli/api-core/endpoints/gen"
//		"<scenario>/internal/modules"
//	)
//
//	func main() {
//		output := flag.String("output", "../.vrooli/endpoints.json", "path to write endpoints.json")
//		flag.Parse()
//		if err := gen.Generate(modules.AllEndpoints(), "../cli/manifest.json", *output); err != nil {
//			fmt.Fprintf(os.Stderr, "gen-endpoints: %v\n", err)
//			os.Exit(1)
//		}
//	}
//
// CI runs `make endpoints && git diff --exit-code .vrooli/endpoints.json`
// so a regenerated file that differs from what's checked in fails the
// build with an actionable diff. The fix is always: run `make endpoints`
// locally and commit.
package gen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/vrooli/api-core/endpoints"
	"github.com/vrooli/cli-core/cliapp"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const (
	// endpointsSchemaRef is the $schema reference written into every
	// scenario's endpoints.json. It is a documentation pointer (relative to
	// the generated file), uniform across the fleet.
	endpointsSchemaRef = "../../test-genie/schemas/endpoints.schema.json"
	endpointsVersion   = "1.0.0"
)

// manifestOut is the top-level shape written to endpoints.json. There is no
// cli_commands[] or cli_mapping section: those had zero runtime consumers
// and only fed circular self-checks. The CLI surface SSOT is
// cli/manifest.json; this file describes the API surface.
type manifestOut struct {
	Schema    string                         `json:"$schema"`
	Version   string                         `json:"version"`
	Endpoints []endpoints.EndpointDescriptor `json:"endpoints"`
}

// Generate writes outputPath from eps after validating the transport
// contract and CLI coverage contract against the cli manifest at
// manifestPath. It returns an error (and writes nothing) if either
// contract is violated, so drift fails `make endpoints` with an actionable
// message rather than shipping.
func Generate(eps []endpoints.EndpointDescriptor, manifestPath, outputPath string) error {
	if err := ValidateAgainstManifest(eps, manifestPath); err != nil {
		return err
	}

	m := manifestOut{
		Schema:    endpointsSchemaRef,
		Version:   endpointsVersion,
		Endpoints: eps,
	}
	// Disable HTML-safe escaping so '<', '>' and '&' stay readable — endpoint
	// paths, example curls and arg placeholders contain those characters.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return fmt.Errorf("marshal endpoints manifest: %w", err)
	}
	if err := os.WriteFile(outputPath, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", outputPath, err)
	}
	return nil
}

// ValidateAgainstManifest runs the transport contract and CLI coverage
// contract for a set of endpoint descriptors against the scenario's
// cli/manifest.json, WITHOUT writing any file. Generate calls it before
// emitting endpoints.json. Scenarios that must assemble their endpoints.json
// themselves — e.g. ones still carrying un-migrated, hand-authored REST
// sections the modules registry does not yet produce — call it directly to
// enforce the exact same single-sourced contract instead of reimplementing it.
func ValidateAgainstManifest(eps []endpoints.EndpointDescriptor, manifestPath string) error {
	mf, err := loadManifest(manifestPath)
	if err != nil {
		return fmt.Errorf("load cli manifest %s: %w", manifestPath, err)
	}
	if err := validateTransport(eps); err != nil {
		return err
	}
	return validateCLICoverage(eps, mf)
}

// Read the same command paths the CLI publishes, including flat and nested
// groups. Structural validation belongs to CLI Health.
type manifestView struct {
	bindings map[string]string
	omitted  map[string]struct{}
}

func loadManifest(path string) (manifestView, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return manifestView{}, err
	}
	var mf cliapp.Manifest
	if err := json.Unmarshal(data, &mf); err != nil {
		return manifestView{}, fmt.Errorf("parse: %w", err)
	}
	v := manifestView{bindings: make(map[string]string), omitted: make(map[string]struct{})}
	mf.WalkCommands(func(path string, cmd cliapp.ManifestCommand) {
		if err != nil || cmd.Binding.Service == "" || cmd.Binding.Method == "" {
			return
		}
		key := cmd.Binding.Service + "/" + cmd.Binding.Method
		if prior, ok := v.bindings[key]; ok {
			err = fmt.Errorf("duplicate binding %s in cli manifest at %q and %q", key, prior, path)
			return
		}
		v.bindings[key] = path
	})
	if err != nil {
		return manifestView{}, err
	}
	for _, o := range mf.Omitted {
		if o.Service != "" && o.Method != "" {
			v.omitted[o.Service+"/"+o.Method] = struct{}{}
		}
	}
	return v, nil
}

// --- CLI coverage gate ------------------------------------------------------

// validateCLICoverage enforces the API↔CLI coverage gate using
// cli/manifest.json as the single source of truth for the CLI surface:
//
//   - Every manifest binding must have a matching Connect endpoint
//     (catches a binding to a method no handler exposes).
//   - Every Connect endpoint that is NOT bound must be declared in the
//     manifest's omitted[] (server streams, multipart edges with
//     hand-appended commands, etc.). An unbound, un-omitted Connect endpoint
//     is drift: the manifest neither binds nor justifies it.
//
// REST endpoints are handled by validateTransport; their
// CLI form is not a connect-rpc binding the manifest can express.
func validateCLICoverage(eps []endpoints.EndpointDescriptor, mf manifestView) error {
	var violations []string

	endpointKeys := make(map[string]struct{})
	for _, e := range eps {
		service, method, ok := parseProcedureFull(e.Path)
		if !ok {
			continue
		}
		long := service + "/" + method
		short := string(protoreflect.FullName(service).Name()) + "/" + method
		endpointKeys[short] = struct{}{}
		endpointKeys[long] = struct{}{}
		_, skipShort := mf.omitted[short]
		_, skipLong := mf.omitted[long]
		if !skipShort && !skipLong && mf.bindings[short] == "" && mf.bindings[long] == "" {
			violations = append(violations, fmt.Sprintf(
				"endpoint %q (%s) is a Connect procedure with no binding and no omission in cli/manifest.json; "+
					"bind it under groups[] or declare it in omitted[] with a reason",
				e.ID, short))
		}
	}

	// Every binding must have a matching endpoint.
	for key, b := range mf.bindings {
		if _, ok := endpointKeys[key]; !ok {
			violations = append(violations, fmt.Sprintf(
				"cli/manifest.json binds %s to command %q but no API endpoint exposes that method; "+
					"remove the binding or register the endpoint",
				key, b))
		}
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		return fmt.Errorf("API↔CLI coverage validation failed (cli/manifest.json is the source of truth):\n  - %s",
			strings.Join(violations, "\n  - "))
	}
	return nil
}

// A Connect procedure is a qualified protobuf service and one method.
// Imported packages can have their own namespace. Never classify a REST
// path from a prefix alone.
func parseProcedureFull(path string) (service, method string, ok bool) {
	path, ok = strings.CutPrefix(path, "/")
	if !ok {
		return "", "", false
	}
	service, method, ok = strings.Cut(path, "/")
	if !ok || !strings.Contains(service, ".") || !protoreflect.FullName(service).IsValid() || !protoreflect.Name(method).IsValid() {
		return "", "", false
	}
	return service, method, true
}

func validateTransport(eps []endpoints.EndpointDescriptor) error {
	var violations []string
	for _, e := range eps {
		_, _, isConnect := parseProcedureFull(e.Path)
		hasException := e.RESTException != nil
		switch {
		case isConnect && hasException:
			violations = append(violations, fmt.Sprintf(
				"endpoint %q: Path %q is a Connect procedure but has RESTException set; remove RESTException",
				e.ID, e.Path))
		case !isConnect && !hasException:
			violations = append(violations, fmt.Sprintf(
				"endpoint %q: Path %q is not a Connect procedure and has no RESTException; "+
					"either reference a generated *Procedure constant from packages/proto/gen, or tag with "+
					"RESTException{Reason: an allowed transport}",
				e.ID, e.Path))
		case !isConnect && hasException:
			if !validRESTReason(e.RESTException.Reason) {
				violations = append(violations, fmt.Sprintf(
					"endpoint %q: RESTException.Reason %q is not one of the allowed reasons "+
						"(multipart_upload, webhook_receiver, third_party_shape, ops_probe)",
					e.ID, e.RESTException.Reason))
			}
		}
	}
	if len(violations) > 0 {
		return fmt.Errorf("transport validation failed:\n  - %s", strings.Join(violations, "\n  - "))
	}
	return nil
}

func validRESTReason(r endpoints.RESTReason) bool {
	switch r {
	case endpoints.RESTReasonMultipartUpload,
		endpoints.RESTReasonWebhookReceiver,
		endpoints.RESTReasonThirdPartyShape,
		endpoints.RESTReasonOpsProbe,
		endpoints.RESTReasonStreamUpgrade,
		endpoints.RESTReasonBrowserSurface:
		return true
	}
	return false
}
