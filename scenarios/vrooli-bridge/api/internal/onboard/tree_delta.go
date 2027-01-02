package onboard

// A working-tree ship makes the node's checkout equal to the snapshot IN PLACE.
// The node says which of the files it already has, only the others are sent, and
// what an earlier version left behind is removed afterwards. So a ship that
// breaks off costs only what was still missing, and a running node is never
// without its source in between.
//
// Removed is only what Bridge delivered, or what the checkout there has
// committed, and only while it is still exactly that. Everything else stays: a
// file somebody changed or made on that computer, every ignored path (databases,
// build output, node_modules), what the contract leaves out of a copy, and .git.
// A former design swapped the whole directory and deleted 13 databases that way
// (2026-09-15).
//
// What was delivered to each node directory is remembered here (shipRecord).
// Without that record nothing is removed.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The node's answer about the files it has: a line of sha256sum for each one,
// one line with the first marker for each one that may be run, and for a link the
// second one with its target, a tab and its name.
const (
	syncExecMarker = "VBSYNCEXEC="
	syncLinkMarker = "VBSYNCLINK="
)

var syncHashLine = regexp.MustCompile(`^([0-9a-f]{64}) [ *](.+)$`)

// shipRecord is what the control plane delivered to one node directory.
type shipRecord struct {
	Dest string `json:"dest"`
	// Entries maps a file to its fingerprint, or to several with spaces between
	// them after a ship that broke off: any of them may be there.
	Entries map[string]string `json:"entries"`
	At      time.Time         `json:"at"`
}

// expect notes that this version of the file is about to be sent.
func (r shipRecord) expect(file, fingerprint string) {
	if before := strings.Fields(r.Entries[file]); !slices.Contains(before, fingerprint) {
		r.Entries[file] = strings.Join(append(before, fingerprint), " ")
	}
}

// sent says whether what the node has now is what was delivered.
func (r shipRecord) sent(file, now, targetOS string) bool {
	return slices.ContainsFunc(strings.Fields(r.Entries[file]), func(fingerprint string) bool {
		return asOn(targetOS, fingerprint) == now
	})
}

// sameContent is sent without the executable bit, which setup may change.
func (r shipRecord) sameContent(file, now string) bool {
	return slices.ContainsFunc(strings.Fields(r.Entries[file]), func(fingerprint string) bool { return sameContent(fingerprint, now) })
}

// sameContent compares two fingerprints without the executable bit.
func sameContent(a, b string) bool {
	return len(a) > 2 && len(b) > 2 && a[0] == b[0] && a[2:] == b[2:]
}

// asOn is a fingerprint as the node reports it: Windows knows no executable bit.
func asOn(targetOS, fingerprint string) string {
	if targetOS == "windows" {
		return strings.Replace(fingerprint, "fx:", "f-:", 1)
	}
	return fingerprint
}

// shipRecordStore persists ship records on the control plane.
type shipRecordStore interface {
	Load(key string) (shipRecord, bool)
	Save(key string, record shipRecord) error
}

// fileShipRecordStore keeps one JSON record per node directory under dir.
type fileShipRecordStore struct {
	dir string
}

func (s fileShipRecordStore) path(key string) string {
	return filepath.Join(s.dir, key+".json")
}

func (s fileShipRecordStore) Load(key string) (shipRecord, bool) {
	data, err := os.ReadFile(s.path(key))
	if err != nil {
		return shipRecord{}, false
	}
	var record shipRecord
	if err := json.Unmarshal(data, &record); err != nil || record.Entries == nil {
		return shipRecord{}, false
	}
	return record, true
}

func (s fileShipRecordStore) Save(key string, record shipRecord) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".ship-record-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), s.path(key))
}

// shipRecordKey names the record for one SSH identity and node directory.
func shipRecordKey(conn Conn, dest string) string {
	sum := sha256.Sum256([]byte(conn.User + "@" + conn.Host + ":" + strconv.Itoa(conn.Port) + "|" + dest))
	return hex.EncodeToString(sum[:16])
}

// nodeFiles is what a node has of the snapshot: path to fingerprint, in the
// form of digestFileEntries.
type nodeFiles map[string]string

// read takes in one line of the node's answer. A name sha256sum has to escape
// is not understood, so that file is sent again.
func (n nodeFiles) read(line string) {
	line = strings.TrimSuffix(line, "\r")
	if name, ok := strings.CutPrefix(line, syncExecMarker); ok {
		if known, ok := n[name]; ok {
			n[name] = strings.Replace(known, "f-:", "fx:", 1)
		}
		return
	}
	if link, ok := strings.CutPrefix(line, syncLinkMarker); ok {
		if target, name, ok := strings.Cut(link, "\t"); ok {
			sum := sha256.Sum256([]byte(target))
			n[name] = "l-:" + hex.EncodeToString(sum[:])
		}
		return
	}
	if m := syncHashLine.FindStringSubmatch(line); m != nil {
		n[m[2]] = "f-:" + m[1]
	}
}

