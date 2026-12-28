package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// PriceMetadataKey is where an app's record says what the app costs. There is
// no default: an app without it is not listed, so a paid app cannot become free
// by an omission.
const PriceMetadataKey = "app_price"

var prices = map[string]listv1.AppPrice{
	"included":     listv1.AppPrice_APP_PRICE_INCLUDED,
	"in_your_plan": listv1.AppPrice_APP_PRICE_IN_PLAN,
	"buy":          listv1.AppPrice_APP_PRICE_BUY,
}

var (
	ErrAppWithdrawn = errors.New("this app is no longer offered")
	// ErrAppListStale means that the signed list is not what the records say
	// now, or that another one was published first.
	ErrAppListStale = errors.New("the app list has changed since this one was prepared; prepare and sign it again")
	ErrAppListEmpty = errors.New("no app list has been published")
)

// AppRelease is one stored release of an app.
type AppRelease struct {
	Signed     component.SignedEntry
	ArtifactID int64
	Price      listv1.AppPrice
}

// SaveAppRelease keeps a signed release. It reaches people when a list that
// names it is published. Saving the same release again changes nothing.
func (s *CatalogService) SaveAppRelease(ctx context.Context, bundle string, artifactID int64, signed component.SignedEntry) error {
	released, err := signed.Entry.Released()
	if err != nil {
		return err
	}
	if _, err := offers.SiteOf(signed.Entry); err != nil {
		return err
	}
	encoded, err := json.Marshal(signed)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO app_releases (bundle_key, app_key, sha256, artifact_id, released_at, signed_entry)
		VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (bundle_key, app_key, sha256) DO NOTHING
	`, bundle, signed.Entry.ID, signed.Entry.SHA256, artifactID, released, string(encoded))
	if err != nil {
		return fmt.Errorf("save app release: %w", err)
	}
	return nil
}

// GetAppRelease returns one release by its fingerprint. A withdrawn app has
// none to give.
func (s *CatalogService) GetAppRelease(ctx context.Context, bundle, app, sha256 string) (*AppRelease, error) {
	withdrawn, err := s.withdrawnApps(ctx, bundle)
	if err != nil {
		return nil, err
	}
	for _, gone := range withdrawn {
		if gone.GetId() == app {
			return nil, ErrAppWithdrawn
		}
	}
	releases, err := s.appReleases(ctx, bundle, `AND r.app_key = $2 AND r.sha256 = $3`, app, sha256)
	if err != nil {
		return nil, err
	}
	if len(releases) == 0 {
		return nil, ErrAssetNotFound
	}
	return &releases[0].AppRelease, nil
}

type listedRelease struct {
	AppRelease
	name, tagline, icon string
}

// appReleases reads releases with their app's record, newest first.
func (s *CatalogService) appReleases(ctx context.Context, bundle, filter string, args ...any) ([]listedRelease, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.artifact_id, r.signed_entry, a.name, COALESCE(a.tagline, ''), COALESCE(a.icon_url, ''), COALESCE(a.metadata->>'`+PriceMetadataKey+`', '')
		FROM app_releases r JOIN download_apps a ON a.bundle_key = r.bundle_key AND a.app_key = r.app_key
		WHERE r.bundle_key = $1 `+filter+`
		ORDER BY r.app_key, r.released_at DESC, r.created_at DESC
	`, append([]any{bundle}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("read app releases: %w", err)
	}
	defer rows.Close()
	var releases []listedRelease
	for rows.Next() {
		var item listedRelease
		var encoded, price string
		if err := rows.Scan(&item.ArtifactID, &encoded, &item.name, &item.tagline, &item.icon, &price); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(encoded), &item.Signed); err != nil {
			return nil, fmt.Errorf("read app release: %w", err)
		}
		item.Price = prices[price]
		releases = append(releases, item)
	}
	return releases, rows.Err()
}

