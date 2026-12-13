package wordpress

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"
)

var contentTermNamePattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9 &-]{0,62}[A-Za-z0-9])?$`)

func contentTermNames(value any) ([]string, bool) {
	if value == nil {
		return nil, true
	}
	var names []string
	switch items := value.(type) {
	case []string:
		names = items
	case []any:
		for _, item := range items {
			name, ok := item.(string)
			if !ok {
				return nil, false
			}
			names = append(names, name)
		}
	default:
		return nil, false
	}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		key := strings.ToLower(strings.TrimSpace(name))
		if !contentTermNamePattern.MatchString(name) || key == "" || seen[key] {
			return nil, false
		}
		seen[key] = true
	}
	return append([]string(nil), names...), true
}

type RecipeReceipt struct {
	SiteID    string `json:"siteId"`
	RecipeID  string `json:"recipeId"`
	Version   int    `json:"version"`
	Status    string `json:"status"`
	PostCount int    `json:"postCount,omitempty"`
	Created   int    `json:"created,omitempty"`
	Updated   int    `json:"updated,omitempty"`
}

func (o *Owner) waitDatabase(ctx context.Context, name, rootPassword string) error {
	interval := o.PollEvery
	if interval <= 0 {
		interval = time.Second
	}
	deadline := time.NewTimer(readinessTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if _, err := o.runner().Run(ctx, "exec", name, "mariadb-admin", "ping", "--silent", "-uroot", "--password="+rootPassword); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("WordPress database did not become ready within %s", readinessTimeout)
		case <-ticker.C:
		}
	}
}

func (o *Owner) siteURL(_ context.Context, name string, info containerInfo) (string, error) {
	siteID := strings.TrimPrefix(name, siteContainerPrefix)
	network, exists := info.NetworkSettings.Networks[wordpressNetworkPrefix+siteID]
	if !exists {
		return "", errors.New("WordPress site is missing its private owner network")
	}
	ip := net.ParseIP(strings.TrimSpace(network.IPAddress))
	if ip == nil || !ip.IsPrivate() || ip.IsLoopback() {
		return "", fmt.Errorf("WordPress private network returned an invalid site address %q", network.IPAddress)
	}
	return "http://" + ip.String(), nil
}

func (o *Owner) waitHTTP(ctx context.Context, target string) error {
	interval := o.PollEvery
	if interval <= 0 {
		interval = time.Second
	}
	deadline := time.NewTimer(readinessTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := o.checkHTTP(ctx, target); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("WordPress did not serve wp-login.php within %s", readinessTimeout)
		case <-ticker.C:
		}
	}
}

func (o *Owner) checkHTTP(ctx context.Context, target string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	response, err := o.client().Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	if response.StatusCode < 200 || response.StatusCode >= 400 {
		return fmt.Errorf("WordPress readiness returned HTTP %d", response.StatusCode)
	}
	return nil
}

type containerInfo struct {
	Config struct {
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	State struct {
		Status string `json:"Status"`
	} `json:"State"`
	NetworkSettings struct {
		Networks map[string]struct {
			IPAddress string `json:"IPAddress"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
}

func (o *Owner) inspectContainer(ctx context.Context, name string) (containerInfo, bool, error) {
	output, err := o.runner().Run(ctx, "container", "inspect", name)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such container") || strings.Contains(strings.ToLower(err.Error()), "no such object") {
			return containerInfo{}, false, nil
		}
		return containerInfo{}, false, err
	}
	var values []containerInfo
	if json.Unmarshal(output, &values) != nil || len(values) != 1 {
		return containerInfo{}, false, errors.New("Docker returned invalid WordPress container inspection data")
	}
	return values[0], true, nil
}

func ownsContainer(info containerInfo, siteID, kind string) bool {
	return info.Config.Labels[labelResource] == resourceLabelValue && info.Config.Labels[labelObjectKind] == kind && info.Config.Labels[labelSiteID] == siteID
}

type sitePaths struct{ Root, Secrets string }

func (o *Owner) instancePaths(siteID string, create bool) (sitePaths, error) {
	if err := validateSiteID(siteID); err != nil {
		return sitePaths{}, err
	}
	root := filepath.Join(o.DataRoot, "instances", siteID)
	if err := ensureSafeDir(o.DataRoot, filepath.Dir(root)); err != nil {
		return sitePaths{}, err
	}
	if create {
		if err := ensureSafeDir(o.DataRoot, root); err != nil {
			return sitePaths{}, err
		}
	}
	if err := verifyPathInside(o.DataRoot, root); err != nil {
		return sitePaths{}, err
	}
	return sitePaths{Root: root, Secrets: filepath.Join(root, "secrets.json")}, nil
}

type instanceSecrets struct {
	RootPassword     string `json:"rootPassword"`
	DatabasePassword string `json:"databasePassword"`
	AdminPassword    string `json:"adminPassword"`
}

func (o *Owner) ensureSecrets(paths sitePaths) (instanceSecrets, error) {
	info, err := os.Lstat(paths.Secrets)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm()&tuning.PermGroupAndOtherMask != 0 {
			return instanceSecrets{}, errors.New("WordPress local credential file has unsafe ownership or permissions")
		}
		data, err := os.ReadFile(paths.Secrets)
		if err != nil {
			return instanceSecrets{}, err
		}
		var secrets instanceSecrets
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&secrets); err != nil || secrets.RootPassword == "" || secrets.DatabasePassword == "" || secrets.AdminPassword == "" {
			return instanceSecrets{}, errors.New("WordPress local credential file is invalid")
		}
		return secrets, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return instanceSecrets{}, err
	}
	secrets := instanceSecrets{}
	var genErr error
	secrets.RootPassword, genErr = randomSecret()
	if genErr != nil {
		return instanceSecrets{}, genErr
	}
	secrets.DatabasePassword, genErr = randomSecret()
	if genErr != nil {
		return instanceSecrets{}, genErr
	}
	secrets.AdminPassword, genErr = randomSecret()
	if genErr != nil {
		return instanceSecrets{}, genErr
	}
	data, _ := json.Marshal(secrets)
	file, err := os.OpenFile(paths.Secrets, os.O_CREATE|os.O_EXCL|os.O_WRONLY, tuning.PermSecret)
	if err != nil {
		return instanceSecrets{}, fmt.Errorf("create private WordPress credential file: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return instanceSecrets{}, err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return instanceSecrets{}, err
	}
	if err := file.Close(); err != nil {
		return instanceSecrets{}, err
	}
	return secrets, nil
}

