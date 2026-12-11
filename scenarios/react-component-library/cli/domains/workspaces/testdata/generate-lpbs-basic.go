// Run from scenarios/landing-page-business-suite/cli to regenerate the
// cross-owner consumer fixture with the LPBS package producer itself.
package main

import (
	"log"
	"os"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	presentationpackage "landing-page-business-suite/cli/domains/presentationpackage"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: generate-lpbs-basic <new-output-directory>")
	}
	document := &shared.ProductPresentationDocument{
		SchemaVersion: 1,
		Pages: []*shared.PresentationPage{{
			Id: "home", Locale: "en", Title: "A useful page", Description: "A verified semantic import",
		}},
	}
	pkg, err := presentationpackage.Build("starter", "r7", 3, document)
	if err != nil {
		log.Fatal(err)
	}
	if err := presentationpackage.Write(os.Args[1], &pkg); err != nil {
		log.Fatal(err)
	}
}
