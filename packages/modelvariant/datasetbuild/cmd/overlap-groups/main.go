// Command overlap-groups exposes the dataset builder's connected components
// to offline evaluators. It receives JSON arrays of identity keys only.
package main

import (
	"encoding/json"
	"log"
	"os"

	"github.com/vrooli/vrooli/packages/modelvariant/datasetbuild"
)

func main() {
	var keys [][]string
	if err := json.NewDecoder(os.Stdin).Decode(&keys); err != nil {
		log.Fatal(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(datasetbuild.OverlapGroups(keys)); err != nil {
		log.Fatal(err)
	}
}
