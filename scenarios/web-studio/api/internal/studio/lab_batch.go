package studio

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type labRecord struct {
	Type, Name, ID, Revision string
	Details                  json.RawMessage
	Specimens                []struct{ Path, Revision string }
}

func runLabBatch(tx *sql.Tx, cfg *labSchedule, scheduled bool) error {
	dist := filepath.Join(repoRootFromCwd(), "scenarios/web-studio/ui/dist")
	var records []labRecord
	raw, err := os.ReadFile(filepath.Join(dist, "library/catalog.json"))
	if err == nil {
		err = json.Unmarshal(raw, &records)
	}
	if err != nil && scheduled && len(cfg.Resources) == 0 {
		return fmt.Errorf("load library catalog: %w", err)
	}
	resources := cfg.Resources
	catalog := map[[2]string]labRecord{}
	for _, rec := range records {
		catalog[[2]string{rec.Type, rec.ID}] = rec
		if len(cfg.Resources) == 0 {
			resources = append(resources, labResource{Kind: rec.Type, ID: rec.ID, Title: rec.Name, Revision: rec.Revision})
		}
	}
	if len(resources) == 0 {
		return errors.New("empty catalog")
	}
	for _, r := range resources {
		if strings.TrimSpace(r.Kind) == "" || strings.TrimSpace(r.ID) == "" || !validLabURL(r.URL) {
			return errors.New("resource kind, id and valid optional URL required")
		}
	}
	added := 0
	for count := 0; count < len(resources) && added < cfg.Batch; count++ {
		r := resources[cfg.Cursor%len(resources)]
		cfg.Cursor = (cfg.Cursor + 1) % len(resources)
		rec, ok := catalog[[2]string{r.Kind, r.ID}]
		if r.Title == "" {
			r.Title = rec.Name
		}
		if r.Title == "" {
			r.Title = r.ID
		}
		if r.Revision == "" {
			r.Revision = rec.Revision
		}
		if r.Revision == "" {
			return errors.New("missing revision for " + r.ID)
		}
		j := labJob{ID: rand.Text(), Kind: r.Kind, ResourceID: r.ID, Title: r.Title, URL: r.URL, Revision: r.Revision, Specimen: r.Specimen, Created: nowISO(), Updated: nowISO(), Status: "queued"}
		j.Checks = labChecks(dist, rec, r, ok)
		previous, err := labRows[labJob](tx, "SELECT payload FROM lab_jobs WHERE kind=? AND resource_id=? AND specimen_id=? ORDER BY rowid DESC LIMIT 1", r.Kind, r.ID, r.Specimen)
		if err != nil {
			return err
		}
		if len(previous) > 0 {
			p := previous[0]
			if p.Revision != j.Revision {
				j.Checks = append(j.Checks, "Revision changed from "+p.Revision)
			}
			if !labFailed(p.Checks) && labFailed(j.Checks) {
				j.Checks = append(j.Checks, "Regression since "+p.ID)
			}
			// Pending assignments retain their original brief. Refresh diagnostics
			// in place so unattended runs still catch broken assets.
			if scheduled && p.Revision == j.Revision && p.Status != "complete" {
				p.Checks = j.Checks
				// Rechecks must never renew a lease on behalf of a worker.
				if p.Status == "queued" {
					p.Updated = nowISO()
				}
				if _, err := tx.Exec("UPDATE lab_jobs SET payload=? WHERE id=?", labJSON(p), p.ID); err != nil {
					return err
				}
				added++
				continue
			}
			if p.Status == "complete" {
				j.Prompt = "Previous result " + p.URL + " — " + p.Note + "\n"
			}
		}
		reviews, err := labRows[labReview](tx, "SELECT payload FROM lab_reviews WHERE kind=? AND resource_id=? AND (?='' OR specimen_id=?) ORDER BY seq DESC LIMIT 5", r.Kind, r.ID, r.Specimen, r.Specimen)
		if err != nil {
			return err
		}
		for _, v := range reviews {
			j.Prompt += fmt.Sprintf("Review of %s @ %s (%s): %s\n", v.Specimen, v.Revision, v.Verdict, v.Note)
		}
		j.Prompt += fmt.Sprintf("Test %s %s @ %s in isolation from Works. Build a baseline and a one-change alternative, compare desktop and mobile, record failures and return an artifact URL. Leave promotion to the operator.\n%s", r.Kind, r.ID, r.Revision, cfg.Prompt)
		result, err := tx.Exec("INSERT INTO lab_jobs VALUES(?,?,?,?,?,?,?) ON CONFLICT DO NOTHING", j.ID, r.Kind, r.ID, r.Revision, r.Specimen, j.Status, labJSON(j))
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		added += int(n)
	}
	cfg.Next = time.Now().UTC().Add(time.Duration(cfg.Hours) * time.Hour).Format(time.RFC3339)
	return nil
}

func labFailed(checks []string) bool {
	for _, c := range checks {
		if strings.HasPrefix(c, "Fail:") {
			return true
		}
	}
	return false
}

func labChecks(dist string, rec labRecord, r labResource, found bool) []string {
	if !found {
		return []string{"Fail: absent from built catalog"}
	}
	checks := []string{}
	match := rec.Revision == r.Revision && r.Specimen == ""
	if len(rec.Details) < 3 || string(rec.Details) == "null" {
		checks = append(checks, "Fail: missing guidance")
	} else {
		checks = append(checks, "Guidance present")
	}
	if rec.Type == "Styles" && len(rec.Specimens) == 0 {
		checks = append(checks, "Fail: no specimens")
	}
	for idx, s := range rec.Specimens {
		key := fmt.Sprintf("folio:%s:%d", rec.ID, idx)
		if r.Specimen != "" && r.Specimen != key {
			continue
		}
		if r.Specimen == key {
			match = s.Revision == r.Revision
		}
		var svg struct {
			XMLName xml.Name `xml:"svg"`
			ViewBox string   `xml:"viewBox,attr"`
			Body    string   `xml:",innerxml"`
		}
		var raw []byte
		if filepath.IsLocal(s.Path) {
			raw, _ = os.ReadFile(filepath.Join(dist, s.Path))
		}
		if xml.Unmarshal(raw, &svg) != nil || svg.ViewBox == "" || strings.TrimSpace(svg.Body) == "" {
			checks = append(checks, "Fail: missing or invalid SVG "+key)
		} else {
			if fmt.Sprintf("%x", sha256.Sum256(raw)) != s.Revision {
				checks = append(checks, "Fail: specimen content changed "+key)
			} else {
				checks = append(checks, "Valid SVG "+key)
			}
		}
	}
	if !match {
		checks = append(checks, "Fail: revision differs from current catalog")
	} else {
		checks = append(checks, "Revision matches")
	}
	return checks
}
