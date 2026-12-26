package library

import "context"

// PeopleByHash identifies every named person on each matching asset.
// No labels or face coordinates leave the library.
func (r *SQLRepository) PeopleByHash(ctx context.Context, owner, digest string) (map[string][]string, error) {
	rows, err := r.read.QueryContext(ctx, `SELECT x.asset_id,x.subject_id
        FROM photo_asset_subject x JOIN photo_subject s ON s.id=x.subject_id
        JOIN photo_asset a ON a.id=x.asset_id JOIN photo_library l ON l.id=x.library_id
        WHERE a.sha256=? AND l.owner_key=? AND s.kind='person'`, digest, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	links := map[string][]string{}
	for rows.Next() {
		var asset, subject string
		if err := rows.Scan(&asset, &subject); err != nil {
			return nil, err
		}
		links[asset] = append(links[asset], subject)
	}
	return links, rows.Err()
}
