package looks

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	looksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/looks"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"image-tools/internal/access"
	"image-tools/internal/capability"
	"image-tools/internal/steps"
)

// Preserve text and colour codes while translating legacy string settings.
func value(m capability.Manifest, key, s string) any {
	for _, field := range m.Settings {
		if field.ID != key {
			continue
		}
		switch field.Type {
		case "number", "slider":
			if n, err := strconv.ParseFloat(s, 64); err == nil {
				return n
			}
		case "switch":
			if b, err := strconv.ParseBool(s); err == nil {
				return b
			}
		}
		break
	}
	return s
}

// Keep only transport annotations in the adapter. A step revision owns the
// operations, settings, branch references and seeds.
func declaration(look *looksv1.Look) (steps.Input, error) {
	input := steps.Input{Kind: "tool", Title: look.Name, ToolName: steps.ToolName{Alias: look.Id}}
	info := proto.Clone(look).(*looksv1.Look)
	info.Name = ""
	compiled := Compile(look, "", "", true)
	for i, s := range compiled.Steps {
		m, _ := capability.Get(s.Operation)
		step := steps.Step{ID: strconv.Itoa(i + 1), Tool: s.Operation, Params: map[string]any{}}
		for key, v := range s.Params {
			step.Params[key] = value(m, key, v)
		}
		for _, binding := range info.Steps[i].Inputs {
			if binding.Name == capability.ImagePort && binding.From == "source" {
				step.From = "original"
			}
		}
		info.Steps[i].Params = nil
		info.Steps[i].Operation = ""
		input.Steps = append(input.Steps, step)
	}
	raw, err := protojson.Marshal(info)
	input.Annotation = raw
	return input, err
}
func fromRevision(p steps.Picture) (*looksv1.Look, error) {
	info := &looksv1.Look{}
	if err := protojson.Unmarshal(p.Annotation, info); err != nil {
		return nil, err
	}
	bindings := info.Steps
	info.Steps = nil
	info.Name = p.Title
	for i, s := range p.Steps {
		step := &looksv1.LookStep{}
		if i < len(bindings) {
			step = bindings[i]
		}
		step.Operation = s.Tool
		step.Kind, _ = LaneForOperation(s.Tool)
		step.Params = map[string]string{}
		for k, v := range s.Params {
			raw, ok := v.(string)
			if !ok {
				bytes, err := json.Marshal(v)
				if err != nil {
					return nil, err
				}
				raw = string(bytes)
			}
			if k == "prompt" && info.PromptTemplate != "" && raw == fillTemplate(info.PromptTemplate, "", "") {
				continue
			}
			if d, set := info.Params[k]; set && raw == d {
				continue
			}
			step.Params[k] = raw
		}
		if s.Seed != nil {
			step.Params["seed"] = strconv.FormatInt(*s.Seed, 10)
		}
		info.Steps = append(info.Steps, step)
	}
	return info, nil
}

// Import ships compiled tools in memory and migrates historical custom Looks
// exactly once, including entries archived on an earlier launch.
func (s *Store) Import(ctx context.Context) error {
	for _, key := range s.order {
		input, err := declaration(s.builtins[key])
		if err != nil {
			return err
		}
		if err = s.engine.AddBuiltin(ctx, key, input); err != nil {
			return err
		}
	}
	db := s.engine.DB
	var exists, partitioned bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='look'),
 EXISTS(SELECT 1 FROM pragma_table_info('look') WHERE name='owner_key')`).Scan(&exists, &partitioned)
	if err != nil || !exists {
		return err
	}
	owner := "'" + access.LocalOwner + "'"
	if partitioned {
		owner = "l.owner_key"
	}
	rows, err := db.QueryContext(ctx, `SELECT `+owner+`,l.json FROM look l WHERE NOT EXISTS
 (SELECT 1 FROM step_alias a WHERE a.owner_key=`+owner+` AND a.name=l.id)`)
	if err != nil {
		return err
	}
	type old struct{ owner, body string }
	var pending []old
	for rows.Next() {
		var r old
		if err = rows.Scan(&r.owner, &r.body); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, r)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, r := range pending {
		look := &looksv1.Look{}
		if err = protojson.Unmarshal([]byte(r.body), look); err != nil {
			return err
		}
		if err = s.upsert(access.WithOwner(ctx, r.owner), look); err != nil {
			return fmt.Errorf("migrate saved tool %s: %w", look.Id, err)
		}
	}
	return nil
}
