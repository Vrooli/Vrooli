// Package applist gets the site's public list of apps, checks it, and keeps the
// last good one, so that the list is there without a network and so that nobody
// on the way can change what it says.
package applist

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	"google.golang.org/protobuf/proto"
)

const (
	// DefaultSite is where the list comes from.
	DefaultSite = "https://vrooli.com"
	// SiteEnv points at another site, for tests and private lists. The list
	// still has to be signed with this Vrooli's release key.
	SiteEnv = "VROOLI_APPS_SITE"

	trustAnchor    = "install/vrooli-release.pub"
	keptFile       = "app-list/kept.json"
	keptVersion    = 1
	maxKeptBytes   = 8 << 20
	requestTimeout = 20 * time.Second
	// A replay cannot renew the desktop's signed publication window.
	desktopOfferAge = 30 * 24 * time.Hour
	clockAllowance  = 5 * time.Minute
)

// Reasons are finished sentences for a person.
const (
	reasonAltered = "The app list from the site could not be checked, so it was not used."
	reasonOlder   = "The site sent an older app list than the one you have, so it was not used."
	reasonChanged = "The site sent two different app lists with the same number, so the new one was not used."
	reasonInvalid = "The app list from the site was damaged, so it was not used."
	reasonKept    = "The saved app list could not be verified. Check for a fresh list."
	reasonExpired = "This app list has expired. Check for a fresh list before adding an app."
	reasonFuture  = "This app list is dated in the future. Check the clock and try again."
)

// kept is the stored file. The signed bytes are kept as they came and checked
// at every read, so a changed file is worth nothing.
type kept struct {
	SchemaVersion int `json:"schema_version"`
	// Signed is an encoded SignedAppList. Empty until there is a good one.
	Signed []byte `json:"signed,omitempty"`
	// ListedAt is when the site last confirmed the signed list.
	ListedAt time.Time `json:"listed_at,omitzero"`
	// Reachable and RefusedReason describe the last try.
	Reachable     bool      `json:"reachable"`
	RefusedReason string    `json:"refused_reason,omitempty"`
	TriedAt       time.Time `json:"tried_at,omitzero"`
}

// Status is the last good list and how the last try went.
type Status struct {
	// List is nil when there has never been a good one.
	List *listv1.AppList
	// Fresh means this is a current verified list and a saved update has
	// not been lost to corruption. It is independent of connectivity.
	Fresh         bool
	Included      bool
	CanRefresh    bool
	TriedAt       time.Time
	ListedAt      time.Time
	Reachable     bool
	RefusedReason string
}

// Options say where things are. Root and Home are required.
type Options struct {
	// Desktop uses a build-pinned layout in place of checkout discovery.
	Desktop *DesktopCatalog
	Root    string
	Home    string
	// Site, Key, HTTP and Now have the obvious defaults.
	Site string
	Key  []byte
	HTTP *http.Client
	Now  func() time.Time
}

// Client reads and refreshes the kept list.
type Client struct {
	desktop *DesktopCatalog
	path    string
	key     []byte
	remote  landing_page_business_suite_v1connect.AppListServiceClient
	now     func() time.Time
}

