package cliapp

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/packages/proto/descriptorimage"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/structpb"
	_ "google.golang.org/protobuf/types/known/timestamppb"
)

func testMessageDescriptor(t *testing.T) protoreflect.MessageDescriptor {
	t.Helper()
	set := &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{{
		Name: strptr("test.proto"), Package: strptr("test"), Syntax: strptr("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{Name: strptr("Envelope"), Field: []*descriptorpb.FieldDescriptorProto{{Name: strptr("role"), JsonName: strptr("role"), Number: int32ptr(1), Label: labelptr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typeptr(descriptorpb.FieldDescriptorProto_TYPE_STRING)}}},
			{Name: strptr("Request"), Field: []*descriptorpb.FieldDescriptorProto{{Name: strptr("request"), JsonName: strptr("request"), Number: int32ptr(1), Label: labelptr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typeptr(descriptorpb.FieldDescriptorProto_TYPE_MESSAGE), TypeName: strptr(".test.Envelope")}, {Name: strptr("query"), JsonName: strptr("query"), Number: int32ptr(2), Label: labelptr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typeptr(descriptorpb.FieldDescriptorProto_TYPE_STRING)}, {Name: strptr("tags"), JsonName: strptr("tags"), Number: int32ptr(3), Label: labelptr(descriptorpb.FieldDescriptorProto_LABEL_REPEATED), Type: typeptr(descriptorpb.FieldDescriptorProto_TYPE_STRING)}, {Name: strptr("require_assertion"), JsonName: strptr("requireAssertion"), Number: int32ptr(4), Label: labelptr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typeptr(descriptorpb.FieldDescriptorProto_TYPE_BOOL)}}},
		},
	}}}
	files, err := protodesc.NewFiles(set)
	if err != nil {
		t.Fatal(err)
	}
	desc, err := files.FindDescriptorByName("test.Request")
	if err != nil {
		t.Fatal(err)
	}
	return desc.(protoreflect.MessageDescriptor)
}

func strptr(s string) *string { return &s }
func int32ptr(n int32) *int32 { return &n }
func labelptr(v descriptorpb.FieldDescriptorProto_Label) *descriptorpb.FieldDescriptorProto_Label {
	return &v
}

func typeptr(v descriptorpb.FieldDescriptorProto_Type) *descriptorpb.FieldDescriptorProto_Type {
	return &v
}

func TestResolveArgFieldLadder(t *testing.T) {
	md := testMessageDescriptor(t)
	cases := []struct {
		name   string
		arg    string
		schema ArgSchema
		want   string
		kind   string
	}{
		{name: "query", want: "query", kind: "raw_string"},
		{name: "role", want: "request.role", kind: "raw_string"},
		{name: "payload", schema: ArgSchema{Flags: []Flag{{Name: "payload", Bind: FlagBind{Field: "query", Kind: "json_inline"}}}}, want: "query", kind: "json_inline"},
		{name: "positional-bind", arg: "payload", schema: ArgSchema{Positionals: []Positional{{Name: "payload", Bind: FlagBind{Field: "query", Kind: "json_inline"}}}}, want: "query", kind: "json_inline"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			arg := tc.arg
			if arg == "" {
				arg = tc.name
			}
			resolved, err := ResolveArgField(md, arg, tc.schema)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(fieldNames(resolved.Path), "."); got != tc.want {
				t.Fatalf("path=%q want %q", got, tc.want)
			}
			if resolved.Kind != tc.kind {
				t.Fatalf("kind=%q want %q", resolved.Kind, tc.kind)
			}
		})
	}
}

func TestProtoBindingOptionsExposeRendererOverride(t *testing.T) {
	options := ProtoBindingOptions{Render: map[string]Renderer{}}
	options.Render["NotesService.ListNotes"] = func(RunContext, proto.Message) error { return nil }
	if options.Render["NotesService.ListNotes"] == nil {
		t.Fatal("renderer override was not retained")
	}
}

func TestSelectProtoBindingsForManifestDropsIntentionallyUnexposedMethods(t *testing.T) {
	available := map[string]func(RunContext) error{
		"NotesService.ListNotes":  okHandler,
		"NotesService.CreateNote": okHandler,
		"NotesService.GetNote":    okHandler,
		"NotesService.AdminOnly":  okHandler,
	}
	manifest, err := ParseManifest([]byte(validManifest))
	if err != nil {
		t.Fatal(err)
	}
	selected, err := manifest.selectProtoBindings("notes", "NotesService", available)
	if err != nil {
		t.Fatalf("select bindings: %v", err)
	}
	if len(selected) != 3 {
		t.Fatalf("selected %d bindings, want 3: %v", len(selected), selected)
	}
	if _, ok := selected["NotesService.AdminOnly"]; ok {
		t.Fatal("unexposed service method leaked into manifest-selected bindings")
	}
	if _, err := manifest.BindGroup("notes", selected); err != nil {
		t.Fatalf("selected bindings must load cleanly: %v", err)
	}
}

