package authcli

import (
	"fmt"
	"io"
	"sort"
	"strings"

	authapp "github.com/vrooli/vrooli/internal/app/auth"
	"github.com/vrooli/vrooli/internal/cliout"
)

// RenderFailModes writes the declared fail-mode posture: the outcome for every
// decision class when an authorization dependency is unavailable.
func RenderFailModes(w io.Writer, format cliout.Format, table map[string]string) error {
	return cliout.RenderJSONOr(w, format,
		func(w io.Writer) error { return cliout.WriteJSON(w, table) },
		func(w io.Writer) error {
			rows := make([][]string, 0, len(table))
			for class, outcome := range table {
				rows = append(rows, []string{class, outcome})
			}
			sort.Slice(rows, func(i, j int) bool { return rows[i][0] < rows[j][0] })
			return cliout.RenderTable(w, []string{"Decision class", "When a dependency is unavailable"}, rows)
		})
}

func RenderStatus(w io.Writer, format cliout.Format, report authapp.Report) error {
	return cliout.RenderJSONOr(w, format,
		func(w io.Writer) error { return cliout.WriteProtoJSON(w, authStatusResponse(report)) },
		func(w io.Writer) error {
			rows := make([][]string, 0, len(report.Statuses))
			for _, s := range report.Statuses {
				signIn := strings.Join(s.Result.SignInCommand, " ")
				rows = append(rows, []string{s.Name, string(s.Result.State), s.Result.Detail, signIn})
			}
			if err := cliout.RenderTable(w, []string{"Tool", "State", "Detail", "Sign-in command"}, rows); err != nil {
				return err
			}
			signedOutOrExpired := false
			for _, s := range report.Statuses {
				switch s.Result.State {
				case authapp.StateSignedOut, authapp.StateExpired:
					signedOutOrExpired = true
				}
			}
			if signedOutOrExpired {
				_, _ = fmt.Fprintln(w, "")
				_, _ = fmt.Fprintln(w, "Tools above with state=signed_out or state=expired need attention.")
			}
			return nil
		})
}
