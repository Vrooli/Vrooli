package onboard

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/packages/proto/protogen"
)

// The tracked compatibility stamp names a selection in the publisher's home.
// Each node writes its own stamp when setup materializes the selected snapshot.
const protoSelectionPath = "packages/proto/gen/" + protogen.CompatibilityStampName

// shipPolicy includes committed files except the local Proto selection.
// New files belong if they are in a product folder and the repository
// contract allows a copy, or if they sit beside a committed file elsewhere.
// Other work in the checkout stays on the originating computer.
type shipPolicy struct {
	// folders is empty for a repository without a contract: everything belongs.
	folders []string
	leftOut []string
	secrets secretFiles
}

// neverSent is the data behind secretFiles. It is part of the program, so a
// checkout without it cannot make Bridge send everything.
//
//go:embed never_sent.json
var neverSent []byte

// secretFiles says what can hold a secret. Nothing it names is copied to
// another computer.
type secretFiles struct {
	Always      []string `json:"always"`
	Uncommitted []string `json:"uncommitted"`
	Public      []string `json:"public"`
	Holding     []struct {
		Files string `json:"files"`
		Text  string `json:"text"`
	} `json:"holding"`
	Ordinary string `json:"ordinary"`
}

// loadSecretFiles reads the rules. Rules that say nothing are refused: sending
// everything is not a safe reading of silence.
func loadSecretFiles(data []byte) (secretFiles, error) {
	var rules secretFiles
	if err := json.Unmarshal(data, &rules); err != nil {
		return secretFiles{}, fmt.Errorf("never_sent.json: %w", err)
	}
	if len(rules.Always) == 0 || len(rules.Uncommitted) == 0 || rules.Ordinary == "" {
		return secretFiles{}, errors.New("never_sent.json does not say which files can hold a secret")
	}
	for _, rule := range rules.Holding {
		if _, err := regexp.Compile(rule.Text); err != nil {
			return secretFiles{}, fmt.Errorf("never_sent.json: holding for %s: %w", rule.Files, err)
		}
	}
	return rules, nil
}

func loadShipPolicy(root string) (shipPolicy, error) {
	secrets, err := loadSecretFiles(neverSent)
	if err != nil {
		return shipPolicy{}, err
	}
	if _, err := os.Stat(filepath.Join(root, ".vrooli", "repo-contract.json")); os.IsNotExist(err) {
		return shipPolicy{secrets: secrets}, nil
	}
	contract, err := repocontract.LoadDefault(root)
	if err != nil {
		return shipPolicy{}, err
	}
	copyRules, err := contract.Profile("mini_vrooli_bundle")
	if err != nil {
		return shipPolicy{}, err
	}
	l := contract.Layout()
	return shipPolicy{
		folders: []string{l.ProjectConfigDir, l.ScenarioDir, l.ResourceDir, l.TemplateDir, l.PackageDir, l.CommandDir, l.InternalDir, l.DocsDir},
		leftOut: copyRules.Exclude,
		secrets: secrets,
	}, nil
}

func (p shipPolicy) source(committed, others []string) []string {
	files, beside := slices.Clone(committed), map[string]bool{}
	for _, file := range committed {
		beside[path.Dir(file)] = true
	}
	for _, file := range others {
		switch {
		case len(p.folders) == 0:
		case p.inProduct(file):
			if p.nodeOwned(file) {
				continue
			}
		case !strings.Contains(file, "/") || !beside[path.Dir(file)]:
			continue
		}
		files = append(files, file)
	}
	return dedupeSorted(slices.DeleteFunc(files, func(file string) bool { return file == protoSelectionPath }))
}

func (p shipPolicy) inProduct(file string) bool {
	top, _, nested := strings.Cut(file, "/")
	return nested && slices.Contains(p.folders, top)
}

// nodeOwned says that the contract leaves this path out of a copy: each computer
// has its own. Outside the product's folders nothing is the node's.
func (p shipPolicy) nodeOwned(file string) bool {
	if file == protoSelectionPath {
		return true
	}
	return p.inProduct(file) && slices.ContainsFunc(p.leftOut, func(pattern string) bool {
		matched, err := repocontract.MatchRepoGlob(pattern, file)
		return err == nil && matched
	})
}

// withoutSecrets parts a list of files to copy into what goes and what stays
// here because it can hold a secret. Every list that is sent passes through it.
func (p shipPolicy) withoutSecrets(root string, files, committed []string) (sent, held []string) {
	known := make(map[string]bool, len(committed))
	for _, file := range committed {
		known[file] = true
	}
	for _, file := range files {
		if p.secrets.may(root, file, known[file]) {
			held = append(held, file)
		} else {
			sent = append(sent, file)
		}
	}
	return sent, held
}

// may says that this file can hold a secret. Committing one does not make it
// less of one; the wider rules are for files nobody has reviewed into the
// repository.
func (s secretFiles) may(root, file string, committed bool) bool {
	name := strings.ToLower(file)
	matches := func(pattern string) bool {
		matched, err := repocontract.MatchRepoGlob(strings.ToLower(pattern), name)
		return err == nil && matched
	}
	if slices.ContainsFunc(s.Public, matches) {
		return false
	}
	if slices.ContainsFunc(s.Always, matches) || !committed && slices.ContainsFunc(s.Uncommitted, matches) {
		return true
	}
	abs := filepath.Join(root, filepath.FromSlash(file))
	info, err := os.Lstat(abs)
	if err != nil || !info.Mode().IsRegular() {
		return false // gone, or a link: a link carries a path, not contents
	}
	for _, rule := range s.Holding {
		if !matches(rule.Files) {
			continue
		}
		content, err := os.ReadFile(abs)
		if err != nil || regexp.MustCompile(rule.Text).Match(content) {
			return true
		}
	}
	ownerOnly := info.Mode().Perm()&0o077 == 0 && info.Mode().Perm()&0o111 == 0
	return ownerOnly && !committed && len(s.Ordinary) > 0 && !matches(s.Ordinary)
}
