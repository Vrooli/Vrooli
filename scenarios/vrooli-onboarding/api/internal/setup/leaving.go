package setup

import (
	"context"
	"fmt"

	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
)

// Installed is what Vrooli wrote down about putting itself on this computer.
type Installed struct {
	Programs, Files, Folders, Services int
	// Packages were put on by Vrooli and go with it. Kept were here before, or
	// nobody wrote down who put them on.
	Packages, Kept []string
	// DataFolder is where the person's own things are.
	DataFolder string
}

// HostChange is one change to the computer itself.
type HostChange struct {
	Name, Description string
	// Known is false when it could not be checked whether the change was made.
	Known bool
}

// Leaving says what taking Vrooli off would do. It changes nothing.
type Leaving interface {
	Installed(ctx context.Context) (Installed, error)
	HostChanges(ctx context.Context) ([]HostChange, error)
	// Command is the line a person runs in their own terminal.
	Command() string
}

// GetLeaving lists what goes, what stays, and what nobody can take back from here.
func (s *Service) GetLeaving(ctx context.Context) (*setupv1.GetLeavingResponse, error) {
	there, err := s.Leaving.Installed(ctx)
	if err != nil {
		return nil, fmt.Errorf("we cannot read what was installed: %w", err)
	}
	answer := &setupv1.GetLeavingResponse{Computer: s.Library.ThisComputer(), Command: s.Leaving.Command()}
	add := func(list *[]*setupv1.LeavingItem, label, detail string) {
		*list = append(*list, &setupv1.LeavingItem{Label: label, Detail: detail})
	}
	if there.Services > 0 {
		add(&answer.Goes, "Starting with this computer", count(there.Services, "startup entry", "startup entries"))
	}
	if there.Programs > 0 {
		add(&answer.Goes, "The programs of Vrooli", count(there.Programs, "program", "programs"))
	}
	if there.Files+there.Folders > 0 {
		add(&answer.Goes, "Their files", count(there.Files, "file", "files")+" and "+count(there.Folders, "folder", "folders"))
	}
	if len(there.Packages) > 0 {
		add(&answer.Goes, "What Vrooli added for itself", joined(there.Packages))
	}
	add(&answer.Stays, "What you made with your apps", "It stays in "+there.DataFolder+", unless it is in one of the folders above. The first step lists every folder, and removes nothing.")
	add(&answer.Stays, "Your coding agents' own sign-ins", "Vrooli never changed them.")
	if len(there.Kept) > 0 {
		add(&answer.Stays, "What was here before Vrooli", joined(there.Kept))
	}
	changes, err := s.Leaving.HostChanges(ctx)
	if err != nil {
		add(&answer.CannotUndo, "Changes to this computer", "We could not check which were made.")
		return answer, nil
	}
	for _, change := range changes {
		detail := change.Description
		if !change.Known {
			detail += " We could not check whether this was done."
		}
		add(&answer.CannotUndo, change.Name, detail)
	}
	return answer, nil
}

func count(number int, one, many string) string {
	if number == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", number, many)
}
