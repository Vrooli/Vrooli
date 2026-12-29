package folders

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// markName is a small file in a folder that a transfer made. It holds the
// transfer's id, and is what allows the folder to be removed later. It is not
// one of the folder's own files, so it never travels with them.
const markName = ".vrooli-folder"

func isMark(name string) bool { return path.Base(name) == markName }

// Mark notes in folder that the transfer id made it.
func Mark(folder, id string) error {
	if err := os.WriteFile(filepath.Join(folder, markName), []byte(id+"\n"), 0o600); err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	return nil
}

func markOf(folder string) string {
	file := filepath.Join(folder, markName)
	if info, err := os.Lstat(file); err != nil || !info.Mode().IsRegular() || info.Size() > 200 {
		return ""
	}
	data, _ := os.ReadFile(file)
	return strings.TrimSpace(string(data))
}

// RemoveMarked removes exactly the folder that the transfer id made, with all
// that is in it now. Anything else at that path stays, and the refusal is
// ReasonNotOurs. A folder that is not there is no error: a person may have
// moved it, and then it is theirs.
func RemoveMarked(folder, id string) error {
	going := StageDir(id, folder) + "-going"
	if err := removeTree(going); err != nil { // Left by a removal that was cut off.
		return refuse(ReasonCannotWrite, "%v", err)
	}
	info, err := os.Lstat(folder)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return refuse(ReasonCannotRead, "%v", err)
	case !info.IsDir() || id == "" || markOf(folder) != id:
		return refuse(ReasonNotOurs, "%s does not carry the mark of the folder that was sent", folder)
	}
	// Out of the way first: half a folder is never seen under its name.
	if err := os.Rename(folder, going); err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	if err := removeTree(going); err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	return nil
}