// WithdrawApp stops offering an app, or offers it again. People see it with the
// next published list.
func (s *CatalogService) WithdrawApp(ctx context.Context, bundle, app, reason string, restore bool, now time.Time) error {
	if restore {
		_, err := s.db.ExecContext(ctx, `DELETE FROM app_withdrawals WHERE bundle_key = $1 AND app_key = $2`, bundle, app)
		return err
	}
	releases, err := s.appReleases(ctx, bundle, `AND r.app_key = $2`, app)
	if err != nil {
		return err
	}
	if len(releases) == 0 {
		return ErrAppNotFound
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO app_withdrawals (bundle_key, app_key, reason, withdrawn_at) VALUES ($1,$2,$3,$4)
		ON CONFLICT (bundle_key, app_key) DO UPDATE SET reason = EXCLUDED.reason
	`, bundle, app, reason, now.UTC().Truncate(time.Second))
	return err
}

func (s *CatalogService) withdrawnApps(ctx context.Context, bundle string) ([]*listv1.WithdrawnApp, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT app_key, reason, withdrawn_at FROM app_withdrawals WHERE bundle_key = $1`, bundle)
	if err != nil {
		return nil, fmt.Errorf("read withdrawn apps: %w", err)
	}
	defer rows.Close()
	var result []*listv1.WithdrawnApp
	for rows.Next() {
		gone, at := &listv1.WithdrawnApp{}, time.Time{}
		if err := rows.Scan(&gone.Id, &gone.Reason, &at); err != nil {
			return nil, err
		}
		gone.WithdrawnAt = timestamppb.New(at)
		result = append(result, gone)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Id < result[j].Id })
	return result, rows.Err()
}

// PreparedAppList is a list that could be signed and published next.
type PreparedAppList struct {
	List *listv1.AppList
	// Changed is false when the published list already says the same.
	Changed bool
	// LeftOut are the apps with a release that the list does not offer.
	LeftOut []*listv1.LeftOutApp
	// Published is the encoded list that people see now, or empty.
	Published []byte
}

// PrepareAppList makes the list that the records describe now.
func (s *CatalogService) PrepareAppList(ctx context.Context, bundle string, now time.Time) (*PreparedAppList, error) {
	signed, current, err := s.PublishedAppList(ctx, bundle)
	if err != nil && !errors.Is(err, ErrAppListEmpty) {
		return nil, err
	}
	list, leftOut, err := s.currentAppList(ctx, bundle)
	if err != nil {
		return nil, err
	}
	list.Sequence, list.PublishedAt = current.GetSequence()+1, timestamppb.New(now.UTC().Truncate(time.Second))
	return &PreparedAppList{List: list, Changed: current == nil || !sameOffer(list, current), LeftOut: leftOut, Published: signed.GetList()}, offers.Validate(list)
}

// sameOffer ignores the number and the time of publication.
func sameOffer(a, b *listv1.AppList) bool {
	a, b = proto.CloneOf(a), proto.CloneOf(b)
	a.Sequence, a.PublishedAt = b.GetSequence(), b.GetPublishedAt()
	return proto.Equal(a, b)
}

// currentAppList lists every app that can be offered. One that cannot is left
// out with the reason, and does not hold up the others.
func (s *CatalogService) currentAppList(ctx context.Context, bundle string) (*listv1.AppList, []*listv1.LeftOutApp, error) {
	releases, err := s.appReleases(ctx, bundle, "")
	if err != nil {
		return nil, nil, err
	}
	list := &listv1.AppList{}
	if list.Withdrawn, err = s.withdrawnApps(ctx, bundle); err != nil {
		return nil, nil, err
	}
	gone := map[string]bool{}
	for _, app := range list.Withdrawn {
		gone[app.GetId()] = true
	}
	var leftOut []*listv1.LeftOutApp
	// Releases come sorted by app.
	for start := 0; start < len(releases); {
		id, end := releases[start].Signed.Entry.ID, start
		for end < len(releases) && releases[end].Signed.Entry.ID == id {
			end++
		}
		if !gone[id] {
			app, err := listedApp(releases[start:end])
			if err != nil {
				leftOut = append(leftOut, &listv1.LeftOutApp{Id: id, Reason: err.Error()})
			} else {
				list.Apps = append(list.Apps, app)
			}
		}
		start = end
	}
	// The database may sort names by another rule than the list does.
	sort.Slice(list.Apps, func(i, j int) bool { return list.Apps[i].Id < list.Apps[j].Id })
	sort.Slice(leftOut, func(i, j int) bool { return leftOut[i].Id < leftOut[j].Id })
	return list, leftOut, nil
}

