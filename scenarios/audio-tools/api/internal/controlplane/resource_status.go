package controlplane

import "strings"

// ResourceStatus is the lifecycle envelope shared by catalog and engine probes.
type ResourceStatus struct {
	Name       string `json:"name"`
	Success    *bool  `json:"success"`
	Installed  bool   `json:"installed"`
	Running    bool   `json:"running"`
	Healthy    bool   `json:"healthy"`
	Status     string `json:"status"`
	StatusCode string `json:"status_code"`
	Resource   struct {
		Serving bool `json:"serving"`
		Raw     struct {
			PID            int    `json:"pid"`
			ArtifactSHA256 string `json:"artifact_sha256"`
			SelectedData   struct {
				Name   string `json:"name"`
				SHA256 string `json:"sha256"`
			} `json:"selected_data"`
			Companions []struct {
				Name  string `json:"name"`
				Alive bool   `json:"alive"`
				Port  int    `json:"port"`
			} `json:"companions"`
		} `json:"raw"`
		ObservedMode string `json:"observed_mode"`
		StatusCode   string `json:"status_code"`
	} `json:"resource"`
}

func (s ResourceStatus) Code() string {
	statusCode := s.StatusCode
	if statusCode == "" {
		statusCode = s.Resource.StatusCode
	}
	// Resource status has existed in both the lifecycle envelope (`status`)
	// and the capability envelope (`status_code`). Treat a healthy lifecycle
	// result as the same positive platform signal when an older control-plane
	// shape omits both status-code fields; do not infer support from presence
	// alone or override an explicit unsupported_platform result.
	if statusCode == "" && (strings.EqualFold(s.Status, "healthy") || strings.EqualFold(s.Status, "ok")) {
		statusCode = "ok"
	}
	return statusCode
}
