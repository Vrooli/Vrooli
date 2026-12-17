package storage

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

func openArtifactSource(source string) (*os.File, error) {
	dir, err := OpenAssetDirectory(filepath.Dir(source))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return OpenAssetFile(dir, filepath.Base(source))
}

// CopyArtifactFile materializes a folder export without publishing a new object.
func CopyArtifactFile(source, destination string) error {
	in, err := openArtifactSource(source)
	if err != nil {
		return err
	}
	defer in.Close()
	return CopyArtifactReader(in, destination)
}

// CopyArtifactReader preserves a previous export if the download fails.
func CopyArtifactReader(source io.Reader, destination string) error {
	dir, err := OpenAssetDirectory(filepath.Dir(destination))
	if err != nil {
		return err
	}
	defer dir.Close()
	return replaceAsset(dir, filepath.Base(destination), source, nil)
}

// Stage and rename in the same open parent. Validate the complete transfer
// and any lease before replacing the destination.
func replaceAsset(dir *os.Root, leaf string, source io.Reader, validate func(int64) error) error {
	if !ValidAssetPath(leaf) {
		return ErrInvalidAsset
	}
	if info, err := dir.Lstat(leaf); err == nil && !info.Mode().IsRegular() {
		return ErrInvalidAsset
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	temp := ".upload-" + uuid.NewString()
	out, err := dir.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(temp)
	n, err := CopyReaderToOpenFile(source, out)
	if err != nil {
		return err
	}
	if validate != nil {
		if err := validate(n); err != nil {
			return err
		}
	}
	return dir.Rename(temp, leaf)
}

// CopyReaderToOpenFile owns one stream transfer and closes the destination.
// The caller owns the path lifecycle.
func CopyReaderToOpenFile(source io.Reader, out *os.File) (int64, error) {
	if source == nil || out == nil {
		if out != nil {
			_ = out.Close()
		}
		return 0, os.ErrInvalid
	}
	n, err := io.Copy(out, source)
	return n, errors.Join(err, out.Close())
}
