package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const installerURL = "https://setup.rbxcdn.com/RobloxStudioInstaller.exe"

var errIncompleteInstall = errors.New("the previous Studio installation did not finish; run resource-roblox-studio install to retry")

type studio struct {
	root      string
	prefix    string
	wine      string
	startWine func(*exec.Cmd, *os.File) error
}

type installation struct {
	path  string
	build string
}

func openStudio() (studio, error) {
	root := os.Getenv("ROBLOX_STUDIO_HOME")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return studio{}, err
		}
		root = filepath.Join(home, ".local", "share", "vrooli", "roblox-studio")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return studio{}, err
	}
	wine := os.Getenv("ROBLOX_STUDIO_WINE")
	if wine == "" {
		wine = filepath.Join(root, "runtime", "kombucha-"+runtimeVersion, "bin", "wine")
	}
	s := studio{root: root, prefix: filepath.Join(root, "prefix"), wine: wine}
	s.startWine = s.startScopedWine
	return s, nil
}

func (s studio) lock(operation func() error) error {
	if err := os.MkdirAll(s.root, 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(s.root, "lifecycle.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return errors.New("another Roblox Studio lifecycle command is in progress")
		}
		return err
	}
	return operation()
}

func (s studio) robloxRoots() []string {
	users := filepath.Join(s.prefix, "drive_c", "users")
	var roots []string
	entries, _ := os.ReadDir(users)
	for _, entry := range entries {
		if entry.IsDir() && entry.Name() != "Public" {
			roots = append(roots, filepath.Join(users, entry.Name(), "AppData", "Local", "Roblox"))
		}
	}
	return roots
}

func (s studio) executable(name string) (installation, error) {
	if _, err := os.Stat(s.incompleteInstallPath()); !os.IsNotExist(err) {
		if err != nil {
			return installation{}, err
		}
		return installation{}, errIncompleteInstall
	}
	return s.findExecutable(name)
}

func (s studio) incompleteInstallPath() string {
	return filepath.Join(s.root, ".install-incomplete")
}

func (s studio) findExecutable(name string) (installation, error) {
	var newest installation
	var lastModified time.Time
	for _, root := range s.robloxRoots() {
		versions := filepath.Join(root, "Versions")
		entries, _ := os.ReadDir(versions)
		for _, entry := range entries {
			if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "version-") {
				continue
			}
			path := filepath.Join(versions, entry.Name(), name)
			info, err := os.Stat(path)
			if err == nil && info.Mode().IsRegular() && info.Size() > 0 && info.ModTime().After(lastModified) {
				newest = installation{path: path, build: entry.Name()}
				lastModified = info.ModTime()
			}
		}
	}
	if newest.path == "" {
		return installation{}, fmt.Errorf("%s was not found in %s", name, s.prefix)
	}
	return newest, nil
}

func (s studio) preflight() error {
	if _, err := exec.LookPath(s.wine); err != nil {
		return fmt.Errorf("find Wine (%s): %w", s.wine, err)
	}
	return checkDesktop()
}

func (s studio) wineCommand(exe string) *exec.Cmd {
	return s.wineCommandWithArgs(exe)
}

func (s studio) wineCommandWithArgs(exe string, args ...string) *exec.Cmd {
	return s.wineCommandContext(context.Background(), exe, args...)
}