// missing returns the files the node lacks or has in another form.
func (n nodeFiles) missing(files []string, entries map[string]string, targetOS string) []string {
	var out []string
	for _, file := range files {
		want := asOn(targetOS, entries[file])
		if want == "" || n[file] != want {
			out = append(out, file)
		}
	}
	return out
}

// leftovers splits what is to be removed from the node: first what stands in
// the way of a new file (a file where a folder is needed, or the reverse), and
// after the transfer all the rest.
func leftovers(files, candidates []string) (before, after []string) {
	current, folders := make(map[string]bool, len(files)), map[string]bool{}
	for _, file := range files {
		current[file] = true
		for dir := path.Dir(file); dir != "." && !folders[dir]; dir = path.Dir(dir) {
			folders[dir] = true
		}
	}
	for _, old := range dedupeSorted(candidates) {
		if current[old] || !safeShipPath(old) {
			continue
		}
		blocks := folders[old]
		for dir := path.Dir(old); dir != "." && !blocks; dir = path.Dir(dir) {
			blocks = current[dir]
		}
		if blocks {
			before = append(before, old)
		} else {
			after = append(after, old)
		}
	}
	return before, after
}

// safeShipPath accepts only a clean relative path inside the checkout. Records
// are written by this control plane, but a deletion is the one operation that
// must never be able to leave the checkout.
func safeShipPath(rel string) bool {
	if rel == "" || strings.ContainsRune(rel, 0) || strings.HasPrefix(rel, "/") || strings.Contains(rel, `\`) {
		return false
	}
	if path.Clean(rel) != rel {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if part == ".." || part == "." {
			return false
		}
	}
	return true
}

func nulList(files []string) []byte {
	var b bytes.Buffer
	for _, file := range files {
		b.WriteString(file)
		b.WriteByte(0)
	}
	return b.Bytes()
}

// ---- remote commands ----
//
// Every POSIX command starts from the same destination and marker names. The
// commands run in the node user's login shell (zsh on macOS), so they avoid
// unmatched globs and keep shell-specific syntax inside explicit `sh -c`.

func posixTreePrelude(destDir string) string {
	assign := `dest="$HOME/vrooli"`
	if d := strings.TrimSpace(destDir); d != "" {
		assign = "dest=" + shellQuote(d)
	}
	return assign + `; parent=$(dirname "$dest"); base=$(basename "$dest")`
}

// buildTreeProbeCommand ensures the destination exists, removes what retired
// designs left beside it, and reports the destination.
func buildTreeProbeCommand(destDir, targetOS string) string {
	if targetOS == "windows" {
		return windowsTreeCommand(destDir, `New-Item -ItemType Directory -Force -Path $dest | Out-Null; Get-ChildItem -Force -LiteralPath $parent -Filter ('.'+$base+'.bridge-*') | Remove-Item -Recurse -Force; [Console]::WriteLine('`+syncDestMarker+`'+$dest)`)
	}
	return posixTreePrelude(destDir) + `; mkdir -p "$dest" && find "$parent" -maxdepth 1 \( -name ".$base.bridge-sync-*" -o -name ".$base.bridge-old-*" -o -name ".$base.bridge-ship-digest" \) -exec rm -rf {} + ; printf '` + syncDestMarker + `%s\n' "$dest"`
}

// buildTreeInventoryCommand reports which of the NUL-separated paths on stdin
// the node has, and with what content. Nothing is changed.
func buildTreeInventoryCommand(destDir, targetOS string) string {
	if targetOS == "windows" {
		return windowsTreeCommand(destDir, `$sha=[Security.Cryptography.SHA256]::Create(); foreach($p in [Console]::In.ReadToEnd().Split([char]0)){ if($p){ $f=Join-Path $dest $p; if(Test-Path -LiteralPath $f -PathType Leaf){ $s=[IO.File]::OpenRead($f); try{$h=[BitConverter]::ToString($sha.ComputeHash($s)).Replace('-','').ToLower()}finally{$s.Dispose()}; [Console]::WriteLine($h+'  '+$p) } } }`)
	}
	kind := `for p do if [ -L "$p" ]; then printf "` + syncLinkMarker + `%s\t%s\n" "$(readlink "$p")" "$p"; elif [ -x "$p" ]; then printf "` + syncExecMarker + `%s\n" "$p"; fi; done`
	return posixTreePrelude(destDir) + `; cd "$dest" && list=$(mktemp) && cat > "$list" && { if command -v sha256sum >/dev/null 2>&1; then xargs -0 sha256sum -- < "$list" 2>/dev/null; else xargs -0 shasum -a 256 -- < "$list" 2>/dev/null; fi; xargs -0 sh -c ` + shellQuote(kind) + ` sh < "$list"; rm -f "$list"; }`
}

// What a checkout with Git can say about its own files.
const (
	listCommitted = "-c"
	listChanged   = "-m" // committed, but changed or not there
)

// buildTreeListCommand lists one of these kinds; a checkout without Git answers
// nothing.
func buildTreeListCommand(destDir, targetOS, kind string) string {
	if targetOS == "windows" {
		return windowsTreeCommand(destDir, `if(Test-Path -LiteralPath (Join-Path $dest '.git')){ git -C $dest -c core.quotepath=off ls-files `+kind+` }`)
	}
	return posixTreePrelude(destDir) + `; if [ -e "$dest/.git" ]; then git -C "$dest" -c core.quotepath=off ls-files ` + kind + `; fi`
}

// buildTreeFoldersCommand names the folders directly in the checkout.
func buildTreeFoldersCommand(destDir, targetOS string) string {
	if targetOS == "windows" {
		return windowsTreeCommand(destDir, `Get-ChildItem -Force -Directory -LiteralPath $dest | Where-Object { $_.Name -ne '.git' } | ForEach-Object { [Console]::WriteLine($_.Name) }`)
	}
	return posixTreePrelude(destDir) + `; cd "$dest" && find . -mindepth 1 -maxdepth 1 -type d ! -name .git | sed 's|^\./||'`
}

// buildTreeKeepCommand copies the NUL-separated paths on stdin to a folder of
// that day beside the checkout, and reports the folder.
func buildTreeKeepCommand(destDir, targetOS, day string) string {
	if targetOS == "windows" {
		return windowsTreeCommand(destDir, `$keep=Join-Path $parent ($base+'-kept\`+day+`'); foreach($p in [Console]::In.ReadToEnd().Split([char]0)){ if($p){ $t=Join-Path $keep $p; New-Item -ItemType Directory -Force -Path (Split-Path -Parent $t) | Out-Null; Copy-Item -LiteralPath (Join-Path $dest $p) -Destination $t } }; [Console]::WriteLine('`+syncDestMarker+`'+$keep)`)
	}
	script := `for p do mkdir -p "$keep/$(dirname "$p")" && cp -pP -- "$p" "$keep/$p" || exit 1; done`
	return posixTreePrelude(destDir) + `; keep="$parent/$base-kept/` + day + `"; export keep; cd "$dest" && xargs -0 sh -c ` + shellQuote(script) + ` sh && printf '` + syncDestMarker + `%s\n' "$keep"`
}

// buildTreeDeleteCommand removes the NUL-separated relative paths on stdin and
// any directory those removals left empty.
func buildTreeDeleteCommand(destDir, targetOS string) string {
	if targetOS == "windows" {
		return windowsTreeCommand(destDir, `$list=[Console]::In.ReadToEnd(); foreach($p in $list.Split([char]0)){ if($p){ $f=Join-Path $dest $p; if(Test-Path -LiteralPath $f -PathType Leaf){Remove-Item -Force -LiteralPath $f} } }`)
	}
	script := `for p do rm -f -- "$p"; d=$(dirname -- "$p"); while [ "$d" != . ] && [ "$d" != / ] && rmdir -- "$d" 2>/dev/null; do d=$(dirname -- "$d"); done; done`
	return posixTreePrelude(destDir) + `; cd "$dest" && xargs -0 sh -c ` + shellQuote(script) + ` sh`
}

// buildTreeExtractCommand writes the compressed tar on stdin into the checkout.
// -U unlinks each file before writing it, so a running process keeps the inode
// it opened instead of seeing its file rewritten underneath it.
func buildTreeExtractCommand(destDir, targetOS string) string {
	if targetOS == "windows" {
		return windowsTreeCommand(destDir, `New-Item -ItemType Directory -Force -Path $dest | Out-Null; tar.exe -xzUf - -C $dest; if($LASTEXITCODE -ne 0){exit $LASTEXITCODE}`)
	}
	return posixTreePrelude(destDir) + `; mkdir -p "$dest" && tar -xzUf - -C "$dest"`
}

func windowsTreeCommand(destDir, body string) string {
	dest := strings.TrimSpace(destDir)
	assign := `$dest='` + windowsPowerShellLiteral(dest) + `'`
	if dest == "" {
		assign = `$dest=$env:USERPROFILE+'\vrooli'`
	} else if strings.HasPrefix(dest, "$env:") {
		assign = `$dest=` + dest
	}
	return `powershell.exe -NoProfile -NonInteractive -Command "$ErrorActionPreference='Stop'; ` + assign + `; $parent=Split-Path -Parent $dest; $base=Split-Path -Leaf $dest; ` + body + `"`
}

// shipSummary renders the step detail for a completed ship.
func shipSummary(res SyncResult, snapshotFiles int, held []string) string {
	text := fmt.Sprintf("sent %d of %d file(s) (%s), removed %d", res.FilesTransferred, snapshotFiles, humanBytes(res.BytesTransferred), res.FilesDeleted)
	if len(held) > 0 {
		text += "; kept here because it may hold a secret: " + nameSome(held)
	}
	if len(res.Kept) > 0 {
		text += "; changed over there and left alone: " + nameSome(res.Kept)
	}
	if len(res.Replaced) > 0 {
		text += "; changed over there and replaced, their versions are in " + res.KeptIn + ": " + nameSome(res.Replaced)
	}
	if len(res.Unrecorded) > 0 {
		text += "; nothing was removed, because no earlier sending is on record. These folders over there may hold older copies: " + nameSome(res.Unrecorded)
	}
	return text
}

// nameSome names a few and counts the rest.
func nameSome(names []string) string {
	const few = 5
	if len(names) <= few {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:few], ", "), len(names)-few)
}
