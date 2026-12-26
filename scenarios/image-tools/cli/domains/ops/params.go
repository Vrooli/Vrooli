package ops

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/vrooli/cli-core/cliapp"
)

// flagKind is the scalar shape of a wire field. The generated table names one
// of these per flag; adding a kind here is the only change a new scalar type
// needs.
type flagKind uint8

const (
	flagString flagKind = iota
	flagInt32
	flagInt64
	flagDouble
	flagBool
	flagStringList
	flagInt32List
)

// flagSpec binds a CLI flag to a field of the generated settings object.
type flagSpec struct {
	Name  string
	Field string
	Kind  flagKind
}

// runSpec is one generated deterministic run command.
type runSpec struct {
	Op    string
	Flags []flagSpec
}

// buildParams writes the existing operation envelope without requiring a
// protobuf code generation step for each new pixel tool.
func buildParams(spec runSpec, ctx cliapp.RunContext) ([]byte, error) {
	fields := map[string]any{}
	for _, f := range spec.Flags {
		raw := ctx.Flag(f.Name)
		var value any
		var err error
		switch f.Kind {
		case flagBool:
			if ctx.BoolFlag(f.Name) {
				value = true
			}
		case flagStringList:
			if vs := ctx.FlagValues(f.Name); len(vs) > 0 {
				value = vs
			}
		case flagInt32List:
			var values []int
			for _, v := range ctx.FlagValues(f.Name) {
				n, e := strconv.ParseInt(v, 10, 32)
				if e != nil {
					return nil, fmt.Errorf("--%s: %w", f.Name, e)
				}
				values = append(values, int(n))
			}
			if len(values) > 0 {
				value = values
			}
		default:
			if raw == "" {
				continue
			}
			switch f.Kind {
			case flagString:
				value = raw
			case flagInt32:
				value, err = strconv.ParseInt(raw, 10, 32)
			case flagInt64:
				value, err = strconv.ParseInt(raw, 10, 64)
			case flagDouble:
				value, err = strconv.ParseFloat(raw, 64)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("--%s: %w", f.Name, err)
		}
		if value != nil {
			fields[f.Field] = value
		}
	}
	return json.Marshal(map[string]any{spec.Op: fields})
}
