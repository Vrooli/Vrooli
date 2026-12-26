package learningruns

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/cli-core/cliutil"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/library"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/library/library_v1connect"
	programsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs"
	programsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs/programs_v1connect"
	"google.golang.org/protobuf/types/known/structpb"
)

const (
	TaskProgram    = "portal.do-task"
	MeasureProgram = "vrooli-memory.compare-outcomes"
)

type Program struct {
	ID       string
	Status   string
	Stdout   string
	Learning string
	Digest   string
}
type ProgramRuntime interface {
	Digest(context.Context, string) (string, error)
	DeclaredExecution(context.Context, string, string) (Program, bool, error)
	RunDeclared(context.Context, string, string, string, string, map[string]any) (Program, bool, error)
	Wait(context.Context, string) (Program, bool, error)
}

type identityTransport struct{ base http.RoundTripper }

func (t identityTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.Header = r.Header.Clone()
	if token := strings.TrimSpace(os.Getenv(cliutil.EnvIdentityToken)); token != "" {
		clone.Header.Set(cliutil.HeaderAgentIdentityToken, token)
	}
	return t.base.RoundTrip(clone)
}

type connectRuntime struct {
	http     connect.HTTPClient
	base     string
	library  libraryconnect.LibraryServiceClient
	programs programsconnect.ProgramServiceClient
}

func NewConnectRuntime() ProgramRuntime {
	client := &http.Client{Timeout: 150 * time.Second, Transport: identityTransport{base: http.DefaultTransport}}
	return &connectRuntime{http: client, library: nil, programs: nil}
}
func (c *connectRuntime) resolve(ctx context.Context) error {
	if c.base != "" {
		return nil
	}
	base, err := discovery.ResolveScenarioURLDefault(ctx, "program-runtime")
	if err != nil {
		return err
	}
	c.base = strings.TrimRight(base, "/")
	c.library = libraryconnect.NewLibraryServiceClient(c.http, c.base)
	c.programs = programsconnect.NewProgramServiceClient(c.http, c.base)
	return nil
}
func (c *connectRuntime) Digest(ctx context.Context, name string) (string, error) {
	if err := c.resolve(ctx); err != nil {
		return "", err
	}
	r, err := c.library.GetLibrary(ctx, connect.NewRequest(&libraryv1.GetLibraryRequest{Name: name}))
	if err != nil {
		return "", err
	}
	if r.Msg.GetProgram() == nil || r.Msg.GetProgram().GetContentDigest() == "" {
		return "", connect.NewError(connect.CodeFailedPrecondition, errMissingDigest)
	}
	return r.Msg.GetProgram().GetContentDigest(), nil
}
func (c *connectRuntime) DeclaredExecution(ctx context.Context, name, key string) (Program, bool, error) {
	if err := c.resolve(ctx); err != nil {
		return Program{}, false, err
	}
	r, err := c.library.GetDeclaredExecution(ctx, connect.NewRequest(&libraryv1.GetDeclaredExecutionRequest{Name: name, IdempotencyKey: key}))
	if err != nil {
		return Program{}, false, err
	}
	return fromProgram(r.Msg.GetProgram()), r.Msg.GetFound(), nil
}
func (c *connectRuntime) RunDeclared(ctx context.Context, name, digest, key, deadline string, inputs map[string]any) (Program, bool, error) {
	if err := c.resolve(ctx); err != nil {
		return Program{}, false, err
	}
	values, err := structpb.NewStruct(inputs)
	if err != nil {
		return Program{}, false, err
	}
	req := &libraryv1.RunDeclaredProgramRequest{Name: name, Inputs: values, Provenance: programsv1.Provenance_PROVENANCE_OPERATOR, ExpectedDigest: digest, Async: true, IdempotencyKey: key, AdmissionDeadline: deadline, Caller: &programsv1.Caller{Harness: "portal-api"}}
	if name == TaskProgram {
		// Admission inherits only Program Runtime's existing authority for the
		// pinned declared contract. Portal does not mint or widen owner grants.
	}
	r, err := c.library.RunDeclaredProgram(ctx, connect.NewRequest(req))
	if err != nil {
		return Program{}, false, err
	}
	return fromProgram(r.Msg.GetProgram()), r.Msg.GetTerminal(), nil
}
func (c *connectRuntime) Wait(ctx context.Context, id string) (Program, bool, error) {
	if err := c.resolve(ctx); err != nil {
		return Program{}, false, err
	}
	r, err := c.programs.WaitForProgram(ctx, connect.NewRequest(&programsv1.WaitForProgramRequest{Id: id, TimeoutMillis: 120000}))
	if err != nil {
		return Program{}, false, err
	}
	return fromProgram(r.Msg.GetProgram()), r.Msg.GetTerminal(), nil
}
func fromProgram(p *programsv1.Program) Program {
	if p == nil {
		return Program{}
	}
	return Program{ID: p.GetId(), Status: p.GetStatus().String(), Stdout: p.GetStdout(), Learning: p.GetLearningJson(), Digest: p.GetProgramDigest()}
}

var errMissingDigest = errors.New("declared program has no content digest")