func randomSecret() (string, error) {
	data := make([]byte, 32)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func objectNames(siteID string) (networkName, databaseName, siteName string) {
	return wordpressNetworkPrefix + siteID, databaseContainerPrefix + siteID, siteContainerPrefix + siteID
}

func validateSiteID(siteID string) error {
	if !siteIDPattern.MatchString(siteID) {
		return ErrInvalidSiteID
	}
	return nil
}

func ensureSafeDir(root, target string) error {
	if err := verifyPathInside(root, target); err != nil {
		return err
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	current := string(filepath.Separator)
	for _, component := range strings.Split(strings.TrimPrefix(rootAbs, string(filepath.Separator)), string(filepath.Separator)) {
		if component == "." || component == "" {
			continue
		}
		current = filepath.Join(current, component)
		if err := os.Mkdir(current, tuning.PermPrivateDir); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("WordPress resource path is not a safe directory: %s", current)
		}
	}
	relative, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil {
		return err
	}
	for _, component := range strings.Split(relative, string(filepath.Separator)) {
		if component == "." || component == "" {
			continue
		}
		current = filepath.Join(current, component)
		if err := os.Mkdir(current, tuning.PermPrivateDir); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("WordPress resource path is not a safe directory: %s", current)
		}
	}
	return nil
}

func verifyPathInside(root, target string) error {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("WordPress resource path escapes its owner data root")
	}
	return nil
}

func rejectSymlinkAncestors(path string) error {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	current := string(filepath.Separator)
	for _, component := range strings.Split(strings.TrimPrefix(absolute, string(filepath.Separator)), string(filepath.Separator)) {
		if component == "" {
			continue
		}
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing WordPress operation through symlink ancestor %s", current)
		}
	}
	return nil
}

type boundedWriter struct {
	Writer    io.Writer
	remaining int64
	exceeded  bool
}

func (w *boundedWriter) Write(data []byte) (int, error) {
	if int64(len(data)) > w.remaining {
		w.exceeded = true
		allowed := w.remaining
		if allowed > 0 {
			n, err := w.Writer.Write(data[:allowed])
			w.remaining -= int64(n)
			if err != nil {
				return n, err
			}
		}
		return len(data), nil
	}
	n, err := w.Writer.Write(data)
	w.remaining -= int64(n)
	return n, err
}

func writeTarBytes(writer *tar.Writer, name string, data []byte) error {
	header := &tar.Header{Name: name, Mode: int64(tuning.PermSecret), Size: int64(len(data)), Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0).UTC()}
	if err := writer.WriteHeader(header); err != nil {
		return err
	}
	_, err := writer.Write(data)
	return err
}

func writeTarFile(writer *tar.Writer, name, source string) error {
	file, err := os.Open(source)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("snapshot source must be a regular file")
	}
	if info.Size() > SnapshotMaxBytes {
		return fmt.Errorf("snapshot file exceeds %d-byte limit", SnapshotMaxBytes)
	}
	header := &tar.Header{Name: name, Mode: int64(tuning.PermSecret), Size: info.Size(), Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0).UTC()}
	if err := writer.WriteHeader(header); err != nil {
		return err
	}
	_, err = io.Copy(writer, io.LimitReader(file, SnapshotMaxBytes+1))
	return err
}

func writeTarTree(writer *tar.Writer, sourceRoot, archiveRoot string) error {
	info, err := os.Lstat(sourceRoot)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return errors.New("WordPress content snapshot root is not a safe directory")
	}
	return filepath.WalkDir(sourceRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == sourceRoot {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to snapshot WordPress symlink %s", path)
		}
		rel, err := filepath.Rel(sourceRoot, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(filepath.Join(archiveRoot, rel))
		fileInfo, err := entry.Info()
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return writer.WriteHeader(&tar.Header{Name: name + "/", Mode: int64(tuning.PermPrivateDir), Typeflag: tar.TypeDir, ModTime: time.Unix(0, 0).UTC()})
		}
		if !fileInfo.Mode().IsRegular() {
			return fmt.Errorf("refusing to snapshot non-regular WordPress content %s", path)
		}
		if fileInfo.Size() > SnapshotMaxBytes {
			return fmt.Errorf("WordPress content file exceeds snapshot limit: %s", path)
		}
		return addTarFile(writer, name, path, fileInfo.Size())
	})
}

func addTarFile(writer *tar.Writer, name, path string, size int64) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	if err := writer.WriteHeader(&tar.Header{Name: name, Mode: int64(tuning.PermSecret), Size: size, Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0).UTC()}); err != nil {
		_ = file.Close()
		return err
	}
	_, copyErr := io.Copy(writer, io.LimitReader(file, SnapshotMaxBytes+1))
	closeErr := file.Close()
	return errors.Join(copyErr, closeErr)
}

// Fingerprint is a stable hash for a locally recorded plugin archive.
func Fingerprint(content []byte) string {
	digest := sha256.Sum256(content)
	return hex.EncodeToString(digest[:])
}
