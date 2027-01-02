package shopper

import (
	"context"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

var dnsLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// A destination is a host, never a request URL. Discard credentials, paths,
// queries and fragments before persistence and when reading older receipts.
func host(value string) string {
	value = strings.TrimSpace(value)
	if ip := net.ParseIP(value); ip != nil {
		return ip.String()
	}
	if !strings.Contains(value, "://") {
		value = "//" + value
	}
	u, err := url.Parse(value)
	if err != nil {
		return ""
	}
	h := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip := net.ParseIP(h); ip != nil {
		return ip.String()
	}
	if len(h) > 253 || h == "" {
		return ""
	}
	for _, label := range strings.Split(h, ".") {
		if !dnsLabel.MatchString(label) {
			return ""
		}
	}
	return h
}

// Keep the safe subset for review. Never treat a partial or contradictory
// log as sufficient evidence for a passing walk.
func normalizeContacts(w *ramp.WalkEvidence) bool {
	complete := !w.DestinationsIncomplete
	collect := func(raw []string) []string {
		var out []string
		for _, s := range raw {
			if h := host(s); h != "" {
				out = append(out, h)
			} else {
				complete = false
			}
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	w.Destinations = collect(w.Destinations)
	w.AppHosts = slices.DeleteFunc(collect(w.AppHosts), func(h string) bool {
		_, ok := slices.BinarySearch(w.Destinations, h)
		if !ok {
			complete = false
		}
		return !ok
	})
	w.DestinationsIncomplete = !complete
	return complete
}

// LatestContacts considers only the latest attempt per shop and platform.
// An incomplete retry cannot silently fall back to an older version.
func (s *Service) LatestContacts(ctx context.Context, app string) ([]ramp.WalkContacts, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,shop,platform,version,digest,result FROM shopper_walks
 WHERE seq IN (SELECT MAX(seq) FROM shopper_walks WHERE app=? GROUP BY shop,platform) ORDER BY seq DESC`, app)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ramp.WalkContacts
	for rows.Next() {
		var id, shop, platform, version, digest string
		var raw []byte
		if err := rows.Scan(&id, &shop, &platform, &version, &digest, &raw); err != nil {
			return nil, err
		}
		r, err := decodeWalk(raw, id, app, shop, platform, version, digest)
		if err != nil {
			return nil, err
		}
		w := r.Walk
		if !completed(r) || !w.Destroyed || !sameDigest(w.DownloadSHA256, digest) || len(w.Destinations) == 0 || !verifiedLaunchPrefix(r) {
			continue
		}
		var attributed []string
		if passedStep(r.Steps[2]) {
			attributed = w.AppHosts
		}
		other := slices.DeleteFunc(w.Destinations, func(h string) bool { _, ok := slices.BinarySearch(attributed, h); return ok })
		out = append(out, ramp.WalkContacts{Shop: shop, Platform: platform, Version: version, Digest: digest, Checked: r.CompletedAt, DestinationsIncomplete: w.DestinationsIncomplete, AppHosts: attributed, OtherHosts: other})
	}
	return out, rows.Err()
}

func verifiedLaunchPrefix(r *ramp.JourneyResult) bool {
	return r.Steps[0].ID == "finds" && passedStep(r.Steps[0]) && r.Steps[1].ID == "gets" && passedStep(r.Steps[1]) && r.Steps[2].ID == "opens"
}
