package workspaces

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	domain "react-component-library/internal/workspaces"
)

const deviceStudioArchiveAPI = "/api/device-studio-shot-archives"

func (h *handlers) importDeviceStudioArchiveCall(ctx cliapp.RunContext) error {
	packageDir := strings.TrimSpace(ctx.Positional("path"))
	if packageDir == "" {
		return errors.New("Device Studio package directory is required")
	}
	verified, err := readInterchangePackageDirectory(packageDir)
	if err != nil {
		return err
	}
	if verified.device == nil || verified.device.Format != deviceShotPackageFormat {
		return errors.New("import-device-archive accepts only a verified device-studio.shot-package/v1 package")
	}
	bundle, err := zipDeviceStudioPackage(verified.rawFiles)
	if err != nil {
		return err
	}
	if int64(len(bundle)) > domain.MaxDeviceStudioArchiveBytes {
		return errors.New("compressed Device Studio archive ZIP exceeds 128 MiB")
	}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, strings.TrimRight(h.baseURL, "/")+deviceStudioArchiveAPI, bytes.NewReader(bundle))
	if err != nil {
		return fmt.Errorf("build Device Studio archive request: %w", err)
	}
	request.Header.Set("Content-Type", "application/zip")
	response, err := h.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("store verified Device Studio package through RCL owner API: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated && response.StatusCode != http.StatusOK {
		return deviceArchiveAPIError(response)
	}
	var archive domain.DeviceStudioShotArchive
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&archive); err != nil {
		return fmt.Errorf("decode RCL Device Studio archive receipt: %w", err)
	}
	message := "Stored new immutable native Device Studio archive"
	if response.StatusCode == http.StatusOK {
		message = "Found the existing identical immutable Device Studio archive"
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("%s %s (%s), source shot %s revision %d.", message, archive.ID, archive.PackageSHA256, archive.SourceShotID, archive.SourceRevision)}, Changes: []string{fmt.Sprintf("retained %d exact media blobs and the owner-native ShotSnapshot in RCL archive storage", archive.MediaCount), "all materials remain UNKNOWN for rights; the archive has no editable workspace pages or shipping clearance"}, NextCommand: []string{fmt.Sprintf("`workspaces get-device-archive %s` — inspect owner identity, hashes, and UNKNOWN rights", archive.ID), fmt.Sprintf("`workspaces export-device-archive %s --output <zip>` — retrieve the exact verified package ZIP", archive.ID)}})
}

func (h *handlers) getDeviceStudioArchiveCall(ctx cliapp.RunContext) error {
	id := strings.TrimSpace(ctx.Positional("archive-id"))
	if id == "" {
		return errors.New("Device Studio archive id is required")
	}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, strings.TrimRight(h.baseURL, "/")+deviceStudioArchiveAPI+"/"+id, nil)
	if err != nil {
		return err
	}
	response, err := h.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("read Device Studio archive through RCL owner API: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return deviceArchiveAPIError(response)
	}
	var archive domain.DeviceStudioShotArchive
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&archive); err != nil {
		return fmt.Errorf("decode RCL Device Studio archive metadata: %w", err)
	}
	results := []string{
		"owner: " + archive.Owner,
		"format: " + archive.Format,
		"source project / shot / revision: " + archive.SourceProjectID + " / " + archive.SourceShotID + " / " + fmt.Sprint(archive.SourceRevision),
		"package SHA-256: " + archive.PackageSHA256,
		"native payload SHA-256: " + archive.PayloadSHA256,
		"packet SHA-256: " + archive.PacketSHA256,
		"bundle SHA-256: " + archive.BundleSHA256,
		fmt.Sprintf("media: %d item(s), %d uncompressed byte(s)", archive.MediaCount, archive.ByteCount),
	}
	for _, media := range archive.Media {
		results = append(results, fmt.Sprintf("media %s: %s, %d bytes, sha256:%s, rights %s", media.SourceMediaID, media.MediaType, media.SizeBytes, media.SHA256, media.RightsStatus))
	}
	return ctx.RenderList(cliapp.ListReport{Summary: []string{fmt.Sprintf("Read immutable Device Studio archive %s; source package integrity was verified.", archive.ID)}, ResultsHeading: "Native archive", Results: results, RetrievalHints: []string{fmt.Sprintf("`workspaces export-device-archive %s --output <zip>` — retrieve the exact package ZIP", archive.ID)}})
}

