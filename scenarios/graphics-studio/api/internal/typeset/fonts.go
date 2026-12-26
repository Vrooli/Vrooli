// Package typeset adapts the shared font registry for deterministic graphics.
package typeset

import (
	"encoding/base64"
	"fmt"
	"strings"

	designfonts "github.com/vrooli/design-fonts"
)

// FontFace contains a CSS face backed by the registry's verified local bytes.
// The caller chooses the aesthetic-specific font ID; this package owns no font
// catalogue or family aliases.
type FontFace struct {
	ID     string
	Family string
	Roles  []string
	CSS    string
}

// Fonts resolves every face from the single shared design-fonts package.
type Fonts struct {
	registry *designfonts.Registry
}

func NewFonts() (*Fonts, error) {
	registry, err := designfonts.Default()
	if err != nil {
		return nil, fmt.Errorf("typeset: load design font registry: %w", err)
	}
	return &Fonts{registry: registry}, nil
}

// Resolve returns a self-contained CSS face. The generated document uses a
// data URL, so poster rendering does not need a network or a host font install.
func (f *Fonts) Resolve(id string) (FontFace, error) {
	resolved, err := f.registry.Resolve(id)
	if err != nil {
		return FontFace{}, fmt.Errorf("typeset: %w", err)
	}
	family := cssString(resolved.Family)
	data := base64.StdEncoding.EncodeToString(resolved.Bytes)
	return FontFace{
		ID:     resolved.ID,
		Family: resolved.Family,
		Roles:  append([]string(nil), resolved.Roles...),
		CSS:    fmt.Sprintf(`@font-face{font-family:"%s";src:url(data:font/ttf;base64,%s) format("truetype");font-display:block}`, family, data),
	}, nil
}

// VerifyRenderedFamily checks the renderer's reported face against the stable
// requested ID so a silent system-font fallback cannot pass as a valid render.
func (f *Fonts) VerifyRenderedFamily(id, renderedFamily string) error {
	if err := f.registry.VerifyEmbeddedFamily(id, renderedFamily); err != nil {
		return fmt.Errorf("typeset: %w", err)
	}
	return nil
}

func cssString(value string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", "", "\r", "").Replace(value)
}
