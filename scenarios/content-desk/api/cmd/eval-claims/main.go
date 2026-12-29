// Command eval-claims checks citation anchors through Content Desk's library.
// Each invocation has a private database. No scenario config, network or saved drafts.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"

	"content-desk/internal/claims"
	localdb "content-desk/internal/database"
	"github.com/vrooli/api-core/database"
	_ "modernc.org/sqlite"
)

type request struct {
	Body      string
	Reference string
	Claims    []struct {
		Claim   string
		Covered bool
		Span    []int
	} `json:"evidence_claims"`
}

func run(ctx context.Context, input io.Reader, output io.Writer) error {
	var in request
	if err := json.NewDecoder(input).Decode(&in); err != nil {
		return err
	}
	if in.Body == "" || in.Reference == "" || len(in.Claims) == 0 {
		return errors.New("body, reference and declared evidence claims required")
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(localdb.SystemSchema), database.SchemaProviderFunc(claims.Schema)); err != nil {
		return err
	}
	library := claims.NewLibrary(db, nil)
	const draft = "sample"
	for _, hit := range in.Claims {
		if !hit.Covered {
			continue
		}
		if len(hit.Span) != 2 {
			return claims.ErrInvalidAnchor
		}
		claim, err := library.Create(ctx, claims.Claim{Statement: hit.Claim, Kind: claims.KindCapability}, claims.Evidence{Kind: claims.EvidenceKindCitation, Reference: in.Reference})
		if err != nil {
			return err
		}
		if err := library.Cite(ctx, claims.Citation{DraftID: draft, ClaimID: claim.ID, Start: hit.Span[0], End: hit.Span[1]}, in.Body); err != nil {
			return err
		}
	}
	supported, uncovered, err := library.Coverage(ctx, draft, in.Body)
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(map[string]any{"supportedSpans": supported, "uncoveredSpans": uncovered, "allDeclaredCited": len(supported) == len(in.Claims)})
}

func main() {
	if err := run(context.Background(), os.Stdin, os.Stdout); err != nil {
		log.Fatal(err)
	}
}
