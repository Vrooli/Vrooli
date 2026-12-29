package domains

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type xArchive struct {
	owner, handle string
	pages         [][]json.RawMessage
}

var tweetFile = regexp.MustCompile(`^data/(tweets?)(?:-part([1-9][0-9]*))?\.js$`)
var archiveWrapper = regexp.MustCompile(`^window\.YTD\.(account|tweets?)\.part([0-9]+)\s*=\s*`)
var badArchive = errors.New("choose an exported X ZIP with data/account.js and data/tweets.js, up to 96 MiB of post data")

// Open only approved entries. In particular never extract the archive to
// disk and never interpret executable code, HTML, contacts or messages.
func archiveJSON(f *zip.File, name, part string, maxBytes int64) ([]byte, error) {
	if !f.Mode().IsRegular() || f.UncompressedSize64 > uint64(maxBytes) {
		return nil, badArchive
	}
	r, err := f.Open()
	if err != nil {
		return nil, badArchive
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil || int64(len(raw)) > maxBytes {
		return nil, badArchive
	}
	raw = bytes.TrimSpace(raw)
	m := archiveWrapper.FindSubmatch(raw)
	if len(m) != 3 || string(m[1]) != name || string(m[2]) != part {
		return nil, badArchive
	}
	return bytes.TrimSuffix(bytes.TrimSpace(raw[len(m[0]):]), []byte(";")), nil
}

func readXArchive(path string) (xArchive, error) {
	var x xArchive
	z, err := zip.OpenReader(path)
	if err != nil {
		return x, badArchive
	}
	defer z.Close()

	files, account, err := archiveFiles(z.File)
	if err != nil {
		return x, err
	}
	if err := x.identify(account); err != nil {
		return x, err
	}
	if err := x.readPages(files); err != nil {
		return x, err
	}
	return x, nil
}

func archiveFiles(entries []*zip.File) ([]*zip.File, *zip.File, error) {
	var files []*zip.File
	var account *zip.File
	for _, f := range entries {
		if f.Name == "data/account.js" {
			if account != nil {
				return nil, nil, badArchive
			}
			account = f
		} else if tweetFile.MatchString(f.Name) {
			files = append(files, f)
		}
	}
	if account == nil || len(files) == 0 || len(files) > 256 {
		return nil, nil, badArchive
	}
	sort.Slice(files, func(i, j int) bool {
		a, b := files[i].Name, files[j].Name
		if len(a) != len(b) {
			return len(a) < len(b)
		}
		return a < b
	})

	return files, account, nil
}

func (x *xArchive) identify(account *zip.File) error {
	raw, err := archiveJSON(account, "account", "0", 1<<20)
	var ids []struct {
		Account struct{ AccountID, Username string }
	}
	if err != nil || json.Unmarshal(raw, &ids) != nil || len(ids) != 1 {
		return badArchive
	}
	x.owner, x.handle = ids[0].Account.AccountID, strings.ToLower(ids[0].Account.Username)

	return nil
}

type archiveRow struct {
	Tweet map[string]json.RawMessage `json:"tweet"`
}

func (x *xArchive) readPages(files []*zip.File) error {
	remain := int64(96 << 20)
	size := 0
	for i, f := range files {
		rows, err := readTweetPart(i, f, remain)
		if err != nil {
			return err
		}
		remain -= int64(f.UncompressedSize64)
		for _, row := range rows {
			encoded, err := redactTweet(row.Tweet)
			if err != nil {
				return err
			}
			size, err = x.appendRow(encoded, size)
			if err != nil {
				return err
			}
		}
	}
	if len(x.pages) == 0 {
		return badArchive
	}
	return nil
}

func readTweetPart(i int, f *zip.File, remain int64) ([]archiveRow, error) {
	match := tweetFile.FindStringSubmatch(f.Name)
	if i == 0 && match[2] != "" || i > 0 && match[2] != strconv.Itoa(i) {
		return nil, badArchive
	}
	raw, err := archiveJSON(f, match[1], strconv.Itoa(i), remain)
	if err != nil {
		return nil, err
	}

	var rows []archiveRow
	if json.Unmarshal(raw, &rows) != nil {
		return nil, badArchive
	}
	return rows, nil
}

func (x *xArchive) appendRow(encoded []byte, size int) (int, error) {
	if len(x.pages) == 0 || len(x.pages[len(x.pages)-1]) == 500 || size+len(encoded) > 900000 {
		if len(x.pages) == 256 {
			return 0, badArchive
		}
		x.pages = append(x.pages, nil)
		size = 0
	}
	n := len(x.pages) - 1
	x.pages[n] = append(x.pages[n], encoded)

	return size + len(encoded) + 1, nil
}

type tweetFields = map[string]json.RawMessage

func redactTweet(t tweetFields) ([]byte, error) {
	if t == nil || t["messageCreate"] != nil || t["direct_message"] != nil || t["recipient_id"] != nil {
		return nil, badArchive
	}

	keep := publicFields(t)
	if err := retainAuthor(t, keep); err != nil {
		return nil, err
	}
	if err := markQuotedLinks(t, keep); err != nil {
		return nil, err
	}
	stripRestrictedText(keep)
	encoded, err := json.Marshal(map[string]any{"tweet": keep})
	if err != nil || len(encoded) > 900000 {
		return nil, badArchive
	}

	return encoded, nil
}

func publicFields(t tweetFields) tweetFields {
	// Discard all surrounding account data and nested third-party content.
	keep := map[string]json.RawMessage{}
	for _, k := range strings.Fields("id id_str author_id author_id_str user_id user_id_str full_text created_at in_reply_to_status_id_str in_reply_to_status_id in_reply_to_user_id_str conversation_id_str conversation_id truncated protected private possibly_sensitive is_quote_status coauthor display_text_range") {
		if v := t[k]; v != nil {
			keep[k] = v
		}
	}
	for _, k := range strings.Fields("retweeted_status retweeted_status_id retweeted_status_id_str quoted_status quoted_status_id quoted_status_id_str coauthors note_tweet") {
		if v := t[k]; v != nil && string(v) != "null" {
			keep[k] = json.RawMessage("true")
		}
	}

	return keep
}

func retainAuthor(t, keep tweetFields) error {
	if v := t["user"]; v != nil {
		var user map[string]json.RawMessage
		if json.Unmarshal(v, &user) != nil {
			return badArchive
		}
		for k := range user {
			if k != "id" && k != "id_str" && k != "screen_name" && k != "protected" {
				delete(user, k)
			}
		}
		keep["user"], _ = json.Marshal(user)
	}

	return nil
}

func markQuotedLinks(t, keep tweetFields) error {
	if v := t["entities"]; v != nil {
		var links struct {
			URLs []struct {
				Expanded string `json:"expanded_url"`
			}
		}
		if json.Unmarshal(v, &links) != nil {
			return badArchive
		}
		for _, link := range links.URLs {
			if strings.Contains(strings.ToLower(link.Expanded), "/status/") {
				keep["is_quote_status"] = json.RawMessage("true")
			}
		}
	}

	return nil
}

func stripRestrictedText(keep tweetFields) {
	for _, key := range strings.Fields("private protected truncated possibly_sensitive is_quote_status coauthor coauthors note_tweet retweeted_status retweeted_status_id retweeted_status_id_str quoted_status quoted_status_id quoted_status_id_str") {
		switch string(keep[key]) {
		case "", "null", "false", "0", `"false"`, `"0"`:
			continue
		}
		delete(keep, "full_text")
	}
}

type archiveCheckpoint struct {
	ID, Mode, Status, AuthorID, Publication string
	Revision, Pages, PageLimit              int
}

func (x xArchive) resume(state archiveCheckpoint, rev string) error {
	if state.Mode != "xArchive" || state.Status != "partial" || state.AuthorID != x.owner || state.Publication != x.handle || state.PageLimit != len(x.pages) || strconv.Itoa(state.Revision) != rev || state.Pages < 0 || state.Pages >= state.PageLimit {
		return errors.New("check the archive and latest collection status before resuming")
	}
	return nil
}

func (x xArchive) start(path string, body map[string]any, rev string, send trainingSend) (archiveCheckpoint, error) {
	var state archiveCheckpoint
	if strings.HasSuffix(path, "/resume") {
		data, err := send("GET", strings.TrimSuffix(path, "/resume"), nil, "")
		if err != nil {
			return state, err
		}
		if json.Unmarshal(data, &state) != nil {
			return state, errors.New("invalid archive checkpoint")
		}
		return state, x.resume(state, rev)
	}
	if body["authorId"] != x.owner {
		return state, errors.New("the confirmed numeric authorId must match the X archive account")
	}
	body["mode"] = "xArchive"
	body["pageLimit"] = len(x.pages)
	return state, nil
}

func (s *archiveCheckpoint) advance(data []byte, next int) error {
	var state archiveCheckpoint
	if json.Unmarshal(data, &state) != nil || !modelID.MatchString(state.ID) || state.Pages != next {
		return errors.New("invalid archive checkpoint")
	}
	*s = state
	return nil
}

func collectXArchive(file, path string, body map[string]any, rev *string, send trainingSend) error {
	x, err := readXArchive(file)
	if err != nil {
		return err
	}
	state, err := x.start(path, body, *rev, send)
	if err != nil {
		return err
	}
	for n := state.Pages; n < len(x.pages); n++ {
		if n != 0 {
			body = map[string]any{}
		}
		body["accountId"], body["publication"], body["rows"] = x.owner, x.handle, x.pages[n]
		data, err := send("POST", path, body, fmt.Sprintf(".x%d", n))
		if err != nil {
			if state.ID != "" {
				return fmt.Errorf("check prose-studio corpus collection status %s before resuming: %w", state.ID, err)
			}
			return err
		}

		if err := state.advance(data, n+1); err != nil {
			return err
		}
		if state.Status != "partial" || state.Pages == len(x.pages) {
			fmt.Println(string(data))
			return nil
		}
		path = "/models/collections/" + state.ID + "/resume"
		*rev = strconv.Itoa(state.Revision)
	}
	return errors.New("no pages to process")
}
