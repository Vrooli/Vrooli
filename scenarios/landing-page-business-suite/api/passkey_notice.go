package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"html"
	"net/url"

	"landing-page-business-suite-api/internal/accountsecurity"
	"landing-page-business-suite-api/internal/adminsecurity"
	"landing-page-business-suite-api/internal/emaildelivery"
	"landing-page-business-suite-api/internal/logx"
	"landing-page-business-suite-api/internal/passkeys"
)

func newPasskeyCredentials(db passkeys.CredentialStore, mail *EmailService, publicURL string) *passkeys.Credentials {
	repo := &passkeys.Credentials{CredentialRepository: passkeys.CredentialRepository{DB: db}}
	if mail.mailer != nil {
		repo.Enqueue = func(ctx context.Context, tx *sql.Tx, change passkeys.Change) error {
			return emaildelivery.EnqueueTx(ctx, tx, passkeyNotice(change, mail.senderIdentity(), publicURL))
		}
	} else {
		// Development has no outbox worker. Keep delivery outside the transaction.
		repo.AfterCommit = func(ctx context.Context, change passkeys.Change) {
			msg := passkeyNotice(change, mail.senderIdentity(), publicURL)
			_, err := mail.sendViaSendGridCategory(ctx, msg.Recipient, msg.Subject, msg.TextBody, msg.HTMLBody, "", "lpbs-auth")
			if err != nil {
				logx.Error("passkey_notice_failed", map[string]interface{}{"reason": "development_delivery"})
			}
		}
	}
	return repo
}

func passkeyNotice(change passkeys.Change, sender, publicURL string) emaildelivery.Message {
	action := "added"
	subject := "A passkey was added to your account"
	detail := "You can now use this passkey to sign in. If you didn’t add it, remove it and sign out other devices."
	if change.Removed {
		action = "removed"
		subject = "A passkey was removed from your account"
		detail = "This passkey can no longer sign you in. If you didn’t remove it, review your saved passkeys and sign out other devices."
	}
	text, body := securityNoticeBody(subject, detail, publicURL)
	return emaildelivery.Message{DedupeKey: "passkey:" + change.ID + ":" + action, Purpose: emaildelivery.PurposePasskey, Recipient: change.Recipient, Sender: sender, Subject: subject, TextBody: text, HTMLBody: body, TemplateRef: "passkey.notice", Priority: 60}
}

func providerLinkNotice(mail *EmailService, publicURL string) accountsecurity.LinkNotice {
	if mail == nil || mail.mailer == nil {
		return nil
	}
	return func(ctx context.Context, tx *sql.Tx, change accountsecurity.ProviderChange) error {
		subject, template := "A new sign-in method was linked to your account", "provider.linked"
		if change.Removed {
			subject, template = "A sign-in method was removed from your account", "provider.removed"
		}
		text, body := securityNoticeBody(subject, "If you didn’t make this change, sign out other devices and contact support immediately.", publicURL)
		return emaildelivery.EnqueueTx(ctx, tx, emaildelivery.Message{
			DedupeKey: "provider-link:" + rand.Text(), Purpose: emaildelivery.PurposeSecurity, Recipient: change.Recipient,
			Sender: mail.senderIdentity(), Subject: subject, TextBody: text, HTMLBody: body, TemplateRef: template, Priority: 60,
		})
	}
}

func securityNoticeBody(subject, detail, publicURL string) (string, string) {
	text := subject + "\n\n" + detail
	body := "<p>" + subject + "</p><p>" + detail + "</p>"
	if base, err := url.Parse(publicURL); err == nil && base.Scheme == "https" && base.Hostname() != "" && base.User == nil {
		link := base.ResolveReference(&url.URL{Path: "/account/security"}).String()
		text += "\n\nReview account security: " + link
		body += `<p><a href="` + html.EscapeString(link) + `">Review account security</a></p>`
	} else {
		text += "\n\nOpen Security in your account settings."
		body += "<p>Open Security in your account settings.</p>"
	}
	return text, body
}

func newAdminPasskeyCredentials(db passkeys.CredentialStore, mail *EmailService) *passkeys.AdminCredentials {
	repo := &passkeys.AdminCredentials{CredentialRepository: passkeys.CredentialRepository{DB: db}}
	notice := func(change passkeys.Change) adminsecurity.Notice {
		kind := adminsecurity.PasskeyAdded
		if change.Removed {
			kind = adminsecurity.PasskeyRemoved
		}
		return adminsecurity.NoticeFor(kind, change.ID)
	}
	if mail != nil && mail.mailer != nil {
		repo.Enqueue = func(ctx context.Context, tx *sql.Tx, change passkeys.Change) error {
			msg, err := mail.adminSecurityMessage(change.Recipient, notice(change))
			if err != nil {
				return err
			}
			return emaildelivery.EnqueueTx(ctx, tx, msg)
		}
	} else {
		repo.AfterCommit = func(ctx context.Context, change passkeys.Change) {
			if err := mail.SendSecurityNotification(ctx, change.Recipient, notice(change)); err != nil {
				logx.Error("admin_passkey_notice_failed", map[string]interface{}{"reason": "development_delivery"})
			}
		}
	}
	return repo
}