func TestSelectProtoBindingsForManifestRejectsWrongService(t *testing.T) {
	manifest, err := ParseManifest([]byte(validManifest))
	if err != nil {
		t.Fatal(err)
	}
	_, err = manifest.selectProtoBindings("notes", "OtherService", map[string]func(RunContext) error{})
	if err == nil || !strings.Contains(err.Error(), `owns "OtherService"`) {
		t.Fatalf("expected actionable service mismatch, got %v", err)
	}
}

func TestResolveArgFieldAgainstRealAIGatewayDescriptor(t *testing.T) {
	source, err := descriptorimage.New(descriptorimage.Config{DescriptorPath: filepath.Join("..", "..", "proto", "gen", "descriptor", "image.binpb")})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := source.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	desc, err := snapshot.Files.FindDescriptorByName("vrooli.ai_gateway.v1.routing.PreviewRouteRequest")
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := ResolveArgField(desc.(protoreflect.MessageDescriptor), "role", ArgSchema{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(fieldNames(resolved.Path), "."); got != "request.role" {
		t.Fatalf("path=%q want request.role", got)
	}
}

func fieldNames(path []protoreflect.FieldDescriptor) []string {
	out := make([]string, len(path))
	for i, field := range path {
		out[i] = string(field.Name())
	}
	return out
}

func TestResolveArgFieldTopLevelWins(t *testing.T) {
	md := testMessageDescriptor(t)
	resolved, err := ResolveArgField(md, "query", ArgSchema{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(fieldNames(resolved.Path), "."); got != "query" {
		t.Fatalf("path=%q want query", got)
	}
}

func TestResolveArgFieldUnmappedNamesArgument(t *testing.T) {
	_, err := ResolveArgField(testMessageDescriptor(t), "missing-value", ArgSchema{})
	var resolutionErr *ArgFieldResolutionError
	if !errors.As(err, &resolutionErr) {
		t.Fatalf("error=%T %v is not an ArgFieldResolutionError", err, err)
	}
	if resolutionErr.ArgumentName != "missing-value" || resolutionErr.RequestType != "test.Request" {
		t.Fatalf("resolution metadata = %+v", resolutionErr)
	}
	if !containsString(resolutionErr.Candidates, "query") || !containsString(resolutionErr.Candidates, "request.role") {
		t.Fatalf("candidate fields = %v", resolutionErr.Candidates)
	}
	if got := strings.Count(err.Error(), `argument "missing-value"`); got != 1 {
		t.Fatalf("argument appears %d times in %q", got, err)
	}
	if !strings.Contains(err.Error(), "candidate fields: request, request.role, query") {
		t.Fatalf("error=%v does not render candidates", err)
	}
}

// scalarDecodableFixture carries one field of every shape the predicate must
// classify, including the repeated-scalar case that must stay legal because a
// repeatable flag supplies it element by element.
func scalarDecodableFixture(t *testing.T) protoreflect.MessageDescriptor {
	t.Helper()
	set := &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{{
		Name: strptr("shapes.proto"), Package: strptr("shapes"), Syntax: strptr("proto3"),
		Dependency: []string{"google/protobuf/timestamp.proto", "google/protobuf/struct.proto"},
		EnumType: []*descriptorpb.EnumDescriptorProto{{
			Name:  strptr("Kind"),
			Value: []*descriptorpb.EnumValueDescriptorProto{{Name: strptr("KIND_UNSPECIFIED"), Number: int32ptr(0)}},
		}},
		MessageType: []*descriptorpb.DescriptorProto{
			{Name: strptr("Profile"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: strptr("device_name"), JsonName: strptr("deviceName"), Number: int32ptr(1), Label: labelptr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typeptr(descriptorpb.FieldDescriptorProto_TYPE_STRING)},
			}},
			{Name: strptr("Shapes"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: strptr("text"), JsonName: strptr("text"), Number: int32ptr(1), Label: labelptr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typeptr(descriptorpb.FieldDescriptorProto_TYPE_STRING)},
				{Name: strptr("kind"), JsonName: strptr("kind"), Number: int32ptr(2), Label: labelptr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typeptr(descriptorpb.FieldDescriptorProto_TYPE_ENUM), TypeName: strptr(".shapes.Kind")},
				{Name: strptr("tags"), JsonName: strptr("tags"), Number: int32ptr(3), Label: labelptr(descriptorpb.FieldDescriptorProto_LABEL_REPEATED), Type: typeptr(descriptorpb.FieldDescriptorProto_TYPE_STRING)},
				{Name: strptr("kinds"), JsonName: strptr("kinds"), Number: int32ptr(4), Label: labelptr(descriptorpb.FieldDescriptorProto_LABEL_REPEATED), Type: typeptr(descriptorpb.FieldDescriptorProto_TYPE_ENUM), TypeName: strptr(".shapes.Kind")},
				{Name: strptr("profile"), JsonName: strptr("profile"), Number: int32ptr(5), Label: labelptr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typeptr(descriptorpb.FieldDescriptorProto_TYPE_MESSAGE), TypeName: strptr(".shapes.Profile")},
				{Name: strptr("profiles"), JsonName: strptr("profiles"), Number: int32ptr(6), Label: labelptr(descriptorpb.FieldDescriptorProto_LABEL_REPEATED), Type: typeptr(descriptorpb.FieldDescriptorProto_TYPE_MESSAGE), TypeName: strptr(".shapes.Profile")},
				{Name: strptr("created_at"), JsonName: strptr("createdAt"), Number: int32ptr(7), Label: labelptr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typeptr(descriptorpb.FieldDescriptorProto_TYPE_MESSAGE), TypeName: strptr(".google.protobuf.Timestamp")},
				{Name: strptr("payload"), JsonName: strptr("payload"), Number: int32ptr(8), Label: labelptr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL), Type: typeptr(descriptorpb.FieldDescriptorProto_TYPE_MESSAGE), TypeName: strptr(".google.protobuf.Struct")},
			}},
		},
	}}}
	files, err := protodesc.NewFiles(mergeWellKnown(t, set))
	if err != nil {
		t.Fatal(err)
	}
	desc, err := files.FindDescriptorByName("shapes.Shapes")
	if err != nil {
		t.Fatal(err)
	}
	return desc.(protoreflect.MessageDescriptor)
}

