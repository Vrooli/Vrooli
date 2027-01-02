package channelmanager

import (
	core "channel-manager/internal/channelmanager"
	"channel-manager/internal/operator"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// A workspace revision commits the imported page, its observation and any
// reviewed replies together. Capture is operator supplied, never provider proof.
type workspaceMessage struct {
	ID, From                                              int64
	N, Q, SourceURL, SourceID, ConversationID, ImportedAt string
	IdentityID, Provider, Visibility, Origin, ReadingRef  string
	Draft, HandoffAt, Sent, Receipt, RecordedAt           string
	Done                                                  bool
}

var commentID = regexp.MustCompile("^[A-Za-z0-9._:@(),-]{1,256}$")

// Ignore tracking in the locator and keep the comment ID that distinguishes
// replies sharing the same parent URL. X reply links do not expose a parent,
// so the link is only evidence of the operator's explicit association.
func commentKey(raw string, a workspaceAccount, parent string, outgoing bool) string {
	u, ok := httpsURL(raw)
	if !ok || len(raw) > 2048 || u.Fragment != "" {
		return ""
	}
	params, ok := commentParameters(u.RawQuery)
	if !ok {
		return ""
	}
	original := receiptKey(parent, a, true)
	if original == "" {
		return ""
	}
	if a.P == "X" && !outgoing {
		a.H = strings.Split(strings.TrimPrefix(u.Path, "/"), "/")[0]
	}
	candidate := receiptKey(raw, a, true)
	if candidate == "" {
		return ""
	}
	return resolveComment(a, original, candidate, params)
}

func resolveComment(a workspaceAccount, original, candidate string, params url.Values) string {
	field := map[string]string{"YouTube": "lc", "LinkedIn": "commentUrn", "Instagram": "comment_id", "Website": "comment_id"}[a.P]
	if field != "" {
		id := params.Get(field)
		if candidate != original || !commentID.MatchString(id) {
			return ""
		}
		return original + "#comment/" + id
	}
	if candidate == original {
		return ""
	}
	return candidate
}

func commentParameters(raw string) (url.Values, bool) {
	params, err := url.ParseQuery(raw)
	if err != nil {
		return nil, false
	}
	for key, v := range params {
		if len(v) != 1 {
			return nil, false
		}
		switch key {
		case "v", "lc", "commentUrn", "comment_id", "s", "t", "si", "feature", "trk":
		default:
			if !strings.HasPrefix(key, "utm_") {
				return nil, false
			}
		}
	}
	return params, true
}
func (m workspaceMessage) source() workspaceMessage {
	m.Draft, m.HandoffAt, m.Sent, m.Receipt, m.RecordedAt, m.Done = "", "", "", "", "", false
	return m
}

func (doc workspaceDocument) messages(old workspaceDocument, posts map[int64]workspacePost, seen receipts, now time.Time) error {
	prior := old.messageMap()
	keys := old.commentKeys(posts)
	sources, ids := receipts{}, map[int64]bool{}
	for _, m := range doc.S.Msgs {
		p := posts[m.From]
		if ids[m.ID] || !m.validParent(p) {
			return errors.New("Each conversation needs a unique ID, sender, question and published post.")
		}
		ids[m.ID] = true
		prev := prior[m.ID]
		account := doc.S.Accounts[p.A]
		key, err := m.publicSource(prev, account, p, now)
		if err != nil {
			return err
		}
		if err := sources.addComment(key, prev.ID == 0, m.SourceID != "", keys, seen); err != nil {
			return err
		}
		if err := m.validateReply(prev, account, p, doc.S.Paused, seen, now); err != nil {
			return err
		}
		delete(prior, m.ID)
	}
	return sources.checkRetained(prior, seen)
}

func (m workspaceMessage) validParent(p workspacePost) bool {
	return m.ID > 0 && m.ID <= 9007199254740991 && p.St == "Published" && strings.TrimSpace(m.N) != "" && strings.TrimSpace(m.Q) != ""
}

func (doc workspaceDocument) messageMap() map[int64]workspaceMessage {
	prior := make(map[int64]workspaceMessage, len(doc.S.Msgs))
	for _, m := range doc.S.Msgs {
		prior[m.ID] = m
	}
	return prior
}

func (doc workspaceDocument) commentKeys(posts map[int64]workspacePost) receipts {
	priorKeys := receipts{}
	for _, old := range doc.S.Msgs {
		parent, ok := posts[old.From]
		if !ok {
			continue
		}
		key := commentKey(old.SourceURL, doc.S.Accounts[parent.A], parent.Receipt, false)
		if key != "" {
			priorKeys[key] = true
		}
	}
	return priorKeys
}

func (m workspaceMessage) publicSource(prev workspaceMessage, a workspaceAccount, p workspacePost, now time.Time) (string, error) {
	if prev.ID != 0 && prev.source() != m.source() {
		return "", errors.New("Retain the original sender, message and source.")
	}
	key := commentKey(m.SourceURL, a, p.Receipt, false)
	if prev.ID == 0 {
		if err := m.validateImport(a, p, key, now); err != nil {
			return "", err
		}
	}
	return cmp.Or(key, m.SourceURL), nil
}

// Keep historical unmatched rows readable. New rows must have a fresh
// locator even if they are inserted before an old row in a reordered page.
func (sources receipts) addComment(key string, fresh, identified bool, prior, seen receipts) error {
	if key == "" {
		return nil
	}
	if fresh && prior[key] || sources[key] && (fresh || identified) || seen[key] {
		return errors.New("This reply or public link has already been recorded.")
	}
	sources[key] = true
	return nil
}
func (sources receipts) checkRetained(prior map[int64]workspaceMessage, seen receipts) error {
	for _, old := range prior {
		if old.Sent != "" || old.HandoffAt != "" || old.SourceID != "" {
			return errors.New("Retain the original conversation and any pending reply.")
		}
	}
	for source := range sources {
		if seen[source] {
			return errors.New("A reply receipt cannot be an imported message.")
		}
	}
	return nil
}

func (m workspaceMessage) validateImport(a workspaceAccount, p workspacePost, key string, now time.Time) error {
	if err := m.validateObservationTime(p, now); err != nil {
		return err
	}
	if !m.matchesThread(p, a, key) {
		return errors.New("Use the exact public comment link from the selected account and post.")
	}
	if m.Origin != "operator_import" && m.Origin != "operator_reviewed_reading" || (m.Origin == "operator_reviewed_reading") != (m.ReadingRef != "") || len(m.ReadingRef) > 180 || m.HandoffAt != "" || m.Sent != "" || m.hasReceipt() {
		return errors.New("Import the original observation before reviewing a reply.")
	}
	return nil
}

func (m workspaceMessage) matchesThread(p workspacePost, a workspaceAccount, key string) bool {
	thread := p.ReleaseID
	if thread == "" {
		thread = fmt.Sprintf("workspace/post/%d", p.ID)
	}
	identity := a.IdentityID
	if identity == "" {
		identity = fmt.Sprintf("manual-account/%d", p.A)
	}
	return key != "" && m.SourceID == key && m.Provider == platformID(a.P) && m.ConversationID == thread && m.IdentityID == identity && m.Visibility == "public"
}
func (m workspaceMessage) validateObservationTime(p workspacePost, now time.Time) error {
	at, err := time.Parse(time.RFC3339Nano, m.ImportedAt)
	if err != nil || at.After(now.Add(time.Minute)) || at.IsZero() || len(m.Q) > 16000 || len(m.N) > 480 {
		return errors.New("Confirm the public comment and observation time.")
	}
	if p.PublishedAt != "" {
		published, err := time.Parse(time.RFC3339Nano, p.PublishedAt)
		if err != nil || at.Before(published) {
			return errors.New("The observation predates the original publication.")
		}
	}
	return nil
}

func (m workspaceMessage) validateReply(previous workspaceMessage, a workspaceAccount, p workspacePost, paused bool, seen receipts, now time.Time) error {
	if err := m.keepReply(previous); err != nil {
		return err
	}
	if m.HandoffAt != "" && previous.HandoffAt == "" {
		if err := m.beginReply(previous, a, paused, now); err != nil {
			return err
		}
	}
	if m.Sent == "" {
		return nil
	}
	if previous.Sent == "" && !m.matchesReply(previous, now) {
		return errors.New("Record the exact reviewed reply and original handoff.")
	}
	return m.recordReply(a, p, seen)
}

func (m workspaceMessage) hasReceipt() bool { return m.Receipt != "" || m.RecordedAt != "" }

func (m workspaceMessage) keepReply(previous workspaceMessage) error {
	if previous.Sent != "" && previous != m {
		return errors.New("Recorded replies cannot be changed.")
	}
	if previous.HandoffAt != "" && (m.HandoffAt != previous.HandoffAt || m.Sent == "" && (m.Draft != previous.Draft || m.Done)) {
		return errors.New("Check the original attempt before changing the reply.")
	}
	if m.Sent == "" && m.hasReceipt() {
		return errors.New("A reply receipt must include the posted text.")
	}
	return nil
}

func between(start, recorded string, now time.Time) bool {
	first, err := time.Parse(time.RFC3339Nano, start)
	if err != nil {
		return false
	}
	at, err := time.Parse(time.RFC3339Nano, recorded)
	return err == nil && !at.Before(first) && !at.After(now.Add(time.Minute))
}

func (m workspaceMessage) beginReply(prev workspaceMessage, a workspaceAccount, paused bool, now time.Time) error {
	if m.IdentityID != a.IdentityID && a.IdentityID != "" {
		return errors.New("Original publisher changed. Keep this item private.")
	}
	if paused || a.Mode != "Ready" || !m.savedReply(prev) || !between(m.ImportedAt, m.HandoffAt, now) {
		return errors.New("Review the saved reply on an active public conversation first.")
	}
	return nil
}

func (m workspaceMessage) savedReply(prev workspaceMessage) bool {
	return prev.ID != 0 && m.SourceID != "" && m.Visibility == "public" && m.Draft == prev.Draft && strings.TrimSpace(m.Draft) != "" && !m.Done
}

func (m workspaceMessage) matchesReply(prev workspaceMessage, now time.Time) bool {
	return prev.Draft == m.Sent && m.Draft == "" && m.Done && between(prev.HandoffAt, m.RecordedAt, now)
}

func (m workspaceMessage) recordReply(a workspaceAccount, p workspacePost, seen receipts) error {
	if m.SourceID == "" {
		return seen.record(m.Receipt, a, false)
	}
	key := commentKey(m.Receipt, a, p.Receipt, true)
	if key == "" || seen[key] {
		return errors.New("Supply a new public reply link for the original account and post.")
	}
	seen[key] = true
	return nil
}

// Starting a manual reply is a separate human decision over a saved public
// observation. It confers no provider grant. A later report can still record
// an existing outcome after disconnection, without reopening the handoff.
func (h *api) replyGuard(ctx context.Context, before, after workspaceDocument) (*core.Service, error) {
	changed, err := after.changedReply(before.messageMap())
	if err != nil || changed == nil {
		return nil, err
	}

	if !operator.Verified(ctx) {
		return nil, errors.New("Open the original conversation as its owner.")
	}
	if changed.Sent != "" {
		return nil, nil
	}
	for _, p := range before.S.Posts {
		if p.ID != changed.From {
			continue
		}
		a := before.S.Accounts[p.A]
		if before.S.Paused || a.Mode != "Ready" {
			return nil, errors.New("Resume the account before reviewing a reply.")
		}
		if a.IdentityID == "" {
			return nil, nil
		}
		return h.checkReplyPublisher(ctx, a)
	}
	return nil, errors.New("The original post is missing.")
}

func (h *api) checkReplyPublisher(ctx context.Context, a workspaceAccount) (*core.Service, error) {
	s, err := h.readLedger(ctx)
	if err != nil {
		return nil, errors.New("Check the original publisher before replying.")
	}
	i := s.Identities[a.IdentityID]
	if !a.boundTo(i) || i.Binding.Disconnected || !h.clock.Now().Before(i.Binding.ExpiresAt) || i.Status != "active" || i.Lifecycle == "retired" {
		return nil, errors.New("Verify current access to the original publisher first.")
	}
	return s, nil
}

func (after workspaceDocument) changedReply(prior map[int64]workspaceMessage) (*workspaceMessage, error) {
	var changed *workspaceMessage
	for _, m := range after.S.Msgs {
		prev := prior[m.ID]
		if m.HandoffAt == prev.HandoffAt && m.Sent == prev.Sent {
			continue
		}
		if changed != nil {
			return nil, errors.New("Review one public reply at a time.")
		}
		changed = &m
	}
	return changed, nil
}
