package skills

import (
	"flag"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliutil"

	clitest "prompt-manager/cli/internal/testutil"
)

func TestReadLineRangePagesWithTheNextCommand(t *testing.T) {
	text := "one\ntwo\nthree\nfour\nfive\n"
	page, err := parseLineRange("2-3")
	if err != nil {
		t.Fatal(err)
	}
	fs := flag.NewFlagSet("read", flag.ContinueOnError)
	fs.String("resolve", "auto", "")
	fs.String("output", "auto", "")
	fs.String("format", "xml", "")
	fs.String("scope", "", "")
	fs.String("lines", "", "")
	fs.Bool("with-scope", false, "")
	if err := cliutil.ParseInterspersed(fs, []string{"adaptive-research", "--lines", "2-3", "--resolve", "name", "--output", "combined", "--scope", "true", "--with-scope"}); err != nil {
		t.Fatal(err)
	}
	next := readPageCommand(fs.Args(), fs)
	got := page.render(text, next)
	want := "     2\ttwo\n     3\tthree\n[lines 2-3 of 5; next: prompt-manager skill read adaptive-research --output='combined' --resolve='name' --scope='true' --with-scope --lines 4-5]\n"
	if got != want {
		t.Fatalf("page 2-3:\n%q\nwant\n%q", got, want)
	}

	last, _ := parseLineRange("4-160")
	if got := last.render(text, next); !strings.HasSuffix(got, "[lines 4-5 of 5; end of output]\n") || !strings.HasPrefix(got, "     4\tfour\n") {
		t.Fatalf("last page = %q", got)
	}
	beyond, _ := parseLineRange("9-10")
	if got := beyond.render(text, next); got != "[lines 9-10 requested; the output has 5 lines]\n" {
		t.Fatalf("beyond end = %q", got)
	}
	for _, bad := range []string{"0-5", "5-2", "x", "3-y"} {
		if _, err := parseLineRange(bad); err == nil {
			t.Errorf("--lines %s accepted", bad)
		}
	}
	fs = flag.NewFlagSet("read", flag.ContinueOnError)
	fs.String("format", "xml", "")
	fs.String("lines", "", "")
	if err := cliutil.ParseInterspersed(fs, []string{"--format", "markdown", "--lines=1-9", "a", "b"}); err != nil {
		t.Fatal(err)
	}
	if got := readPageCommand(fs.Args(), fs); got != "prompt-manager skill read a b --format='markdown'" {
		t.Fatalf("readPageCommand = %q", got)
	}
}

func TestCmdReadParsesInterspersedFlagsAndPreservesPageCommand(t *testing.T) {
	ctx := clitest.NewContext(t)
	ctx.Respond("POST", "/skills/read", ReadResponse{Output: "combined", Combined: "one\ntwo\n"})

	stdout, _, err := clitest.Output(t, func() error {
		return cmdRead(ctx, []string{"tidiness", "--lines=1-1", "--output=combined", "--resolve=name"})
	})
	if err != nil {
		t.Fatalf("cmdRead: %v", err)
	}
	if !strings.Contains(stdout, "[lines 1-1 of 2; next: prompt-manager skill read tidiness --output='combined' --resolve='name' --lines 2-2]") {
		t.Fatalf("page output lost next command or interspersed flags: %q", stdout)
	}
	request := ctx.LastRequest()
	payload, ok := request.Payload.(ReadRequest)
	if !ok || strings.Join(payload.Identifiers, ",") != "tidiness" || payload.Output != "combined" || payload.Resolve != "name" {
		t.Fatalf("interspersed args produced request %#v", request)
	}
}
