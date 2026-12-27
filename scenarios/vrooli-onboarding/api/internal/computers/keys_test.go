package computers

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	keysv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/proto"
)

// A computer lists only the keys that its apps in use want. An app that is about
// to arrive is put away, so its key is asked for by address.
func TestAKeyOfAnotherComputerIsAskedForByItsAddress(t *testing.T) {
	key := Key{LogicalID: "v/post", Field: "token", Name: "Post"}
	for _, one := range []struct {
		name    string
		says    *keysv1.ListKeysResponse
		err     error
		has     bool
		refused bool
	}{
		{name: "stored", says: &keysv1.ListKeysResponse{Keys: []*keysv1.Key{{State: keysv1.KeyState_KEY_STATE_STORED}}}, has: true},
		{name: "stored, and its provider refused it", says: &keysv1.ListKeysResponse{Keys: []*keysv1.Key{{State: keysv1.KeyState_KEY_STATE_REFUSED}}}, has: true},
		{name: "missing", says: &keysv1.ListKeysResponse{Keys: []*keysv1.Key{{State: keysv1.KeyState_KEY_STATE_MISSING}}}},
		{name: "nothing there knows it", err: connect.NewError(connect.CodeNotFound, errors.New("there is no such key"))},
		{name: "its store is shut", says: &keysv1.ListKeysResponse{Trouble: "The key store is locked."}, refused: true},
		{name: "silent", err: connect.NewError(connect.CodeUnavailable, errors.New("it does not answer")), refused: true},
	} {
		t.Run(one.name, func(t *testing.T) {
			there := There{Target: attic, Ask: func(_ context.Context, target, _ string, request, answer proto.Message) error {
				asked := request.(*keysv1.ListKeysRequest)
				if target != attic || asked.GetLogicalId() != key.LogicalID || asked.GetField() != key.Field {
					t.Errorf("it asked %s for %v", target, asked)
				}
				if one.says != nil {
					proto.Merge(answer, one.says)
				}
				return one.err
			}}
			has, err := there.HasKey(t.Context(), key)
			if has != one.has || (err != nil) != one.refused {
				t.Errorf("has it: %v, %v", has, err)
			}
		})
	}
}

func TestOnlyKeysThatTheAppCannotDoWithoutCount(t *testing.T) {
	want := func(app string, required bool) []*libraryv1.Link {
		return []*libraryv1.Link{{Id: app, Required: required}}
	}
	keys, err := ReadKeys(&keysv1.ListKeysResponse{Keys: []*keysv1.Key{
		{LogicalId: "v/post", Field: "token", Name: "Post", WantedBy: want("notes", true)},
		{LogicalId: "v/map", Field: "key", Name: "Map", WantedBy: want("notes", false)},
		{LogicalId: "v/sky", Field: "key", Name: "Sky", WantedBy: want("mail", true)},
	}}, "notes")
	if err != nil || len(keys) != 1 || keys[0] != postKey {
		t.Errorf("it needs %v, %v", keys, err)
	}
}