// Open prepares a client. It asks nobody anything.
func Open(o Options) (*Client, error) {
	var contract *repocontract.Contract
	if o.Desktop == nil {
		fromRepo, err := repocontract.LoadDefault(o.Root)
		if err != nil {
			return nil, err
		}
		contract = fromRepo
	} else {
		if o.Desktop.Contract == nil || o.Desktop.root != o.Root || o.Key != nil {
			return nil, errors.New("use the desktop catalog's own paths and verification key")
		}
		contract, o.Key = o.Desktop.Contract, o.Desktop.PublicKey
	}
	state, err := contract.RuntimeHomeEntry(o.Home, repocontract.HomeKeyState)
	if err != nil {
		return nil, err
	}
	key := o.Key
	if key == nil {
		if key, err = os.ReadFile(filepath.Join(o.Root, filepath.FromSlash(trustAnchor))); err != nil {
			return nil, fmt.Errorf("read release trust key: %w", err)
		}
	}
	site := strings.TrimSpace(o.Site)
	if site == "" && o.Desktop == nil {
		site = strings.TrimSpace(os.Getenv(SiteEnv))
	}
	if site == "" {
		site = DefaultSite
	}
	client := o.HTTP
	if client == nil {
		client = &http.Client{Timeout: requestTimeout}
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	c := &Client{path: filepath.Join(state.AbsPath, filepath.FromSlash(keptFile)), desktop: o.Desktop, key: key, now: now}
	if o.Desktop != nil && o.Desktop.Private {
		// A disposable test publisher must never replace a release cache
		// or ask the public site for a private list.
		c.path = filepath.Join(state.AbsPath, "app-list", "private", fingerprint(key), "kept.json")
		if o.Site == "" {
			return c, nil
		}
	}
	c.remote = landing_page_business_suite_v1connect.NewAppListServiceClient(client, strings.TrimRight(site, "/"),
		connect.WithHTTPGet(), connect.WithReadMaxBytes(maxSignedBytes))
	return c, nil
}

// Key is the public key that lists and packages are checked with.
func (c *Client) Key() []byte { return c.key }

// Kept returns the last good list. It never uses the network.
func (c *Client) Kept() (Status, error) {
	stored, list, err := c.read()
	if err != nil {
		return Status{}, err
	}
	return c.status(stored, list), nil
}

func (c *Client) status(k kept, list *listv1.AppList) Status {
	reason := c.ageReason(list)
	fresh := list != nil && reason == "" && k.RefusedReason != reasonKept
	if k.RefusedReason != "" {
		reason = k.RefusedReason
	}
	return Status{List: list, ListedAt: k.ListedAt, Reachable: k.Reachable, RefusedReason: reason,
		Fresh: fresh, TriedAt: k.TriedAt, CanRefresh: c.remote != nil,
		Included: c.desktop != nil && list != nil && list.GetSequence() == c.desktop.List.GetSequence()}
}

func (c *Client) ageReason(list *listv1.AppList) string {
	if list == nil || c.desktop == nil {
		return ""
	}
	return desktopAgeReason(list, c.now())
}

func desktopAgeReason(list *listv1.AppList, now time.Time) string {
	age := now.Sub(list.GetPublishedAt().AsTime())
	switch {
	case age < -clockAllowance:
		return reasonFuture
	case age >= desktopOfferAge:
		return reasonExpired
	}
	return ""
}

// read verifies the saved list on every read. The immutable list travels
// with a desktop as a floor for sequence and content, never as a replacement
// for a newer signed withdrawal. Client status is descriptive, not authority.
func (c *Client) read() (kept, *listv1.AppList, error) {
	base := kept{SchemaVersion: keptVersion}
	var included *listv1.AppList
	if c.desktop != nil && c.desktop.List != nil {
		included = c.desktop.List
		base.Signed, base.ListedAt = c.desktop.signed, included.PublishedAt.AsTime()
	}
	file, err := os.Open(c.path)
	if errors.Is(err, fs.ErrNotExist) {
		return base, included, nil
	}
	if err != nil {
		return base, included, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxKeptBytes+1))
	if err != nil {
		return base, included, err
	}
	var stored kept
	if len(data) > maxKeptBytes || json.Unmarshal(data, &stored) != nil || stored.SchemaVersion != keptVersion {
		if stored.SchemaVersion > keptVersion {
			return base, included, errors.New("a newer Vrooli saved this app list")
		}
		base.RefusedReason = reasonKept
		return base, included, nil
	}
	// These strings can reach a customer screen or a support export. Never
	// relay arbitrary text from a damaged, unsigned status record.
	switch stored.RefusedReason {
	case "", reasonAltered, reasonOlder, reasonChanged, reasonInvalid, reasonKept, reasonExpired, reasonFuture:
	default:
		stored.RefusedReason = reasonKept
	}
	if len(stored.Signed) == 0 {
		base.TriedAt, base.Reachable, base.RefusedReason = stored.TriedAt, stored.Reachable, stored.RefusedReason
		return base, included, nil
	}
	list, err := decodeSigned(stored.Signed, c.key)
	if err != nil {
		base.RefusedReason = reasonKept
		return base, included, nil
	}
	if included != nil {
		if list.Sequence < included.Sequence {
			return base, included, nil
		}
		if list.Sequence == included.Sequence && !proto.Equal(list, included) {
			base.RefusedReason = reasonKept
			return base, included, nil
		}
	}
	return stored, list, nil
}