func (s studio) wineCommandContext(ctx context.Context, exe string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, s.wine, append([]string{exe}, args...)...)
	cmd.Dir = filepath.Dir(exe)
	cmd.Env = append(os.Environ(), "WINEPREFIX="+s.prefix)
	if filepath.IsAbs(s.wine) {
		cmd.Env = append(cmd.Env, "PATH="+filepath.Dir(s.wine)+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	if _, supplied := os.LookupEnv("WINEDEBUG"); !supplied {
		cmd.Env = append(cmd.Env, "WINEDEBUG=-all")
	}
	return cmd
}

func (s studio) install() error {
	if err := s.installRuntime(); err != nil {
		return err
	}
	if existing, err := s.executable("RobloxStudioBeta.exe"); err == nil {
		fmt.Printf("Existing Roblox Studio installation adopted (%s)\n", existing.build)
		return nil
	}
	if err := s.preflight(); err != nil {
		return err
	}
	installer := s
	// The vendor bootstrapper invokes a 32-bit WebView2 setup program.
	// Kombucha is an x86-64-only runtime and is used for normal operation.
	if os.Getenv("ROBLOX_STUDIO_WINE") == "" {
		bootstrapWine := os.Getenv("ROBLOX_STUDIO_INSTALL_WINE")
		if bootstrapWine == "" {
			bootstrapWine = "wine"
		}
		path, err := exec.LookPath(bootstrapWine)
		if err != nil {
			return fmt.Errorf("fresh Studio install requires a WoW64-capable Wine on PATH or in ROBLOX_STUDIO_INSTALL_WINE: %w", err)
		}
		installer.wine = path
	}
	path := filepath.Join(s.root, "RobloxStudioInstaller.exe")
	if err := downloadInstaller(path); err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(s.root, "install.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	if err := os.WriteFile(s.incompleteInstallPath(), nil, 0600); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := installer.wineCommandContext(ctx, path)
	cmd.Stdout, cmd.Stderr = log, log
	fmt.Println("Running the Roblox Studio installer on the current desktop")
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return fmt.Errorf("installer exited: %w (see %s)", err, log.Name())
	}
	if _, err := s.findExecutable("RobloxStudioBeta.exe"); err != nil {
		return fmt.Errorf("%w (see %s)", err, log.Name())
	}
	if err := os.Remove(s.incompleteInstallPath()); err != nil {
		return err
	}
	fmt.Println("Roblox Studio is installed")
	return nil
}

func downloadInstaller(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, installerURL, nil)
	if err != nil {
		return err
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return errors.New("the Roblox installer URL redirected")
	}}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("download Roblox Studio installer: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download Roblox Studio installer: %s", response.Status)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), "installer-*.exe")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	const maxInstaller = 100 << 20
	header := make([]byte, 2)
	if _, err := io.ReadFull(response.Body, header); err != nil {
		return err
	}
	if !bytes.Equal(header, []byte("MZ")) {
		return errors.New("Roblox download is missing the Windows executable header")
	}
	source := io.MultiReader(bytes.NewReader(header), response.Body)
	n, err := io.Copy(temp, io.LimitReader(source, maxInstaller+1))
	if err != nil {
		return err
	}
	if n > maxInstaller || (response.ContentLength >= 0 && response.ContentLength != n) {
		return fmt.Errorf("unexpected Roblox installer size (%d bytes)", n)
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

func (s studio) mcp() error {
	exe, err := s.executable("RobloxStudioBeta.exe")
	if err != nil {
		return err
	}
	server := filepath.Join(filepath.Dir(exe.path), "StudioMCP.exe")
	if info, err := os.Stat(server); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("the installed Studio build %s does not include StudioMCP.exe", exe.build)
	}
	cmd := s.wineCommand(server)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func (s studio) auth(uri string) error {
	if !strings.HasPrefix(uri, "roblox-studio-auth:") || len(uri) <= len("roblox-studio-auth:") ||
		len(uri) > 16<<10 || strings.ContainsAny(uri, "\x00\r\n") {
		return errors.New("expected a Roblox Studio authentication callback URI")
	}
	if err := s.preflight(); err != nil {
		return err
	}
	exe, err := s.executable("RobloxStudioBeta.exe")
	if err != nil {
		return err
	}
	// The callback is opaque. Do not print its argument or persist Wine output.
	if err := s.wineCommandWithArgs(exe.path, uri).Run(); err != nil {
		return errors.New("Roblox Studio could not receive the authentication callback")
	}
	return nil
}

func (s studio) logs(lines int) error {
	if lines < 1 || lines > 10000 {
		return errors.New("--lines must be between 1 and 10000")
	}
	paths := []string{filepath.Join(s.root, "install.log"), filepath.Join(s.root, "studio.log")}
	var studioLog string
	var newest time.Time
	for _, root := range s.robloxRoots() {
		logDir := filepath.Join(root, "logs")
		entries, _ := os.ReadDir(logDir)
		for _, entry := range entries {
			if entry.IsDir() || !strings.Contains(entry.Name(), "_Studio_") || filepath.Ext(entry.Name()) != ".log" {
				continue
			}
			if info, err := entry.Info(); err == nil && info.ModTime().After(newest) {
				newest = info.ModTime()
				studioLog = filepath.Join(logDir, entry.Name())
			}
		}
	}
	if studioLog != "" {
		paths = append(paths, studioLog)
	}
	found := false
	for _, path := range paths {
		err := printTail(path, lines)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		found = true
	}
	if !found {
		fmt.Println("No Roblox Studio logs found")
	}
	return nil
}

func printTail(path string, lines int) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	const limit = 1 << 20
	offset := max(info.Size()-limit, 0)
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(file, limit))
	if err != nil {
		return err
	}
	if offset > 0 {
		if end := bytes.IndexByte(data, '\n'); end >= 0 {
			data = data[end+1:]
		}
	}
	rows := bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
	fmt.Printf("==> %s <==\n", path)
	for _, row := range rows[max(len(rows)-lines, 0):] {
		fmt.Println(string(row))
	}
	return nil
}
