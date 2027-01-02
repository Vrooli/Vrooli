package catalog

import (
	"context"
	"encoding/json"
	"github.com/vrooli/cli-core/cliutil"
	"io"
	"net/http"
	"time"
)

type tempoService struct {
	Direct string `json:"tempo_mpp"`
	Reload string `json:"openrouter_tempo"`
	Next   string `json:"next_action,omitempty"`
}

func liveTempoService(ctx context.Context) tempoService {
	check, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	base, err := cliutil.ResolveScenarioAPIBaseURL(check, cliutil.ScenarioAPIBaseOptions{Target: "treasury"})
	if err != nil {
		return unknownService()
	}
	return readTempoService(check, base)
}
func unknownService() tempoService {
	return tempoService{"unknown", "unknown", "Check the local Treasury API and its version before requesting payment approval."}
}
func readTempoService(ctx context.Context, base string) tempoService {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/health", nil)
	if err != nil {
		return unknownService()
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return unknownService()
	}
	defer res.Body.Close()
	var h struct {
		Service   string
		Readiness bool
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&h) != nil || !h.Readiness || h.Service != "treasury-api" {
		return unknownService()
	}
	r := tempoService{Direct: res.Header.Get("Vrooli-Rail-Tempo-Mpp"), Reload: res.Header.Get("Vrooli-Rail-Openrouter-Tempo")}
	for _, state := range []string{r.Direct, r.Reload} {
		if state != "disabled" && state != "registered" {
			return unknownService()
		}
	}
	if r.Direct == "disabled" {
		r.Next = "Configure TREASURY_MPP_TEMPO_REQUEST and TREASURY_MPP_RESULT_DIR on the Treasury service before requesting direct payment approval."
	}
	return r
}