// listedApp describes one app from its releases, the newest first. The error
// says why it cannot be offered.
func listedApp(releases []listedRelease) (*listv1.ListedApp, error) {
	newest := releases[0]
	switch newest.Price {
	case listv1.AppPrice_APP_PRICE_INCLUDED:
	case listv1.AppPrice_APP_PRICE_UNSPECIFIED:
		return nil, fmt.Errorf("nobody has said what it costs; set %s in its record", PriceMetadataKey)
	default:
		return nil, errors.New("it costs something, and this site cannot tell yet who paid for it")
	}
	app := &listv1.ListedApp{Id: newest.Signed.Entry.ID, Name: newest.name, Tagline: newest.tagline, IconUrl: newest.icon, Publisher: newest.Signed.Entry.Publisher, Price: newest.Price}
	systems := map[string]bool{}
	for _, release := range releases {
		entry := release.Signed.Entry
		if system := entry.OS + "/" + entry.Arch; systems[system] {
			continue
		} else {
			systems[system] = true
		}
		site, err := offers.SiteOf(entry)
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(app.IconUrl, "/") {
			app.IconUrl = site + app.IconUrl
		}
		if entry.Publisher != app.Publisher {
			return nil, fmt.Errorf("it has packages from %s and from %s", app.Publisher, entry.Publisher)
		}
		released, err := entry.Released()
		if err != nil {
			return nil, err
		}
		app.Packages = append(app.Packages, &listv1.AppPackage{Os: entry.OS, Arch: entry.Arch, Version: entry.Version, ReleasedAt: timestamppb.New(released),
			DownloadBytes: uint64(entry.Size), Sha256: entry.SHA256, EntryUrl: offers.EntryURL(site, entry.ID, entry.SHA256)})
	}
	sort.Slice(app.Packages, func(i, j int) bool {
		a, b := app.Packages[i], app.Packages[j]
		return a.Os+"/"+a.Arch < b.Os+"/"+b.Arch
	})
	return app, nil
}

// PublishedAppList returns the list that is served, signed and read.
func (s *CatalogService) PublishedAppList(ctx context.Context, bundle string) (*listv1.SignedAppList, *listv1.AppList, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT signed_list FROM app_lists WHERE bundle_key = $1 ORDER BY sequence DESC LIMIT 1`, bundle)
	if err != nil {
		return nil, nil, fmt.Errorf("read app list: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
		return nil, nil, ErrAppListEmpty
	}
	var encoded []byte
	if err := rows.Scan(&encoded); err != nil {
		return nil, nil, err
	}
	signed := &listv1.SignedAppList{}
	if err := proto.Unmarshal(encoded, signed); err != nil {
		return nil, nil, fmt.Errorf("read app list: %w", err)
	}
	list, err := offers.Decode(signed.GetList())
	return signed, list, err
}

// PublishAppList serves a signed list from now on. The signature must be the
// release key's, and the list must be what the records say at this moment.
func (s *CatalogService) PublishAppList(ctx context.Context, bundle string, signed *listv1.SignedAppList, publicKeyPEM []byte) (*listv1.AppList, error) {
	list, err := offers.Verify(signed, publicKeyPEM)
	if err != nil {
		return nil, err
	}
	served, current, err := s.PublishedAppList(ctx, bundle)
	if err != nil && !errors.Is(err, ErrAppListEmpty) {
		return nil, err
	}
	if proto.Equal(served, signed) {
		return list, nil
	}
	records, _, err := s.currentAppList(ctx, bundle)
	if err != nil {
		return nil, err
	}
	if list.GetSequence() != current.GetSequence()+1 || !sameOffer(list, records) {
		return nil, ErrAppListStale
	}
	encoded, err := proto.Marshal(signed)
	if err != nil {
		return nil, err
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO app_lists (bundle_key, sequence, signed_list) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, bundle, int64(list.GetSequence()), encoded)
	if err != nil {
		return nil, fmt.Errorf("save app list: %w", err)
	}
	if count, err := result.RowsAffected(); err != nil {
		return nil, err
	} else if count == 0 {
		return nil, ErrAppListStale
	}
	return list, nil
}
