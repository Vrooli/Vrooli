package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/proto/descriptorimage"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

// Proto Health checks the defining domain. These records also have a narrower
// contract here: only the domain and its public API may reference them. Check
// the committed image so a new consumer outside this binary is visible too.
func TestV1DomainRecordsAreAPIProjections(t *testing.T) {
	root := configRepoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "scenarios/agent-manager/.vrooli/proto-health-exceptions.json"))
	require.NoError(t, err)
	var register struct {
		Exceptions []struct {
			Owner   string   `json:"owner_domain"`
			Names   []string `json:"message_full_names"`
			Expires string   `json:"expires"`
		} `json:"exceptions"`
	}
	require.NoError(t, json.Unmarshal(raw, &register))
	source, err := descriptorimage.New(descriptorimage.Config{DescriptorPath: filepath.Join(root, "packages/proto/gen/descriptor/image.binpb")})
	require.NoError(t, err)
	image, err := source.Snapshot()
	require.NoError(t, err)

	const prefix = "agent-manager/v1/"
	consumers := map[string]map[string]bool{}
	var legacy []string
	for _, entry := range register.Exceptions {
		if entry.Owner == "" {
			require.NotEmpty(t, entry.Expires)
			legacy = append(legacy, entry.Names...)
			continue
		}
		require.Equal(t, "domain", entry.Owner)
		require.Empty(t, entry.Expires)
		for _, name := range entry.Names {
			definition, err := image.Files.FindDescriptorByName(protoreflect.FullName(name))
			require.NoError(t, err)
			require.True(t, strings.HasPrefix(definition.ParentFile().Path(), prefix+entry.Owner+"/"), name)
			require.NotContains(t, consumers, name)
			consumers[name] = map[string]bool{}
		}
	}
	require.ElementsMatch(t, []string{"agent_manager.v1.Run", "agent_manager.v1.RunEvent", "agent_manager.v1.ExecutionPolicySnapshot"}, legacy)
	require.NotEmpty(t, consumers)
	for _, file := range image.Descriptor.File {
		relative, local := strings.CutPrefix(file.GetName(), prefix)
		if !local {
			continue
		}
		domain, _, _ := strings.Cut(relative, "/")
		record := func(typeName string) {
			if used := consumers[strings.TrimPrefix(typeName, ".")]; used != nil {
				used[domain] = true
			}
		}
		var visit func([]*descriptorpb.DescriptorProto)
		visit = func(messages []*descriptorpb.DescriptorProto) {
			for _, message := range messages {
				for _, field := range message.Field {
					record(field.GetTypeName())
				}
				visit(message.NestedType)
			}
		}
		visit(file.MessageType)
		for _, service := range file.Service {
			for _, method := range service.Method {
				record(method.GetInputType())
				record(method.GetOutputType())
			}
		}
	}
	for name, used := range consumers {
		require.Equal(t, map[string]bool{"api": true, "domain": true}, used, "review V1 consumers of %s", name)
	}
}
