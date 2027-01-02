package securestore

// These persisted vocabulary values describe supported platform backends. They
// are shared because StateFormat is also consumed by non-Linux binaries, even
// when a particular value has no implementation on the current platform.
const (
	credentialCopyTimer           = "vrooli-credential-store-copy.timer"
	secureStoreStaleDaemonChecked = "checked"
)
