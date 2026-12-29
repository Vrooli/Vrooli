package hostreq

import "testing"

func TestEmbeddedCatalogListsToolsAndSafeguards(t *testing.T) {
	tools, err := EmbeddedTools()
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) == 0 {
		t.Fatal("no embedded tools")
	}
	foundFFmpeg := false
	for _, tool := range tools {
		if tool.Name == "ffmpeg" {
			foundFFmpeg = true
		}
	}
	if !foundFFmpeg {
		t.Fatal("embedded tools missing ffmpeg")
	}
	safeguards, err := EmbeddedSafeguards()
	if err != nil {
		t.Fatal(err)
	}
	if len(safeguards) == 0 {
		t.Fatal("no embedded safeguards")
	}
	foundKernel := false
	foundRisk := false
	for _, safeguard := range safeguards {
		if safeguard.Name == "kernel_config" {
			foundKernel = true
		}
		if safeguard.Risk != "" {
			foundRisk = true
		}
	}
	if !foundKernel || !foundRisk {
		t.Fatalf("embedded safeguards kernel=%v risk=%v", foundKernel, foundRisk)
	}
}
