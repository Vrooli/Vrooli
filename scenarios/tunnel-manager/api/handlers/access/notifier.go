package access

import (
	"context"

	"github.com/vrooli/api-core/hubsender"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"

	internalaccess "tunnel-manager/internal/access"
)

// hubNotifier sends through Notification Hub, which reaches the person's
// devices by its own ways out and not through this tunnel.
type hubNotifier struct{ client *hubsender.Client }

func newHubNotifier() hubNotifier {
	const source = "tunnel-manager"
	return hubNotifier{hubsender.NewClient(source, func(context.Context) (string, error) {
		authority, err := credentialauthority.Default()
		if err != nil {
			return "", err
		}
		return authority.Resolve(credentialauthority.Identity(hubsender.CredentialIdentity(source)), hubsender.CredentialField)
	})}
}

func (h hubNotifier) Send(ctx context.Context, n internalaccess.Notice) error {
	return h.client.Send(ctx, hubsender.Notice{
		Title: n.Title, Body: n.Body, Urgency: n.Urgency, SensitivityLabel: "private", IdempotencyKey: "access-" + n.ID,
	})
}
