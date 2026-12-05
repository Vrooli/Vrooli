// Package requestfile reads bounded protobuf JSON requests from local files.
package requestfile

import (
	"fmt"
	"io"
	"os"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func Read(path string, message proto.Message) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open request: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return fmt.Errorf("request could not be read or exceeds 1 MiB")
	}
	if err = protojson.Unmarshal(data, message); err != nil {
		return fmt.Errorf("invalid request JSON: %w", err)
	}
	return nil
}