// Refresh asks the site and keeps the answer when it is good. A site that does
// not answer, or answers with something that must be refused, is told in the
// status; the list that was kept stays with its time. The error is only for
// this computer's own trouble, such as a full disk.
func (c *Client) Refresh(ctx context.Context) (Status, error) {
	if c.remote == nil {
		return Status{}, errors.New("this edition includes only the apps that came with it")
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	// Serialize comparison and publication across processes so a late
	// response cannot put an older signed list over a newer one.
	if c.desktop != nil {
		unlock, err := config.AcquirePrivateFileLock(ctx, c.path+".refresh", config.PrivatePathPolicy{})
		if err != nil {
			return Status{}, err
		}
		defer unlock()
	}
	stored, current, err := c.read()
	if err != nil {
		return Status{}, err
	}
	damaged := stored.RefusedReason == reasonKept
	stored.TriedAt = c.now().UTC()
	response, err := c.remote.GetAppList(ctx, connect.NewRequest(&listv1.GetAppListRequest{}))
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return c.status(stored, current), ctx.Err()
	case ctx.Err() != nil || err != nil:
		if damaged {
			stored.Reachable = false
			return c.status(stored, current), nil
		}
		stored.Reachable, stored.RefusedReason = false, ""
		return c.status(stored, current), c.write(stored)
	}
	stored.Reachable = true
	signed := response.Msg.GetSigned()
	list, reason := c.judge(signed, current, stored.Signed)
	// A failed refresh cannot replace a damaged update with the built-in
	// copy. Only a newly verified response can restore permission to add.
	if damaged && reason != "" {
		return c.status(stored, current), nil
	}
	stored.RefusedReason = reason
	if reason != "" {
		return c.status(stored, current), c.write(stored)
	}
	if stored.Signed, err = proto.Marshal(signed); err != nil {
		return Status{}, err
	}
	stored.ListedAt = stored.TriedAt
	return c.status(stored, list), c.write(stored)
}

// judge returns the new list, or the reason to refuse it.
func (c *Client) judge(signed *listv1.SignedAppList, current *listv1.AppList, keptBytes []byte) (*listv1.AppList, string) {
	list, err := offers.Verify(signed, c.key)
	if errors.Is(err, offers.ErrSignature) {
		return nil, reasonAltered
	}
	if err != nil {
		return nil, reasonInvalid
	}
	if stale := c.ageReason(list); stale != "" {
		return nil, stale
	}
	if current == nil {
		return list, ""
	}
	switch {
	case list.GetSequence() < current.GetSequence():
		return nil, reasonOlder
	case list.GetSequence() == current.GetSequence():
		previous := &listv1.SignedAppList{}
		if err := proto.Unmarshal(keptBytes, previous); err != nil || fingerprint(previous.GetList()) != fingerprint(signed.GetList()) {
			return nil, reasonChanged
		}
	}
	return list, ""
}

func fingerprint(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (c *Client) write(stored kept) error {
	data, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	if _, err := config.EnsureOwnedDir(filepath.Dir(c.path)); err != nil {
		return err
	}
	return config.WriteOwnedFileDurable(c.path, append(data, '\n'), 0o600)
}