func mergeWellKnown(t *testing.T, set *descriptorpb.FileDescriptorSet) *descriptorpb.FileDescriptorSet {
	t.Helper()
	for _, name := range []string{"google/protobuf/timestamp.proto", "google/protobuf/struct.proto"} {
		file, err := protoregistry.GlobalFiles.FindFileByPath(name)
		if err != nil {
			t.Fatal(err)
		}
		set.File = append([]*descriptorpb.FileDescriptorProto{protodesc.ToFileDescriptorProto(file)}, set.File...)
	}
	return set
}

func TestScalarDecodableFieldClassifiesEveryShape(t *testing.T) {
	desc := scalarDecodableFixture(t)
	tests := []struct {
		field string
		want  bool
		why   string
	}{
		{"text", true, "plain scalar"},
		{"kind", true, "enum decodes from its name"},
		{"tags", true, "repeated scalar is supplied by a repeatable flag"},
		{"kinds", true, "repeated enum is supplied by a repeatable flag"},
		{"profile", false, "a bare string cannot carry message structure"},
		{"profiles", false, "no sequence of bare strings builds a message list"},
		{"created_at", true, "Timestamp is protojson-encoded as a string"},
		{"payload", false, "Struct is a JSON object and needs a structured decoder"},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			field := desc.Fields().ByName(protoreflect.Name(tt.field))
			if field == nil {
				t.Fatalf("fixture has no field %q", tt.field)
			}
			if got := ScalarDecodableField(field); got != tt.want {
				t.Fatalf("ScalarDecodableField(%s) = %t, want %t (%s)", tt.field, got, tt.want, tt.why)
			}
		})
	}
}

func TestStructuredDecodeKindExemptsOnlyStructuredDecoders(t *testing.T) {
	for kind, want := range map[string]bool{
		"json_file": true, "json_inline": true, "raw_string": false, "": false,
	} {
		if got := StructuredDecodeKind(kind); got != want {
			t.Fatalf("StructuredDecodeKind(%q) = %t, want %t", kind, got, want)
		}
	}
}

func TestSetJSONFieldSupportsMapOfStructValues(t *testing.T) {
	descriptor := (&structpb.Struct{}).ProtoReflect().Descriptor()
	message := dynamicpb.NewMessage(descriptor)
	field := descriptor.Fields().ByName("fields")
	if field == nil || !field.IsMap() {
		t.Fatal("struct fields descriptor is not a map")
	}
	if err := setJSONField(message, field, []byte(`{"enabled":true,"count":3}`)); err != nil {
		t.Fatalf("decode map JSON: %v", err)
	}
	if got := message.Get(field).Map().Len(); got != 2 {
		t.Fatalf("map entries = %d, want 2", got)
	}
	encoded, err := protojson.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["enabled"] != true || decoded["count"] != float64(3) {
		t.Fatalf("encoded map = %#v", decoded)
	}
}

