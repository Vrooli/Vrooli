// Package enroll writes the start-up script of a rented server. It gives only
// Bridge's public key first access. Bridge owns the connection from there.
package enroll

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

// The files that come home from a rented computer are the ones in its Bridge
// agent's own folder. FilesFolder is where a person finds that in the home
// folder.
const (
	FilesFolder = "Files"
	agentFiles  = ".local/state/vrooli-bridge-agent/files"
)

// FirstBoot accepts only Bridge's own public key and leaves out its optional
// comment, because the provider can read this script. Running it again changes
// nothing.
func FirstBoot(publicKey, fingerprint string) (string, error) {
	if len(publicKey) > 4096 || strings.ContainsAny(publicKey, "\r\n\x00") {
		return "", errors.New("invalid Bridge onboarding public key")
	}
	key, _, opts, rest, err := ssh.ParseAuthorizedKey([]byte(publicKey))
	if err != nil || key == nil || len(opts) > 0 || len(rest) > 0 || key.Type() != ssh.KeyAlgoED25519 || ssh.FingerprintSHA256(key) != fingerprint {
		return "", errors.New("invalid Bridge onboarding public key or fingerprint")
	}
	canonical := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	return fmt.Sprintf(`#!/bin/sh
set -eu
umask 077
install -d -m 0700 /root/.ssh
key='%[1]s'
touch /root/.ssh/authorized_keys
chmod 0600 /root/.ssh/authorized_keys
grep -Fxq -- "$key" /root/.ssh/authorized_keys || printf '%%s\n' "$key" >> /root/.ssh/authorized_keys
mkdir -p '/root/%[2]s'
[ -e '/root/%[3]s' ] || [ -L '/root/%[3]s' ] || ln -s '/root/%[2]s' '/root/%[3]s'
`, canonical, agentFiles, FilesFolder), nil
}
