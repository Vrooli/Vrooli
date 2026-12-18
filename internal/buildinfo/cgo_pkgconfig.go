package buildinfo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

func selectedPkgConfigCommand(environment []string, exact bool, buildFlags []string) ([]string, error) {
	selected := "pkg-config"
	for _, entry := range compilerEnvironment(environment, exact) {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key == "PKG_CONFIG" && strings.TrimSpace(value) != "" {
			selected = value
		}
	}
	var goFlags string
	for _, entry := range compilerEnvironment(environment, exact) {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key == "GOFLAGS" {
			goFlags = value
		}
	}
	goFlagArgs, err := splitGoFlagWords(goFlags)
	if err != nil {
		return nil, fmt.Errorf("parse GOFLAGS for pkg-config command: %w", err)
	}
	for _, flags := range [][]string{goFlagArgs, buildFlags} {
		for index := 0; index < len(flags); index++ {
			flag := flags[index]
			if flag == "-pkg-config" {
				if index+1 >= len(flags) {
					return nil, errors.New("-pkg-config flag has no command")
				}
				index++
				selected = flags[index]
			} else if strings.HasPrefix(flag, "-pkg-config=") {
				selected = strings.TrimPrefix(flag, "-pkg-config=")
			}
		}
	}
	command, err := parseCompilerCommand(selected)
	if err != nil {
		return nil, fmt.Errorf("resolve selected pkg-config command: %w", err)
	}
	if len(command) != 1 {
		return nil, fmt.Errorf("selected pkg-config command %q contains arguments; its invocation cannot be resolved safely", selected)
	}
	command[0], err = lookPathInEnvironment(command[0], environment, exact)
	if err != nil {
		return nil, fmt.Errorf("resolve selected pkg-config executable: %w", err)
	}
	return command, nil
}

func pkgConfigArguments(request []string) (flags, packages []string, err error) {
	for _, argument := range request {
		if argument == "--" {
			continue
		}
		if strings.HasPrefix(argument, "--") {
			flags = append(flags, argument)
			continue
		}
		if !isSafePkgConfigArgument(argument) {
			return nil, nil, fmt.Errorf("invalid pkg-config package argument %q", argument)
		}
		packages = append(packages, argument)
	}
	return flags, packages, nil
}

func isSafePkgConfigArgument(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if !(r == '-' || r == '_' || r == '.' || r == '+' || r == '/' || r == ':' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z') {
			return false
		}
	}
	return true
}

func pkgConfigOutput(ctx context.Context, command []string, mode string, request []string, dir string, environment []string, exact bool) ([]string, []byte, error) {
	flags, packages, err := pkgConfigArguments(request)
	if err != nil {
		return nil, nil, err
	}
	if len(packages) == 0 {
		return nil, nil, errors.New("pkg-config request has no package names")
	}
	args := []string{mode}
	args = append(args, flags...)
	args = append(args, "--")
	args = append(args, packages...)
	output, err := runNativeCommand(ctx, command, args, nil, dir, environment, exact)
	if err != nil {
		return nil, nil, err
	}
	parsed, err := splitPkgConfigWords(bytes.TrimSpace(output))
	if err != nil {
		return nil, nil, fmt.Errorf("parse pkg-config %s output: %w", mode, err)
	}
	return parsed, output, nil
}

type resolvedPkgConfig struct {
	CFlags  []string
	LDFlags []string
}

func resolvePkgConfigAuthorities(ctx context.Context, command []string, environment []string, exact bool, packages []goListPackage, authorities map[string]GoCompilerInputAuthority) (map[string]resolvedPkgConfig, error) {
	var uses []string
	results := make(map[string]resolvedPkgConfig)
	for _, pkg := range packages {
		if len(pkg.CgoPkgConfig) == 0 {
			continue
		}
		cflags, coutput, err := pkgConfigOutput(ctx, command, "--cflags", pkg.CgoPkgConfig, pkg.Dir, environment, exact)
		if err != nil {
			return nil, fmt.Errorf("bind pkg-config authority for %s: %w", pkg.ImportPath, err)
		}
		ldflags, loutput, err := pkgConfigOutput(ctx, command, "--libs", pkg.CgoPkgConfig, pkg.Dir, environment, exact)
		if err != nil {
			return nil, fmt.Errorf("bind pkg-config authority for %s: %w", pkg.ImportPath, err)
		}
		results[pkg.ImportPath] = resolvedPkgConfig{CFlags: cflags, LDFlags: ldflags}
		uses = append(uses, pkg.ImportPath, strings.Join(pkg.CgoPkgConfig, "\x00"), strings.Join(cflags, "\x00"), string(coutput), strings.Join(ldflags, "\x00"), string(loutput))
	}
	if len(uses) == 0 {
		return results, nil
	}
	tool, err := os.ReadFile(command[0])
	if err != nil {
		return nil, fmt.Errorf("read selected pkg-config executable %s: %w", command[0], err)
	}
	version, err := runNativeCommand(ctx, command, []string{"--version"}, nil, "", environment, exact)
	if err != nil {
		return nil, fmt.Errorf("inspect selected pkg-config executable: %w", err)
	}
	var relevantEnvironment []string
	for _, entry := range compilerEnvironment(environment, exact) {
		key, _, ok := strings.Cut(entry, "=")
		if ok && (key == "PKG_CONFIG_PATH" || key == "PKG_CONFIG_LIBDIR" || key == "PKG_CONFIG_SYSROOT_DIR" || key == "PKG_CONFIG_TOP_BUILD_DIR") {
			relevantEnvironment = append(relevantEnvironment, entry)
		}
	}
	sort.Strings(relevantEnvironment)
	digestParts := []string{hex.EncodeToString(sha256Sum(tool)), string(version), strings.Join(relevantEnvironment, "\x00")}
	digestParts = append(digestParts, uses...)
	addNativeAuthority(authorities, GoCompilerInputAuthority{Module: "cgo-toolchain", Kind: "pkg-config", Path: command[0], ResolvedPath: resolveExistingSymlinkPath(command[0]), Digest: digestStrings(digestParts...)})
	return results, nil
}

func sha256Sum(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}

func splitPkgConfigWords(input []byte) ([]string, error) {
	var fields []string
	var word strings.Builder
	var quote rune
	escaped := false
	started := false
	for _, char := range string(input) {
		if escaped {
			word.WriteRune(char)
			escaped = false
			started = true
			continue
		}
		if char == '\\' && quote != '\'' {
			escaped = true
			started = true
			continue
		}
		if quote != 0 {
			if char == quote {
				quote = 0
			} else {
				word.WriteRune(char)
			}
			started = true
			continue
		}
		if char == '\'' || char == '"' {
			quote = char
			started = true
			continue
		}
		if char == ' ' || char == '\t' || char == '\n' || char == '\r' {
			if started {
				fields = append(fields, word.String())
				word.Reset()
				started = false
			}
			continue
		}
		word.WriteRune(char)
		started = true
	}
	if escaped || quote != 0 {
		return nil, errors.New("pkg-config output has an unterminated escape or quote")
	}
	if started {
		fields = append(fields, word.String())
	}
	return fields, nil
}
