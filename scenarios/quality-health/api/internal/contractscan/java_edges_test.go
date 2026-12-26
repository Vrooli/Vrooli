package contractscan

import (
	"strings"
	"testing"
)

func TestJavaCatalogNavigationRecordsDynamicScenarioBoundary(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/MainActivity.java", `package com.vrooli.portal.tv;
class MainActivity {
  void openApplication(String identity) {
    JSONObject request = new JSONObject();
    request.put("scenario", identity);
    request.put("useGateway", true);
    String address = new URI(connection.origin + "/").resolve(connection.rpc("ResolveApplication", request).getString("url")).toString();
    openWeb(helpUrl, false);
    openWeb(address, false);
  }
}`)
	edges, err := ExtractJavaBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 {
		t.Fatalf("Java edges = %+v, want one dynamic navigation edge", edges)
	}
	edge := edges[0]
	if edge.ID != "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/MainActivity.java:9:5" {
		t.Fatalf("source ID = %q", edge.ID)
	}
	if edge.Caller != "portal" || edge.Target != "unknown" || edge.TargetKind != "dynamic" || edge.AddressingMode != "scenario-catalog-resolver" || edge.Transport != "webview" {
		t.Fatalf("edge facts = %+v", edge)
	}
	if !strings.Contains(edge.Provenance, ":7:") || edge.Dependency != "unknown" || edge.Authentication != "unknown" {
		t.Fatalf("edge lost provenance or unknown facts: %+v", edge)
	}
}

func TestJavaBoundaryExtractorExcludesCommentsTestsAndSameScenarioCalls(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/MainActivity.java", `class MainActivity {
  // openApplication("peer") { request.put("scenario", "peer"); connection.rpc("ResolveApplication", request); openWeb(address, false); }
  void localCatalog() { client.rpc("GetApplicationCatalog", request); }
}`)
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/Example.java", `class Example {
  void documentationSample() {
    String sample = """
      void openApplication(String identity) {
        JSONObject request = new JSONObject();
        request.put("scenario", identity);
        String address = connection.rpc("ResolveApplication", request).getString("url");
        openWeb(address, false);
      }
      """;
  }
}`)
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/Unrelated.java", `class Unrelated {
  void openApplication(String identity) {
    JSONObject request = new JSONObject();
    request.put("scenario", identity);
    String address = other.rpc("ResolveApplication", otherRequest).getString("url") + unrelated(request).getString("url");
    openWeb(address, false);
  }
}`)
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/Shadowed.java", `class Shadowed {
  void openApplication(String identity) {
    JSONObject request = new JSONObject();
    class Helper {
      void initialize() {
        JSONObject request = new JSONObject();
        request.put("scenario", identity);
      }
    }
    String address = connection.rpc("ResolveApplication", request).getString("url");
    openWeb(address, false);
  }
}`)
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/ReboundRequest.java", `class ReboundRequest {
  void openApplication(String identity) {
    JSONObject request = new JSONObject();
    request.put("scenario", identity);
    request = otherRequest;
    String address = connection.rpc("ResolveApplication", request).getString("url");
    openWeb(address, false);
  }
}`)
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/ReboundAddress.java", `class ReboundAddress {
  void openApplication(String identity) {
    JSONObject request = new JSONObject();
    request.put("scenario", identity);
    String address = connection.rpc("ResolveApplication", request).getString("url");
    address = helpUrl;
    openWeb(address, false);
  }
}`)
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/WrongParameterType.java", `class WrongParameterType {
  void openApplication(Object identity) {
    JSONObject request = new JSONObject();
    request.put("scenario", identity);
    String address = connection.rpc("ResolveApplication", request).getString("url");
    openWeb(address, false);
  }
}`)
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/SiblingScopes.java", `class SiblingScopes {
  void openApplication(String identity) {
    Runnable populate = () -> {
      JSONObject request = new JSONObject();
      request.put("scenario", identity);
    };
    Runnable resolve = () -> {
      JSONObject request = new JSONObject();
      String address = connection.rpc("ResolveApplication", request).getString("url");
      openWeb(address, false);
    };
  }
}`)
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/OverwrittenScenario.java", `class OverwrittenScenario {
  void openApplication(String identity) {
    JSONObject request = new JSONObject();
    request.put("scenario", identity);
    request.put("scenario", "different");
    String address = connection.rpc("ResolveApplication", request).getString("url");
    openWeb(address, false);
  }
}`)
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/OverwrittenScenarioPutOpt.java", `class OverwrittenScenarioPutOpt {
  void openApplication(String identity) {
    JSONObject request = new JSONObject();
    request.put("scenario", identity);
    request.putOpt("scenario", "different");
    String address = connection.rpc("ResolveApplication", request).getString("url");
    openWeb(address, false);
  }
}`)
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/AliasedScenario.java", `class AliasedScenario {
  void openApplication(String identity) {
    JSONObject request = new JSONObject();
    JSONObject alias = request;
    request.put("scenario", identity);
    alias.put("scenario", "different");
    String address = connection.rpc("ResolveApplication", request).getString("url");
    openWeb(address, false);
  }
}`)
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/CastAliasedScenario.java", `class CastAliasedScenario {
  void openApplication(String identity) {
    JSONObject request = new JSONObject();
    JSONObject alias = (JSONObject) request;
    request.put("scenario", identity);
    alias.putOpt("scenario", "different");
    String address = connection.rpc("ResolveApplication", request).getString("url");
    openWeb(address, false);
  }
}`)
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/EscapedRequest.java", `class EscapedRequest {
  void openApplication(String identity) {
    JSONObject request = new JSONObject();
    stash(request);
    request.put("scenario", identity);
    String address = connection.rpc("ResolveApplication", request).getString("url");
    openWeb(address, false);
  }
}`)
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/com/vrooli/portal/tv/ConditionalScenario.java", `class ConditionalScenario {
  void openApplication(String identity) {
    JSONObject request = new JSONObject();
    if (useRequestedScenario) request.put("scenario", identity);
    String address = connection.rpc("ResolveApplication", request).getString("url");
    openWeb(address, false);
  }
}`)
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/test/java/MainActivity_test.java", `class MainActivity { void openApplication() { openWeb("http://peer", false); } }`)
	writeScanFixture(t, root, "scenarios/device-control/android-capture/app/src/main/java/CaptureService.java", `class CaptureService { void start() { startService(new Intent(this, CaptureService.class)); } }`)
	edges, err := ExtractJavaBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("false Java edges = %+v", edges)
	}
}

func TestRepositoryPortalJavaNavigationEdgeIsExtracted(t *testing.T) {
	root, err := findRepositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	edges, err := ExtractJavaBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	var matches []Edge
	for _, edge := range edges {
		if edge.Caller == "portal" && edge.AddressingMode == "scenario-catalog-resolver" {
			matches = append(matches, edge)
		}
	}
	if len(matches) != 1 || matches[0].Target != "unknown" || matches[0].TargetKind != "dynamic" {
		t.Fatalf("repository Portal navigation edges = %+v, want one dynamic target", matches)
	}
}
