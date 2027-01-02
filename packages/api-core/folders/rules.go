package folders

import (
	"path"
	"strings"
	"unicode/utf8"
)

const maxNameBytes = 255

// CheckPath refuses a manifest path that could leave the folder, or that the
// operating system named by goos cannot hold as written. Paths use forward
// slashes on every platform.
func CheckPath(goos, name string) error {
	switch {
	case name == "" || name == ".":
		return refuse(ReasonPathRefused, "empty path")
	case !utf8.ValidString(name):
		return refuse(ReasonNameRefused, "%q is not valid text", name)
	case strings.ContainsRune(name, 0):
		return refuse(ReasonPathRefused, "%q contains a zero byte", name)
	case path.IsAbs(name) || path.Clean(name) != name || name == ".." || strings.HasPrefix(name, "../"):
		return refuse(ReasonPathRefused, "%q is not a plain path inside the folder", name)
	}
	for _, part := range strings.Split(name, "/") {
		if len(part) > maxNameBytes {
			return refuse(ReasonNameRefused, "%q is too long", part)
		}
		if goos == "windows" {
			if err := checkWindowsName(part, name); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkWindowsName covers both names Windows cannot store and names it would
// read as something else: a separator, a drive, a data stream or a device.
func checkWindowsName(part, whole string) error {
	if strings.ContainsAny(part, `\:`) {
		return refuse(ReasonPathRefused, "%q would leave the folder on Windows", whole)
	}
	if strings.ContainsAny(part, `<>"|?*`) || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
		return refuse(ReasonNameRefused, "Windows cannot store the name %q", whole)
	}
	for _, r := range part {
		if r < 0x20 {
			return refuse(ReasonNameRefused, "Windows cannot store the name %q", whole)
		}
	}
	stem, _, _ := strings.Cut(part, ".")
	switch stem = strings.ToUpper(strings.TrimRight(stem, " ")); stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return refuse(ReasonPathRefused, "%q is a device name on Windows", whole)
	}
	if runes := []rune(stem); len(runes) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && strings.ContainsRune("0123456789¹²³", runes[3]) {
		return refuse(ReasonPathRefused, "%q is a device name on Windows", whole)
	}
	return nil
}

// CheckLink refuses a link that can reach outside the folder.
//
// Leading ".." parts climb real directories, because a manifest never lists
// anything beneath a link. After the first ordinary part the target may pass
// through another link, where ".." would no longer mean what it says, so ".."
// is refused from there on. Every link then ends inside the folder, whatever
// order they are followed in.
func CheckLink(goos, name, target string) error {
	outside := func() error { return refuse(ReasonLinkRefused, "%q points outside the folder", name) }
	if target == "" || !utf8.ValidString(target) || strings.ContainsRune(target, 0) || path.IsAbs(target) {
		return outside()
	}
	if goos == "windows" && strings.ContainsAny(target, `\:`) {
		return outside()
	}
	depth := strings.Count(name, "/")
	descending := false
	for _, part := range strings.Split(target, "/") {
		switch part {
		case "", ".":
		case "..":
			if descending || depth == 0 {
				return outside()
			}
			depth--
		default:
			descending = true
			if goos == "windows" {
				if err := checkWindowsName(part, name); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// treeRules checks entries one at a time in manifest order. Each entry must
// sit directly in a directory already listed and still open, and names must
// rise within it. That leaves no way to repeat a path or to list something
// beneath a file or a link, and needs memory only for the current depth.
type treeRules struct {
	goos string
	open []openDir
}

type openDir struct{ path, last string }

func newTreeRules(goos string) *treeRules {
	return &treeRules{goos: goos, open: []openDir{{path: "."}}}
}

func (t *treeRules) check(e Entry) error {
	if err := CheckPath(t.goos, e.Path); err != nil {
		return err
	}
	parent, base := path.Dir(e.Path), path.Base(e.Path)
	for len(t.open) > 0 && t.open[len(t.open)-1].path != parent {
		t.open = t.open[:len(t.open)-1]
	}
	if len(t.open) == 0 {
		return refuse(ReasonPathRefused, "%q is not inside a listed directory", e.Path)
	}
	current := &t.open[len(t.open)-1]
	if base <= current.last {
		return refuse(ReasonPathRefused, "%q is out of order", e.Path)
	}
	current.last = base
	switch e.Kind {
	case KindDir:
		t.open = append(t.open, openDir{path: e.Path})
	case KindLink:
		return CheckLink(t.goos, e.Path, e.Target)
	case KindFile:
		if e.Size < 0 || len(e.SHA256) != 64 {
			return refuse(ReasonBadDescriptor, "%q has no size or hash", e.Path)
		}
	default:
		return refuse(ReasonBadDescriptor, "%q has an unknown kind", e.Path)
	}
	return nil
}
