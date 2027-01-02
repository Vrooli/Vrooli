package deliveryramp

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
)

// MobileDistribution defaults to the platform store because signed packages can
// be redistributed. Only explicit sideload builds may offer web checkout.
func MobileDistribution(requested, store string) (string, error) {
	if store != "apple-store" && store != "google-play" {
		return "", fmt.Errorf("unsupported mobile store %q", store)
	}
	switch requested {
	case "", store:
		return store, nil
	case "sideload":
		return requested, nil
	default:
		return "", fmt.Errorf("invalid distribution %q for %s", requested, store)
	}
}

// StampMobileDistribution updates only opted-in copies of the web entry point.
// The source bundle remains usable on the web and for other distribution targets.
func StampMobileDistribution(root, channel string) error {
	if channel != "apple-store" && channel != "google-play" && channel != "sideload" {
		return fmt.Errorf("invalid mobile distribution %q", channel)
	}
	path := filepath.Join(root, "index.html")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	marker := []byte("vrooli-packaging-channel")
	if !bytes.Contains(data, marker) {
		return nil
	}
	return os.WriteFile(path, bytes.ReplaceAll(data, marker, []byte(channel)), 0644)
}