func (h *handlers) exportDeviceStudioArchiveCall(ctx cliapp.RunContext) error {
	id := strings.TrimSpace(ctx.Positional("archive-id"))
	output := strings.TrimSpace(ctx.Flag("output"))
	if id == "" || output == "" {
		return errors.New("archive id and --output are required")
	}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, strings.TrimRight(h.baseURL, "/")+deviceStudioArchiveAPI+"/"+id+"/bundle", nil)
	if err != nil {
		return err
	}
	response, err := h.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("retrieve Device Studio archive through RCL owner API: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return deviceArchiveAPIError(response)
	}
	bundle, err := io.ReadAll(io.LimitReader(response.Body, int64(maxInterchangeDirectoryBytes)+1))
	if err != nil || int64(len(bundle)) > maxInterchangeDirectoryBytes {
		return errors.New("retrieved Device Studio archive is unreadable or exceeds 128 MiB")
	}
	if response.Header.Get("X-Content-SHA256") != digestHex(bundle) {
		return errors.New("retrieved Device Studio archive bundle digest does not match the owner API receipt")
	}
	if err := validateDeviceStudioArchiveZIP(bundle); err != nil {
		return fmt.Errorf("verify retrieved Device Studio archive before writing: %w", err)
	}
	absolute, err := filepath.Abs(output)
	if err != nil {
		return fmt.Errorf("resolve archive output path: %w", err)
	}
	file, err := os.OpenFile(absolute, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create archive output without overwriting existing data: %w", err)
	}
	if _, err := file.Write(bundle); err != nil {
		_ = file.Close()
		_ = os.Remove(absolute)
		return fmt.Errorf("write Device Studio archive output: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(absolute)
		return fmt.Errorf("close Device Studio archive output: %w", err)
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Exported exact Device Studio package ZIP to %s (sha256:%s).", absolute, digestHex(bundle))}, Changes: []string{"retrieved bytes and package member hashes were verified before writing"}, NextCommand: []string{fmt.Sprintf("`unzip -l %s` — inspect the retained package members", absolute)}})
}

func zipDeviceStudioPackage(files map[string][]byte) ([]byte, error) {
	if len(files) < 4 || len(files) > maxInterchangeDirectoryFiles+1 {
		return nil, errors.New("verified Device Studio package has an unsupported file count")
	}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	if _, err := writer.Create("media/"); err != nil {
		return nil, fmt.Errorf("create archive media directory: %w", err)
	}
	names := make([]string, 0, len(files))
	var total int64
	for name, data := range files {
		if name == "" || filepath.IsAbs(name) || strings.Contains(name, "\\") || strings.HasPrefix(name, "../") || strings.Contains(name, "/../") {
			return nil, fmt.Errorf("verified package contains unsafe path %q", name)
		}
		total += int64(len(data))
		if total > maxInterchangeDirectoryBytes {
			return nil, errors.New("Device Studio package exceeds the 128 MiB archive bound")
		}
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entry, err := writer.Create(name)
		if err != nil {
			return nil, fmt.Errorf("create Device Studio archive entry %q: %w", name, err)
		}
		if _, err := entry.Write(files[name]); err != nil {
			return nil, fmt.Errorf("write Device Studio archive entry %q: %w", name, err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("close Device Studio archive ZIP: %w", err)
	}
	return buffer.Bytes(), nil
}

func validateDeviceStudioArchiveZIP(bundle []byte) error {
	reader, err := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
	if err != nil {
		return err
	}
	if len(reader.File) == 0 || len(reader.File) > maxInterchangeDirectoryFiles+1 {
		return errors.New("archive contains an unsupported number of entries")
	}
	root, err := os.MkdirTemp("", "rcl-device-studio-archive-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	var total int64
	seen := make(map[string]bool, len(reader.File))
	for _, entry := range reader.File {
		name := entry.Name
		if name == "" || strings.Contains(name, "\\") || filepath.IsAbs(name) || path.Clean(name) != strings.TrimSuffix(name, "/") || strings.HasPrefix(name, "../") || strings.Contains(name, "/../") {
			return fmt.Errorf("archive path %q is unsafe", name)
		}
		if seen[name] {
			return fmt.Errorf("archive contains duplicate path %q", name)
		}
		seen[name] = true
		target := filepath.Join(root, filepath.FromSlash(name))
		if entry.FileInfo().IsDir() {
			if name != "media/" {
				return fmt.Errorf("archive directory %q is unlisted", name)
			}
			if err := os.Mkdir(target, 0o700); err != nil && !os.IsExist(err) {
				return err
			}
			continue
		}
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > uint64(maxInterchangeDirectoryBytes) || total+int64(entry.UncompressedSize64) > maxInterchangeDirectoryBytes {
			return errors.New("archive contains a non-regular entry or exceeds 128 MiB")
		}
		stream, err := entry.Open()
		if err != nil {
			return err
		}
		data, readErr := io.ReadAll(io.LimitReader(stream, maxInterchangeDirectoryBytes+1))
		closeErr := stream.Close()
		if readErr != nil || closeErr != nil {
			return errors.Join(readErr, closeErr)
		}
		total += int64(len(data))
		if uint64(len(data)) != entry.UncompressedSize64 {
			return fmt.Errorf("archive entry %q size does not match its directory record", name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0o600); err != nil {
			return err
		}
	}
	verified, err := readInterchangePackageDirectory(root)
	if err != nil {
		return err
	}
	if verified.device == nil {
		return errors.New("archive is not a Device Studio shot package")
	}
	return nil
}

func deviceArchiveAPIError(response *http.Response) error {
	message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
	return fmt.Errorf("RCL Device Studio archive API returned HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(message)))
}
