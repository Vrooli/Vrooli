package channelmanager

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Manual import is an observation of a public source. The reply hold and
// receipt never grant posting rights or establish a verified sale.
func TestWorkspaceInboxSourceAndReplyIsolation(t *testing.T) {
	h, _ := workspaceAPI(t, ":memory:", nil)
	imported := strings.Replace(published, `"id":1`, `"id":1,"external":true`, 1)
	callWorkspace(t, h, saveBody(0, imported, ""), 200)
	original := `{"id":4,"from":1,"n":"Reader","q":"What is this?","sourceURL":"https://www.linkedin.com/posts/launch-1?commentUrn=msg-1","conversationId":"workspace/post/1","identityId":"manual-account/0","provider":"linkedin","sourceId":"linkedin.com/posts/launch-1#comment/msg-1","importedAt":"2028-01-01T08:40:00Z","visibility":"public","origin":"operator_import"}`
	attempt := func(rev int, messages string, status int) {
		callWorkspace(t, h, saveBody(rev, imported, messages), status)
	}
	for _, change := range [][2]string{
		{"workspace/post/1", "workspace/post/2"}, {"manual-account/0", "another-publisher"}, {"launch-1?", "wrong-post?"}, {"public", "private"}, {"?commentUrn=msg-1", "?commentUrn=msg-1&commentUrn=msg-2"}, {"?commentUrn=msg-1", "?commentUrn=msg-1&auth=not-permitted"}, {"08:40:00", "09:30:00"}, {"operator_import", "provider_verified"},
	} {
		attempt(1, strings.Replace(original, change[0], change[1], 1), 422)
	}
	attempt(1, original, 200)
	other := strings.Replace(original, `"id":4`, `"id":5`, 1)
	dupe := strings.Replace(other, "?commentUrn", "?utm_medium=test&commentUrn", 1)
	attempt(2, dupe+","+original, 422)
	attempt(2, original+","+dupe, 422)
	attempt(2, strings.Replace(original, "Reader", "Someone else", 1), 422)
	attempt(2, strings.Replace(original, "What is this?", "Edited", 1), 422)
	next := strings.ReplaceAll(other, "msg-1", "msg-2")
	attempt(2, next+","+original, 200)
	update := func(raw, fields string) string { return strings.TrimSuffix(raw, "}") + "," + fields + "}" }
	draft := update(original, `"draft":"Watch this."`)
	attempt(3, draft+","+next, 200)
	hold := update(draft, `"handoffAt":"2028-01-01T08:44:00Z"`)
	attempt(4, next+","+hold, 403)
	h = browserOperatorFixture(h)
	attempt(4, next+","+strings.Replace(hold, "08:44:00", "08:39:59", 1), 422)
	attempt(4, next+","+hold, 200)
	attempt(4, next+","+hold, 409)
	attempt(5, draft+","+next, 422)
	attempt(5, strings.Replace(hold, "Watch this.", "Substitute", 1)+","+next, 422)
	report := update(original, `"handoffAt":"2028-01-01T08:44:00Z","sent":"Watch this.","recordedAt":"2028-01-01T08:48:00Z","done":true,"receipt":"https://linkedin.com/posts/launch-1?commentUrn=owner-4"`)
	attempt(5, strings.Replace(report, "owner-4", "msg-2", 1)+","+next, 422)
	attempt(5, strings.Replace(report, "Watch this.", "Substitute", 1)+","+next, 422)
	attempt(5, report+","+next, 200)
	attempt(6, next+","+report, 200)
	attempt(7, strings.Replace(report, "Watch this.", "Late edit", 1)+","+next, 422)
	attempt(7, next, 422)
	require.JSONEq(t, saveBody(7, imported, next+","+report), callWorkspace(t, h, "", 200))
}

func TestCommentLocatorsPreserveParentAndIdentity(t *testing.T) {
	yt := workspaceAccount{P: "YouTube"}
	parent := "https://youtu.be/original"
	require.Equal(t, "youtube.com/original#comment/m-1", commentKey("https://www.youtube.com/watch?lc=m-1&v=original", yt, parent, false))
	require.Empty(t, commentKey("https://youtu.be/repost?lc=m-1", yt, parent, false))
	require.Empty(t, commentKey("https://youtu.be/original?lc=m-1&lc=m-2", yt, parent, false))
	x := workspaceAccount{P: "X", H: "@brand"}
	parent = "https://x.com/brand/status/10"
	require.Equal(t, "x.com/11", commentKey("https://x.com/reader/status/11", x, parent, false))
	require.Empty(t, commentKey("https://x.com/reader/status/11", x, parent, true))
	require.Equal(t, "x.com/12", commentKey("https://x.com/brand/status/12", x, parent, true))
}
