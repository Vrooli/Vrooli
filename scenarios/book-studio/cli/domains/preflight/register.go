package preflight

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"

	"github.com/vrooli/cli-core/cliapp"
)

var editionID = regexp.MustCompile(`^[0-9a-f]{64}$`)

func Register() cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "preflight", Description: "Inspect a retained edition or PDF and save review findings",
		NeedsAPI: true, DefaultSubcommand: "run", Subcommands: []cliapp.Command{{
			Name: "run", Description: "Run print preflight checks", Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "edition-or-pdf", Required: true}}}, RunCtx: run,
		}}}
}

func run(ctx cliapp.RunContext) error {
	input := ctx.Args()[0]
	request := map[string]string{}
	if editionID.MatchString(input) {
		request["edition_id"] = input
	} else {
		file, err := os.Open(input)
		if err != nil {
			return fmt.Errorf("open PDF: %w", err)
		}
		hash := sha256.New()
		_, copyErr := io.Copy(hash, file)
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		request["pdf_sha256"] = hex.EncodeToString(hash.Sum(nil))
	}
	data, err := ctx.Core().RequestRoot("POST", "/api/preflight", nil, request)
	if err != nil {
		return err
	}
	var result any
	if err := json.Unmarshal(data, &result); err != nil {
		return fmt.Errorf("decode preflight result: %w", err)
	}
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(ctx.Stdout(), string(encoded))
	return err
}
