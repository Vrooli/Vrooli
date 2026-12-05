package securestore

import (
	"crypto/subtle"
	"fmt"
	"strings"
)

// tpm2PCRPolicy is the PCR set the host-bound wrap binds to, and it is
// deliberately empty. Passing the flag explicitly is the point: systemd-creds
// binds to PCR 7 when it is omitted.
//
// PCR 7 measures Secure Boot policy — the signature databases, their revocation
// list, and the certificate that signed the running bootloader. Distributions
// ship dbx revocation updates through fwupd as ordinary security updates, and
// any of them changes PCR 7. A wrap bound to it stops opening after a routine
// update, with no failed action to attribute it to: the operator simply finds
// themselves typing a passphrase at boot again, which is the exact outcome this
// provider exists to remove. A mechanism that silently reverts to the thing it
// replaced is worse than one that was never installed, because the operator
// stops checking.
//
// Binding to no PCRs makes the wrap mean "this TPM, on this machine". What is
// given up is resistance to someone with physical possession who boots another
// OS on the same board. What is kept is resistance to theft of the disk, the
// store file, or a backup containing it — and the store file is designed to
// travel in backups, so that is the threat this key actually faces. It is also
// the same guarantee the macOS Keychain and Windows DPAPI wraps give, which
// keeps one promise across the three platforms instead of three different ones.
//
// An operator who wants PCR binding has a stronger option than this flag: seal
// the whole disk with systemd-cryptenroll, where a broken policy fails at boot
// in front of a human rather than silently at first credential read.
const tpm2PCRPolicy = ""

func (provider hostBoundProvider) encrypt(mode string, plaintext []byte) ([]byte, error) {
	args := []string{
		"encrypt",
		"--name=" + systemdCredsName,
		"--with-key=" + mode,
	}
	if mode == hostBoundTPM2Mode {
		args = append(args, "--tpm2-pcrs="+tpm2PCRPolicy)
	}
	return provider.run(append(args, "-", "-"), plaintext)
}

func (provider hostBoundProvider) decrypt(ciphertext []byte) ([]byte, error) {
	return provider.run([]string{
		"decrypt",
		"--name=" + systemdCredsName,
		"-", "-",
	}, ciphertext)
}

// Available proves the provider works rather than assuming it from the presence
// of a binary. A full encrypt-then-decrypt cycle over a throwaway value is the
// only honest test: on this host the binary exists, /dev/tpm0 exists, and an
// unprivileged process still cannot use either the TPM resource manager or the
// root-owned host secret.
func (provider hostBoundProvider) Available() (string, error) {
	keyStore, _, err := provider.probe()
	return keyStore, err
}

// probe returns the strongest working key mode and the round-trip proof.
func (provider hostBoundProvider) probe() (string, string, error) {
	const canary = "vrooli-host-bound-probe"
	var reasons []string
	for _, mode := range hostBoundKeyModes {
		sealed, err := provider.encrypt(mode.flag, []byte(canary))
		if err != nil {
			reasons = append(reasons, mode.flag+": "+conciseReason(err))
			continue
		}
		opened, err := provider.decrypt(sealed)
		if err != nil {
			reasons = append(reasons, mode.flag+": "+conciseReason(err))
			continue
		}
		if subtle.ConstantTimeCompare(opened, []byte(canary)) != 1 {
			reasons = append(reasons, mode.flag+": round-trip did not return what it was given")
			continue
		}
		return mode.keyStore, mode.flag, nil
	}
	// The reasons say what failed; the fix says what to do about it. Without
	// the second half a "Permission denied" from the TPM reads as a host that
	// cannot do this, when it is usually a host one group membership away.
	detail := strings.Join(reasons, "; ")
	if fix := hostBoundFix(); fix != "" {
		detail += " — " + fix
	}
	return "", "", fmt.Errorf("%w: systemd-creds cannot protect a key on this host (%s)",
		errKeyProviderUnavailable, detail)
}

// conciseReason keeps a provider explanation to one line so a diagnosis stays
// readable. It never carries key material, because runSystemdCreds only ever
// reports stderr and systemd-creds writes results to stdout.
func conciseReason(err error) string {
	message := err.Error()
	if index := strings.Index(message, "\n"); index >= 0 {
		message = message[:index]
	}
	if prefix := errKeyProviderUnavailable.Error() + ": "; strings.HasPrefix(message, prefix) {
		message = strings.TrimPrefix(message, prefix)
	}
	return strings.TrimSpace(message)
}

func (provider hostBoundProvider) Wrap(dataKey []byte) (wrappedKey, error) {
	keyStore, mode, err := provider.probe()
	if err != nil {
		return wrappedKey{}, err
	}
	sealed, err := provider.encrypt(mode, dataKey)
	if err != nil {
		return wrappedKey{}, err
	}
	return wrappedKey{
		Provider: providerHostBound,
		KeyStore: keyStore,
		// systemd-creds emits its own base64 text. It is stored verbatim so the
		// blob Vrooli hands back on decrypt is byte-identical to what
		// systemd-creds produced.
		Ciphertext: strings.TrimSpace(string(sealed)),
	}, nil
}

func (provider hostBoundProvider) Unwrap(wrap wrappedKey) ([]byte, error) {
	if err := checkWrapProvider(wrap, providerHostBound); err != nil {
		return nil, err
	}
	dataKey, err := provider.decrypt([]byte(wrap.Ciphertext + "\n"))
	if err != nil {
		return nil, err
	}
	if len(dataKey) != dataKeyLen {
		return nil, fmt.Errorf("%w: host-bound wrap returned %d bytes, want %d", errSealedCorrupt, len(dataKey), dataKeyLen)
	}
	return dataKey, nil
}