func TestSetJSONFieldDecodesScalarLists(t *testing.T) {
	descriptor := testMessageDescriptor(t)
	tags := descriptor.Fields().ByName("tags")
	message := dynamicpb.NewMessage(descriptor)
	if err := setJSONField(message, tags, []byte(`["alpha","beta"]`)); err != nil {
		t.Fatalf("decode string list: %v", err)
	}
	if got := message.Get(tags).List(); got.Len() != 2 || got.Get(0).String() != "alpha" || got.Get(1).String() != "beta" {
		t.Fatalf("tags = %v, want alpha,beta", got)
	}

	// Large integers must survive exactly (no float formatting such as 2e+06).
	location := (&descriptorpb.SourceCodeInfo_Location{}).ProtoReflect().Descriptor()
	path := location.Fields().ByName("path")
	numbers := dynamicpb.NewMessage(location)
	if err := setJSONField(numbers, path, []byte(`[2000000, 7]`)); err != nil {
		t.Fatalf("decode int list: %v", err)
	}
	if got := numbers.Get(path).List(); got.Len() != 2 || got.Get(0).Int() != 2000000 || got.Get(1).Int() != 7 {
		t.Fatalf("path = %v, want 2000000,7", got)
	}
}

func TestRepeatedFlagHydratesScalarList(t *testing.T) {
	descriptor := testMessageDescriptor(t)
	field := descriptor.Fields().ByName("tags")
	message := dynamicpb.NewMessage(descriptor)
	ctx := NewTestRunContext(TestRunContextOptions{
		Schema:    ArgSchema{Flags: []Flag{{Name: "tag", Repeated: true, Bind: FlagBind{Field: "tags"}}}},
		FlagLists: map[string][]string{"tag": {"alpha", "beta"}},
	})
	if err := hydrateProtoRequest(ctx, descriptor, message, nil); err != nil {
		t.Fatalf("hydrate repeated flag: %v", err)
	}
	values := message.Get(field).List()
	if values.Len() != 2 || values.Get(0).String() != "alpha" || values.Get(1).String() != "beta" {
		t.Fatalf("repeated values = %v, want alpha,beta", values)
	}
}

func TestParsedBooleanFlagsHydrateProtoRequest(t *testing.T) {
	descriptor := testMessageDescriptor(t)
	for _, tc := range []struct {
		name           string
		args           []string
		localOnly      bool
		required       bool
		want           bool
		wantParseError bool
	}{
		{name: "bare flag", args: []string{"--require-assertion"}, want: true},
		{name: "omitted flag"},
		{name: "local-only flag", args: []string{"--require-assertion"}, localOnly: true},
		{name: "required bare flag", args: []string{"--require-assertion"}, required: true, want: true},
		{name: "required omitted flag", required: true, wantParseError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := ArgSchema{Flags: []Flag{
				{Name: "require-assertion", Bool: true, LocalOnly: tc.localOnly, Required: tc.required},
				{Name: "query"},
				{Name: "tag", Repeated: true, Bind: FlagBind{Field: "tags"}},
			}}
			args := append(append([]string{}, tc.args...), "--query", "public", "--tag", "alpha", "--tag", "beta")
			ctx, err := parseArgs(schema, args, nil, nil, nil)
			if tc.wantParseError {
				if err == nil {
					t.Fatal("required Boolean flag omission was accepted")
				}
				return
			}
			if err != nil {
				t.Fatalf("parse arguments: %v", err)
			}
			message := dynamicpb.NewMessage(descriptor)
			if err := hydrateProtoRequest(ctx, descriptor, message, nil); err != nil {
				t.Fatalf("hydrate parsed arguments: %v", err)
			}
			if got := message.Get(descriptor.Fields().ByName("require_assertion")).Bool(); got != tc.want {
				t.Fatalf("require_assertion = %t, want %t", got, tc.want)
			}
			if got := message.Get(descriptor.Fields().ByName("query")).String(); got != "public" {
				t.Fatalf("query = %q, want public", got)
			}
			tags := message.Get(descriptor.Fields().ByName("tags")).List()
			if tags.Len() != 2 || tags.Get(0).String() != "alpha" || tags.Get(1).String() != "beta" {
				t.Fatalf("tags = %v, want alpha,beta", tags)
			}
		})
	}
}
