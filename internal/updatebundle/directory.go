package updatebundle

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

// DirectoryMetadata identifies a verified on-disk update.
type DirectoryMetadata struct {
	Metadata
	UIExecutable string
}

// VerifyDirectory checks a staged bundle without constructing a ZIP. The caller
// owns every file returned by open and must keep those exact files stable
// through validation and any later use of the result. If authenticated is
// supplied, each selected file must also match the authenticated archive.
func VerifyDirectory(open func(string) (*os.File, error), authenticated *Bundle) (DirectoryMetadata, error) {
	return verifyDirectory(open, authenticated, verifyExecutableReader)
}

func verifyDirectory(open func(string) (*os.File, error), authenticated *Bundle, executable func(string, io.ReaderAt, string) error) (DirectoryMetadata, error) {
	var total int64
	files := make(map[string][]byte)
	digests := make(map[string]string)
	opened := make(map[string]*os.File)
	names := append(selectedNames(installerNames, true, true), "krasis-control.exe")
	for _, name := range names {
		file, err := open(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return DirectoryMetadata{}, err
		}
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > fileLimit(name) || info.Size() > MaxExpandedBytes-total {
			return DirectoryMetadata{}, errors.Join(ErrInvalid, err)
		}
		total += info.Size()
		data := []byte{} // Presence marker for files whose bytes stay on disk.
		reader := io.LimitReader(file, info.Size()+1)
		hash := sha256.New()
		var n int64
		if name == "BUILD.json" || name == "SHA256SUMS.txt" {
			data, err = io.ReadAll(reader)
			n = int64(len(data))
			_, _ = hash.Write(data)
		} else {
			n, err = io.Copy(hash, reader)
		}
		if err != nil || n != info.Size() {
			return DirectoryMetadata{}, errors.Join(ErrInvalid, err)
		}
		var digest [sha256.Size]byte
		hash.Sum(digest[:0])
		if authenticated != nil {
			want, ok := authenticated.files[name]
			if !ok || int64(len(want)) != n || sha256.Sum256(want) != digest {
				return DirectoryMetadata{}, ErrInvalid
			}
		}
		files[name], digests[name], opened[name] = data, hex.EncodeToString(digest[:]), file
	}
	if authenticated != nil && len(files) != len(authenticated.files) {
		return DirectoryMetadata{}, ErrInvalid
	}
	bundle, err := validateFiles(files, func(name string) string { return digests[name] }, func(name string, _ []byte, revision string) error {
		return executable(name, opened[name], revision)
	})
	if err != nil {
		return DirectoryMetadata{}, err
	}
	return DirectoryMetadata{Metadata: bundle.Metadata(), UIExecutable: bundle.UIExecutable()}, nil
}
