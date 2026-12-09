package clipboardshelf

import (
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/securefs"
)

const replayFile = "clipboard-shelf-local-copy"

// Some compositors cache the clipboard's text or PNG and re-offer it without
// the original MIME marker when the owner exits. Keep fingerprints of the new
// and previous shelf copies so neither can escape during an ownership change.
type fingerprints [2][sha256.Size]byte

// PublishLocalCopy records the bytes before offering them to other applications.
// The workspace serializes publication and restores history if the offer fails.
func PublishLocalCopy(base string, draft Draft, publish func() error) error {
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		return err
	}
	defer dir.Close()
	previous, err := readFingerprints(dir)
	if err != nil {
		return err
	}
	fingerprint := localFingerprint(draft.Text, draft.PNG)
	if fingerprint == previous[0] {
		return publish()
	}
	next := fingerprints{fingerprint, previous[0]}
	if err := saveFingerprints(dir, next); err != nil {
		return err
	}
	if err := publish(); err != nil {
		return errors.Join(err, saveFingerprints(dir, previous))
	}
	return nil
}

func saveFingerprints(dir *securefs.Directory, values fingerprints) error {
	return writePrivate(dir, replayFile, append(values[0][:], values[1][:]...))
}

// MatchesLocalCopy is used by the Linux agent before it queues a local clipboard
// value for transfer. The caller withholds data if the replay guard is unreadable.
func MatchesLocalCopy(base, text string, png []byte) (bool, error) {
	paths, err := productidentity.ResolveWindowsPaths(base)
	if err != nil {
		return false, err
	}
	dir, err := securefs.OpenDirectory(filepath.Join(paths.Root, "launch"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer dir.Close()
	recent, err := readFingerprints(dir)
	if err != nil {
		return false, err
	}
	fingerprint := localFingerprint(text, png)
	return fingerprint == recent[0] || fingerprint == recent[1], nil
}

func readFingerprints(dir *securefs.Directory) (fingerprints, error) {
	var result fingerprints
	file, err := dir.Open(replayFile)
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	defer file.Close()
	if err := peercredentials.ValidateSecurityFileHandle(file); err != nil {
		return result, err
	}
	data, err := io.ReadAll(io.LimitReader(file, 2*sha256.Size+1))
	if err != nil {
		return result, err
	}
	if len(data) != 2*sha256.Size {
		return result, ErrInvalid
	}
	copy(result[0][:], data)
	copy(result[1][:], data[sha256.Size:])
	return result, nil
}

func localFingerprint(text string, png []byte) [sha256.Size]byte {
	h := sha256.New()
	if len(png) > 0 {
		h.Write([]byte("png\x00"))
		h.Write(png)
	} else {
		h.Write([]byte("text\x00"))
		io.WriteString(h, strings.ReplaceAll(text, "\r\n", "\n"))
	}
	var result [sha256.Size]byte
	h.Sum(result[:0])
	return result
}
