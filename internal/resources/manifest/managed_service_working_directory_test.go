package manifest

import (
	"testing"

	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

func TestManagedServiceConfigWorkingDirectory(t *testing.T) {
	service := ResourceManagedService{
		WorkingDirectory: "config",
		Config: &resourcedeployment.ServiceConfig{
			Path:    "server.toml",
			Content: "enabled = true",
		},
	}
	if err := validateManagedServiceOptions(&service); err != nil {
		t.Fatalf("config working directory: %v", err)
	}

	service.Artifact.Layout = "dir"
	if err := validateManagedServiceOptions(&service); err == nil {
		t.Fatal("directory artifact would override the working directory")
	}

	service.Artifact.Layout = ""
	service.Config = nil
	if err := validateManagedServiceOptions(&service); err == nil {
		t.Fatal("config working directory requires a materialized config")
	}
}
