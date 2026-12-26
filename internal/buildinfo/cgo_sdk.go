package buildinfo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func inspectDarwinSDK(ctx context.Context, environment []string, exact bool, settings map[string]string, packages []goListPackage) (map[string]GoCompilerInputAuthority, string, error) {
	sdkRoot, selected, err := selectedDarwinSDKRoot(settings, packages)
	if err != nil {
		return nil, "", err
	}
	if !selected {
		sdk, err := runNativeCommand(ctx, []string{"xcrun"}, []string{"--sdk", "macosx", "--show-sdk-path"}, nil, "", environment, exact)
		if err != nil {
			return nil, "", fmt.Errorf("resolve selected macOS SDK: %w", err)
		}
		sdkRoot, err = filepath.Abs(strings.TrimSpace(string(sdk)))
		if err != nil {
			return nil, "", fmt.Errorf("resolve selected macOS SDK path: %w", err)
		}
	}
	info, err := os.Stat(sdkRoot)
	if err != nil || !info.IsDir() {
		return nil, "", fmt.Errorf("selected macOS SDK path is unavailable: %s", sdkRoot)
	}
	version, err := runNativeCommand(ctx, []string{"xcodebuild"}, []string{"-version"}, nil, "", environment, exact)
	if err != nil {
		return nil, "", fmt.Errorf("inspect selected Xcode toolchain: %w", err)
	}
	settingsPath := ""
	for _, name := range []string{"SDKSettings.json", "SDKSettings.plist"} {
		candidate := filepath.Join(sdkRoot, "SDKSettings", name)
		if _, err := os.Stat(candidate); err == nil {
			settingsPath = candidate
			break
		}
	}
	if settingsPath == "" {
		for _, name := range []string{"SDKSettings.json", "SDKSettings.plist"} {
			candidate := filepath.Join(sdkRoot, name)
			if _, err := os.Stat(candidate); err == nil {
				settingsPath = candidate
				break
			}
		}
	}
	if settingsPath == "" {
		return nil, "", fmt.Errorf("selected macOS SDK has no readable SDKSettings file: %s", sdkRoot)
	}
	settingsData, err := os.ReadFile(settingsPath)
	if err != nil {
		return nil, "", err
	}
	manifest := append(append([]byte(nil), version...), settingsData...)
	manifest = append(manifest, []byte("\x00"+sdkRoot+"\x00"+settings["SDKROOT"]+"\x00"+settings["GOGCCFLAGS"])...)
	sum := sha256.Sum256(manifest)
	authorities := map[string]GoCompilerInputAuthority{
		"cgo-toolchain\x00darwin:sdk": {Module: "cgo-toolchain", Kind: "darwin:sdk", Path: sdkRoot, ResolvedPath: resolveExistingSymlinkPath(sdkRoot), Digest: hex.EncodeToString(sum[:])},
	}
	for _, tool := range []string{"xcrun", "xcodebuild"} {
		toolPath, pathErr := lookPathInEnvironment(tool, environment, exact)
		if pathErr != nil {
			return nil, "", fmt.Errorf("resolve selected Darwin tool %s: %w", tool, pathErr)
		}
		toolData, readErr := os.ReadFile(toolPath)
		if readErr != nil {
			return nil, "", readErr
		}
		toolSum := sha256.Sum256(toolData)
		authorities["cgo-toolchain\x00darwin:"+tool] = GoCompilerInputAuthority{Module: "cgo-toolchain", Kind: "darwin:" + tool, Path: toolPath, ResolvedPath: resolveExistingSymlinkPath(toolPath), Digest: hex.EncodeToString(toolSum[:])}
	}
	return authorities, sdkRoot, nil
}

func selectedDarwinSDKRoot(settings map[string]string, packages []goListPackage) (string, bool, error) {
	selected := strings.TrimSpace(settings["SDKROOT"])
	groups := [][]string{}
	for _, key := range []string{"GOGCCFLAGS", "CGO_CPPFLAGS", "CGO_CFLAGS", "CGO_CXXFLAGS", "CGO_LDFLAGS"} {
		flags, err := splitGoFlagWords(settings[key])
		if err != nil {
			return "", false, fmt.Errorf("parse %s for Darwin SDK authority: %w", key, err)
		}
		groups = append(groups, flags)
	}
	for _, pkg := range packages {
		groups = append(groups, pkg.CgoCPPFLAGS, pkg.CgoCFLAGS, pkg.CgoCXXFLAGS, pkg.CgoLDFLAGS)
	}
	for _, flags := range groups {
		for index := 0; index < len(flags); index++ {
			flag := flags[index]
			value := ""
			switch {
			case flag == "-isysroot" || flag == "--sysroot" || flag == "-syslibroot":
				if index+1 >= len(flags) {
					return "", false, fmt.Errorf("Darwin SDK flag %q has no path", flag)
				}
				index++
				value = flags[index]
			case strings.HasPrefix(flag, "-isysroot="):
				value = strings.TrimPrefix(flag, "-isysroot=")
			case strings.HasPrefix(flag, "--sysroot="):
				value = strings.TrimPrefix(flag, "--sysroot=")
			case strings.HasPrefix(flag, "-syslibroot="):
				value = strings.TrimPrefix(flag, "-syslibroot=")
			case strings.HasPrefix(flag, "-Wl,"):
				parts := strings.Split(strings.TrimPrefix(flag, "-Wl,"), ",")
				for part := 0; part < len(parts); part++ {
					if parts[part] == "-syslibroot" || parts[part] == "--sysroot" {
						if part+1 >= len(parts) {
							return "", false, fmt.Errorf("Darwin SDK linker flag %q has no path", parts[part])
						}
						part++
						value = parts[part]
					} else if strings.HasPrefix(parts[part], "-syslibroot=") {
						value = strings.TrimPrefix(parts[part], "-syslibroot=")
					}
				}
			}
			if value != "" {
				selected = value
			}
		}
	}
	if selected == "" {
		return "", false, nil
	}
	if !filepath.IsAbs(selected) {
		return "", false, fmt.Errorf("selected Darwin SDK root %q is not absolute", selected)
	}
	absolute, err := filepath.Abs(selected)
	if err != nil {
		return "", false, err
	}
	info, err := os.Stat(absolute)
	if err != nil || !info.IsDir() {
		return "", false, fmt.Errorf("selected Darwin SDK root is unavailable: %s", absolute)
	}
	return filepath.Clean(absolute), true, nil
}

func inspectDarwinSDKLinkerTools(ctx context.Context, environment []string, exact bool, authorities map[string]GoCompilerInputAuthority) error {
	for _, tool := range []string{"clang", "ld", "as"} {
		output, err := runNativeCommand(ctx, []string{"xcrun"}, []string{"--find", tool}, nil, "", environment, exact)
		if err != nil {
			return fmt.Errorf("resolve selected Darwin %s: %w", tool, err)
		}
		path, err := filepath.Abs(strings.TrimSpace(string(output)))
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read selected Darwin %s %s: %w", tool, path, err)
		}
		sum := sha256.Sum256(data)
		addNativeAuthority(authorities, GoCompilerInputAuthority{Module: "cgo-toolchain", Kind: "darwin:" + tool, Path: path, ResolvedPath: resolveExistingSymlinkPath(path), Digest: hex.EncodeToString(sum[:])})
	}
	return nil
}
