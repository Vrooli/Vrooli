package preview

import (
	"encoding/base64"
	"fmt"
	"path/filepath"
	"strings"

	designfonts "github.com/vrooli/design-fonts"

	"react-component-library/internal/themes"
)

const (
	kitFontIDToken     = "--rcl-font-sans-id"
	kitFontFamilyToken = "--rcl-font-sans-family"
)

func registryFontCSS(repoRoot, kit string) (string, error) {
	tokensPath := filepath.Join(repoRoot, "templates", "design", kit, "adapters", "react-vite-tailwind", "tokens.css")
	tokens, err := themes.ReadTokenFile(tokensPath)
	if err != nil {
		return "", fmt.Errorf("read font tokens for %q: %w", kit, err)
	}
	var id, requestedFamily string
	for _, token := range tokens {
		switch token.Name {
		case kitFontIDToken:
			id = strings.TrimSpace(token.Value)
		case kitFontFamilyToken:
			requestedFamily = strings.Trim(strings.TrimSpace(token.Value), `"'`)
		}
	}
	if id == "" && requestedFamily == "" {
		return "", nil
	}
	if id == "" || requestedFamily == "" {
		return "", fmt.Errorf("design_fonts_request_incomplete: kit=%s id=%q family=%q", kit, id, requestedFamily)
	}
	registry, err := designfonts.Default()
	if err != nil {
		return "", fmt.Errorf("load design font registry: %w", err)
	}
	font, err := registry.Resolve(id)
	if err != nil {
		return "", err
	}
	if err := registry.VerifyEmbeddedFamily(id, requestedFamily); err != nil {
		return "", err
	}
	family := strings.NewReplacer(`\\`, `\\\\`, `"`, `\\"`, "\n", "", "\r", "").Replace(font.Family)
	data := base64.StdEncoding.EncodeToString(font.Bytes)
	return fmt.Sprintf(`@font-face{font-family:"%s";src:url(data:font/ttf;base64,%s) format("truetype");font-display:block}`+"\n", family, data), nil
}
