//go:build !windows

package securestore

import "os"

// RestrictCredentialFile applies the owner-only protection required for
// encrypted-store copies on POSIX systems. Encryption remains the protection
// boundary; the mode prevents accidental disclosure through ordinary reads.
func RestrictCredentialFile(path string) error { return os.Chmod(path, sealedFilePerm) }

// RestrictCredentialDirectory applies the platform's credential-directory
// confidentiality policy to path.
func RestrictCredentialDirectory(path string) error { return restrictCredentialDirectory(path) }

func restrictCredentialDirectory(path string) error { return os.Chmod(path, sealedDirPerm) }
