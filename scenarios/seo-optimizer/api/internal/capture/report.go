// Package capture binds private, short-lived page bytes to the observations
// reviewed by the operator. Only summaries are returned to a browser.
package capture

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"sync"
	"time"
)

type Report struct {
	ID          string        `json:"id"`
	Actor       string        `json:"-"`
	ProjectID   string        `json:"projectId,omitempty"`
	URL         string        `json:"url"`
	ObservedAt  string        `json:"observedAt"`
	Status      string        `json:"status"`
	Source      Evidence      `json:"source"`
	Browser     Evidence      `json:"browser"`
	Mobile      Evidence      `json:"mobile"`
	Title       string        `json:"title"`
	Description string        `json:"description"`
	H1          string        `json:"h1"`
	Canonical   string        `json:"canonical"`
	Image       *SharingImage `json:"image,omitempty"`
	OGImage     string        `json:"ogImage"`
	Checks      []Check       `json:"checks"`
	Links       []Link        `json:"links"`
}
type Evidence struct {
	Status     string `json:"status"`
	SHA256     string `json:"sha256,omitempty"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Screenshot string `json:"screenshot,omitempty"`
	ObservedAt string `json:"observedAt,omitempty"`
	Canonicals *int   `json:"canonicals,omitempty"`
	Structured *int   `json:"structured,omitempty"`
}
type Link struct {
	Label    string `json:"label"`
	Href     string `json:"href"`
	Base     string `json:"base"`
	Resolved string `json:"resolved"`
	Status   string `json:"status"`
	Detail   string `json:"detail"`
}
type Check struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

func Digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (r *Report) Check(id, label, status, detail string) {
	r.Checks = append(r.Checks, Check{id, label, status, detail})
}

type entry struct {
	r   Report
	raw []byte
	at  time.Time
}

var cache struct {
	sync.Mutex
	rows []entry
}

func clone(r Report) Report {
	r.Checks = slices.Clone(r.Checks)
	r.Links = slices.Clone(r.Links)
	return r
}
func Store(r *Report, raw []byte) {
	cache.Lock()
	defer cache.Unlock()

	if len(cache.rows) >= 32 {
		cache.rows = slices.Delete(cache.rows, 0, 1)
	}
	cache.rows = append(cache.rows, entry{clone(*r), slices.Clone(raw), time.Now()})
	time.AfterFunc(30*time.Minute, func() {
		cache.Lock()
		defer cache.Unlock()
		cache.rows = slices.DeleteFunc(cache.rows, func(e entry) bool { return time.Since(e.at) >= 30*time.Minute })
	})
}
func Lookup(id string) (Report, []byte, bool) {
	cache.Lock()
	defer cache.Unlock()
	for _, e := range cache.rows {
		if e.r.ID == id && time.Since(e.at) < 30*time.Minute {
			return clone(e.r), slices.Clone(e.raw), true
		}
	}
	return Report{}, nil, false
}
func Fresh(actor, projectID, url string) (Report, bool) {
	cache.Lock()
	defer cache.Unlock()
	for i := len(cache.rows) - 1; i >= 0; i-- {
		e := cache.rows[i]
		if e.r.Actor == actor && e.r.ProjectID == projectID && e.r.URL == url && e.r.Status == "verified" && time.Since(e.at) < 2*time.Minute {
			return clone(e.r), true
		}
	}
	return Report{}, false
}
