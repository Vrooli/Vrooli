package securestore

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// secureStoreSchemaDigest pins the stored shape of this store's format. The digest is
// derived from the types, so a stored field change moves it. A deliberate change
// must bump the store's write version and re-pin.
const secureStoreSchemaDigest = "1fb1f7b12f1858e07c448fc59a6f528e97869fc41ad72dfccdb7fb93580167cb"

// StateFormat describes the sealed credential store, its legacy plaintext sibling and the backend selection. Keyring and unlock-cache files live outside the runtime home and belong to the host, not this store.
func StateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(
		reflect.TypeFor[sealedFile](),
		reflect.TypeFor[passphraseParams](),
		reflect.TypeFor[BackendSelection](),
		reflect.TypeFor[CopyConfig](),
		reflect.TypeFor[CopyStatus](),
	)
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:  "secure-store",
		Write: 1,
		Reads: []stateformat.Version{1},
		Schemas: map[stateformat.Version]string{
			1: digest,
		},
		Vocabulary: stateformat.CanonicalVocabulary(
			CopyScheduleReady,
			CopyVerificationReadback,
			BackendNative,
			adapterEncryptedFile,
			aeadContext,
			backendSelectionFile,
			credentialCopyTimer,
			hostBoundTPM2Mode,
			keyStoreDPAPI,
			keyStoreHostKey,
			keyStoreKeychain,
			KeyStoreKeyFile,
			keyStorePassphrase,
			keyStoreTPM2,
			keyringEncryptedMagic,
			keyringPlaintextPrefix,
			localKeyFile,
			providerHostBound,
			providerLocalKey,
			providerNativeWrap,
			providerPassphrase,
			secureStoreFieldSecret,
			secureStoreFieldValue,
			systemdCredsName,
			tpm2PCRPolicy,
			unlockCacheDirName,
			unlockCacheFileName,
			unsafeValueBytes,
			valueEncodingPrefix,
			vrooliServicePrefix,
			WriteConditionNotChecked,
			diagnoseAbsent,
			diagnoseUnavailable,
			keyringFormatEncrypted,
			keyringFormatPlaintext,
			keyringFormatUnknown,
			secureStoreBackendLibsecret,
			secureStoreConditionAvailable,
			secureStoreStaleDaemonChecked,
		),
		StatePaths: []string{
			"secrets.enc.json",
			localKeyFile,
			"secrets.json",
			"state/credential-backend.json",
		},
	}, nil
}
