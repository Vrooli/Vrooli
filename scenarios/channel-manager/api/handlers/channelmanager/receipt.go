package channelmanager

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

func httpsURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	return u, err == nil && u.Scheme == "https" && u.User == nil && strings.Contains(u.Hostname(), ".") && !strings.ContainsAny(raw, " \t\n\r\\")
}

var confirmationID = regexp.MustCompile(`^[A-Za-z0-9_-]{5,256}$`)
var mediaID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
var digits = regexp.MustCompile(`^[0-9]+$`)

// Receipt checks establish shape, account compatibility where the URL exposes
// it, and uniqueness. Only the operator can attest that a post was published.
func receiptKey(raw string, a workspaceAccount, imported bool) string {
	if !imported && validConfirmation(raw) {
		return raw
	}
	u, ok := httpsURL(raw)
	if !ok || a.P != "Website" && u.Port() != "" && u.Port() != "443" {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	path := strings.Trim(u.Path, "/")
	if path == "" {
		return ""
	}
	return publicReceipt(a, u, host, path)
}

func validConfirmation(raw string) bool {
	return confirmationID.MatchString(raw) && strings.ContainsAny(raw, "0123456789") && !strings.HasPrefix(strings.ToLower(raw), "sample-")
}

func publicReceipt(a workspaceAccount, u *url.URL, host, path string) string {
	parts := strings.Split(path, "/")
	switch a.P {
	case "Website":
		if site, ok := httpsURL(a.URL); ok && strings.EqualFold(site.Host, u.Host) {
			return host + "/" + path
		}
	case "Instagram":
		return instagramReceipt(host, parts)
	case "YouTube":
		return youtubeLink(u, host, parts)
	case "X":
		return statusReceipt(host, parts, a.H)
	case "LinkedIn":
		if host == "linkedin.com" && linkedinPost(parts) {
			return host + "/" + path
		}
	}
	return ""
}

func instagramReceipt(host string, parts []string) string {
	if host != "instagram.com" || len(parts) != 2 || !mediaID.MatchString(parts[1]) || !slices.Contains([]string{"p", "reel", "tv"}, parts[0]) {
		return ""
	}
	return host + "/" + parts[1]
}

// All supported YouTube links to the same video share a receipt.
func youtubeReceipt(host string, parts []string, video string) string {
	if host == "m.youtube.com" {
		host = "youtube.com"
	}
	var id string
	switch {
	case host == "youtu.be" && len(parts) == 1:
		id = parts[0]
	case host == "youtube.com" && slices.Equal(parts, []string{"watch"}):
		id = video
	case host == "youtube.com" && len(parts) == 2 && slices.Contains([]string{"shorts", "live"}, parts[0]):
		id = parts[1]
	}
	if !mediaID.MatchString(id) {
		return ""
	}
	return "youtube.com/" + id
}

func statusReceipt(host string, parts []string, handle string) string {
	if host != "x.com" || len(parts) != 3 || !strings.EqualFold(parts[0], strings.TrimPrefix(handle, "@")) || parts[1] != "status" || !digits.MatchString(parts[2]) {
		return ""
	}
	return host + "/" + parts[2]
}

func linkedinPost(parts []string) bool {
	return len(parts) == 2 && (parts[0] == "posts" || parts[0] == "pulse") ||
		len(parts) == 3 && parts[0] == "feed" && parts[1] == "update"
}

type receipts map[string]bool

func (seen receipts) record(value string, a workspaceAccount, imported bool) error {
	key := receiptKey(value, a, imported)
	if key == "" {
		return errors.New("Use a public post link for this account or a valid platform confirmation ID. Imports require a link.")
	}
	if seen[key] {
		return errors.New("This receipt already belongs to a post or reply.")
	}
	seen[key] = true
	return nil
}

// For platforms that encode the post ID in the permalink, bind both
// fields to that one publication. A comment permalink is not a post receipt.
var linkedinActivityID = regexp.MustCompile(`(?:-activity-|urn:li:activity:)([0-9]+)(?:-|$)`)

func (a workspaceAccount) matchesPost(raw, id string) bool {
	if !postLocator(raw, id) {
		return false
	}
	ref := receiptKey(raw, a, true)
	if ref == "" {
		return false
	}
	switch a.P {
	case "X", "YouTube":
		return strings.HasSuffix(ref, "/"+id) && mediaID.MatchString(id)
	case "LinkedIn":
		return linkedInPostID(ref, id)
	case "Website":
		return true
	}
	return false
}

func youtubeLink(u *url.URL, host string, parts []string) string {
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q["v"]) > 1 {
		return ""
	}
	return youtubeReceipt(host, parts, q.Get("v"))
}

func linkedInPostID(ref, id string) bool {
	slug := ref[strings.LastIndex(ref, "/")+1:]
	match := linkedinActivityID.FindStringSubmatch(slug)
	if len(match) > 1 {
		return id == match[1] || id == "urn:li:activity:"+match[1]
	}
	return slug == id
}

func postLocator(raw, id string) bool {
	if id == "" || id != strings.TrimSpace(id) {
		return false
	}
	u, ok := httpsURL(raw)
	if !ok {
		return false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || q.Has("lc") || q.Has("commentUrn") || q.Has("comment_id") {
		return false
	}
	return true
}
