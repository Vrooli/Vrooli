// Package enroll validates the SSH public key for first boot. Bridge owns
// the connection, trust decision and enrollment.
package enroll

import (
	"fmt"
	"strings"
	"time"

	"compute-manager/internal/expiry"
	"golang.org/x/crypto/ssh"
)

// RenderFirstBoot accepts only the Bridge-owned public key and removes its
// optional comment before it enters provider-visible user data. The timer is
// active before the guest grants first access. Redelivery is idempotent.
func RenderFirstBoot(publicKey, fingerprint string, deadline time.Time) (string, error) {
	if deadline.IsZero() || len(publicKey) > 4096 || strings.ContainsAny(publicKey, "\r\n\x00") {
		return "", fmt.Errorf("invalid Bridge bootstrap inputs")
	}
	key, _, opts, rest, err := ssh.ParseAuthorizedKey([]byte(publicKey))
	if err != nil || key == nil || len(opts) > 0 || len(rest) > 0 || key.Type() != ssh.KeyAlgoED25519 || ssh.FingerprintSHA256(key) != fingerprint {
		return "", fmt.Errorf("invalid Bridge onboarding public key or fingerprint")
	}
	canonical := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	return fmt.Sprintf(`#!/bin/sh
set -eu
umask 077
cat > /etc/systemd/system/vrooli-expiry.service <<'EOF_SERVICE'
[Unit]
Description=Vrooli compute instance expiry shutdown

[Service]
Type=oneshot
ExecStart=/sbin/shutdown -h now
EOF_SERVICE
cat > /etc/systemd/system/vrooli-expiry.timer <<'EOF_TIMER'
%sEOF_TIMER
systemctl daemon-reload
systemctl enable --now vrooli-expiry.timer
systemctl is-active --quiet vrooli-expiry.timer
now=$(date -u +%%s)
case "$now" in ''|*[!0-9]*) exit 1 ;; esac
if [ "$now" -ge %d ]; then
  systemctl start vrooli-expiry.service
  exit 1
fi
install -d -m 0700 /root/.ssh
key='%s'
touch /root/.ssh/authorized_keys
chmod 0600 /root/.ssh/authorized_keys
grep -Fxq -- "$key" /root/.ssh/authorized_keys || printf '%%s\n' "$key" >> /root/.ssh/authorized_keys
`, expiry.RenderTimer(deadline), deadline.Unix(), canonical), nil
}
