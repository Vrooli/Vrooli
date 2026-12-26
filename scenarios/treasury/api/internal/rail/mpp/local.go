package mpp

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// tempoxyz/wallet-cli release v1.0.5, tempo-request-linux-amd64.
// The launcher distribution has an independent version.
const signerSHA = "cf8834bdd4be3695cdbc863e24153ac8b13f6264d795f59a1c5f75786d503305"

func verifiedSigner(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Mode().Perm()&0100 == 0 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return err == nil && fmt.Sprintf("%x", h.Sum(nil)) == signerSHA
}

func privateDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir() && info.Mode().Perm() == 0700
}

// The opt-in is per API executable path. A second checkout, test binary,
// or rehearsal must not inherit a local registration.
func LocalPaths(exe string) (marker, binary, results string, err error) {
	home, e := os.UserHomeDir()
	if e != nil || !filepath.IsAbs(home) || !filepath.IsAbs(exe) || filepath.Base(exe) != "treasury-api" || runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return "", "", "", errors.New("local Tempo setup requires an installed Linux amd64 Treasury API")
	}
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.Clean(exe))))
	return filepath.Join(home, ".config", "vrooli", "treasury", "tempo-mpp-"+id),
		filepath.Join(home, ".local", "share", "vrooli", "tempo-1.19.3", "tempo-request"),
		filepath.Join(home, ".local", "share", "vrooli", "treasury", id, "mpp-results"), nil
}

func ConfigureLocal(exe string, enable bool) error {
	marker, binary, results, err := LocalPaths(exe)
	if err != nil {
		return err
	}
	if !enable {
		if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if !verifiedSigner(binary) {
		return errors.New("expected the pinned Tempo wallet-cli v1.0.5 signer in the local Tempo 1.19.3 installation")
	}
	for _, path := range []string{filepath.Dir(marker), filepath.Dir(results), results} {
		if os.MkdirAll(path, 0700) != nil || !privateDir(path) {
			return errors.New("local Treasury directories require private 0700 permissions")
		}
	}
	f, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		_, _, err = localConfig(exe)
		return err
	}
	if err != nil {
		return err
	}
	return f.Close()
}

func localConfig(exe string) (string, string, error) {
	marker, binary, results, err := LocalPaths(exe)
	if err != nil {
		return "", "", nil
	}
	info, err := os.Lstat(marker)
	if os.IsNotExist(err) {
		return "", "", nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() != 0 || !privateDir(filepath.Dir(marker)) || !privateDir(filepath.Dir(results)) || !privateDir(results) || !verifiedSigner(binary) {
		return "", "", errors.New("local Tempo registration failed signer or private storage verification")
	}
	return binary, results, nil
}

func RuntimeConfig() (string, string, error) {
	if os.Getenv("SCENARIO_NAME") != "treasury" {
		return "", "", nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", "", err
	}
	return localConfig(exe)
}
