package planning

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/vrooli/api-core/timerequests"
	authority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

const app = "seo-optimizer"

var planner = timerequests.NewClient(app, authority.ServiceCredential(timerequests.CredentialIdentity(app), timerequests.CredentialField))

func request(id string, t Task) timerequests.Request {
	return timerequests.Request{ExternalID: id, SourceRevision: fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s/%d/%s", t.Day, t.Min, t.Title)))), Title: t.Title, Kind: "page_review", Minutes: t.Min, DueDate: t.Day, AskFirst: true, OpenURL: "/#Planner"}
}

func (o Owners) review(ctx context.Context, action, id string, t Task) (timerequests.View, error) {
	switch action {
	case "reserve":
		return o.Planner.Upsert(ctx, request(id, t))
	case "withdraw":
		return o.Planner.Withdraw(ctx, id)
	default:
		return o.Planner.Get(ctx, id)
	}
}
