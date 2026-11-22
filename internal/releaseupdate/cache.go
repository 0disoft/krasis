package releaseupdate

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/0disoft/krasis/internal/launchrecord"
	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/securefs"
	"github.com/0disoft/krasis/internal/updatebundle"
)

type readyReceipt struct {
	Envelope []byte            `json:"envelope"`
	Folders  []string          `json:"folders"`
	History  map[string][]byte `json:"history"`
}

const maxReceiptBytes = 2 << 20 // 64 bounded signed envelopes, base64 encoded.

// Serialize publication and pruning within the UI process. Readers pin one
// receipt; archive names derive from its verified full digest.
var readyGate sync.Mutex

func archiveName(m Manifest) string { return "release-ready-" + m.SHA256 + ".zip" }

// CachedDirectories lets peer-stage cleanup preserve every public-release stage.
// This is a retention hint only; it never authorizes execution of a release.
func CachedDirectories(base string) ([]string, error) {
	readyGate.Lock()
	defer readyGate.Unlock()
	path, err := launchrecord.Directory(base)
	if err != nil {
		return nil, err
	}
	if _, err = os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if _, err = peercredentials.ValidateSecurityDirectory(path); err != nil {
		return nil, err
	}
	dir, err := securefs.OpenReadDirectory(path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	r, err := loadReady(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	paths, err := productidentity.ResolveWindowsPaths(base)
	if err != nil {
		return nil, err
	}
	var folders []string
	for _, id := range r.Folders {
		folders = append(folders, filepath.Join(paths.Root, "updates", id))
	}
	return folders, nil
}

func openCacheFile(dir *securefs.Directory, name string) (*os.File, error) {
	f, err := dir.Open(name)
	if err != nil {
		return nil, err
	}
	if err = peercredentials.ValidateSecurityFileHandle(f); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func readCache(dir *securefs.Directory, name string, limit int64) ([]byte, error) {
	f, err := openCacheFile(dir, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, ErrInvalid
	}
	return data, nil
}

func readCachedArchive(dir *securefs.Directory, name string, size int64) ([]byte, error) {
	f, err := openCacheFile(dir, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := readArchiveBody(f, size)
	if err != nil || int64(len(data)) != size {
		return nil, ErrInvalid
	}
	return data, nil
}

func writeCache(dir *securefs.Directory, name string, data []byte) error {
	f, temp, err := dir.CreateTemporary(".release-", 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(temp)
	if err = peercredentials.ProtectSecurityFileHandle(f); err == nil {
		var n int
		n, err = f.Write(data)
		if err == nil && n != len(data) {
			err = io.ErrShortWrite
		}
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return dir.Replace(temp, name)
}

func loadReady(dir *securefs.Directory) (readyReceipt, error) {
	data, err := readCache(dir, "release-ready.json", maxReceiptBytes)
	if err != nil {
		return readyReceipt{}, err
	}
	var r readyReceipt
	if decode(data, &r) != nil || len(r.Folders) == 0 || len(r.Folders) > 64 {
		return readyReceipt{}, ErrInvalid
	}
	for _, id := range r.Folders {
		if !lowerHex(id, 32) {
			return readyReceipt{}, ErrInvalid
		}
	}
	return r, nil
}

// SaveReady persists the publisher's signed envelope AND its original archive.
// The digest-named archive is written before the receipt is atomically replaced.
// Failed publication leaves the previous receipt and archive usable.
func SaveReady(base string, envelope, archive []byte, key string) (string, Manifest, error) {
	return saveReady(base, envelope, archive, key, writeCache)
}

func saveReady(base string, envelope, archive []byte, key string, write func(*securefs.Directory, string, []byte) error) (string, Manifest, error) {
	m, err := Verify(envelope, key)
	if err != nil {
		return "", m, err
	}
	b, err := verifyArchive(archive, m)
	if err != nil {
		return "", m, err
	}
	readyGate.Lock()
	defer readyGate.Unlock()
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		return "", m, err
	}
	defer dir.Close()
	id := m.SHA256[:32]
	old, loadErr := loadReady(dir)
	r, err := mergeReady(id, envelope, old, loadErr)
	if err != nil {
		return "", m, err
	}
	directory, err := stage(base, b, id)
	if errors.Is(err, os.ErrExist) {
		paths, _ := productidentity.ResolveWindowsPaths(base)
		directory = filepath.Join(paths.Root, "updates", id)
		guard, e := securefs.OpenReadDirectory(directory)
		if e != nil {
			return "", m, e
		}
		err = b.MatchDirectory(guard)
		if closeErr := guard.Close(); closeErr != nil {
			return "", m, errors.Join(err, closeErr)
		}
		if !slices.Contains(old.Folders, id) && (errors.Is(err, os.ErrNotExist) || errors.Is(err, updatebundle.ErrInvalid)) {
			// An interrupted Stage can leave its final directory before any
			// receipt is published. Preserve it under an unreferenced stage ID
			// so the existing retention policy can remove it later.
			if moveErr := moveUnpublishedStage(base, directory); moveErr != nil {
				return "", m, errors.Join(err, moveErr)
			}
			directory, err = stage(base, b, id)
		}
	}
	if err != nil {
		return "", m, err
	}
	if err = write(dir, archiveName(m), archive); err != nil {
		return "", m, err
	}
	data, _ := json.Marshal(r)
	if err = write(dir, "release-ready.json", data); err != nil {
		return "", m, err
	}
	return directory, m, nil
}

func moveUnpublishedStage(base, directory string) error {
	live, err := launchrecord.LiveDirectories()
	if err != nil {
		return err
	}
	recovery, err := launchrecord.RecoveryDirectories(base)
	if err != nil {
		return err
	}
	matches := func(path string) bool { return strings.EqualFold(path, directory) }
	if slices.ContainsFunc(live, matches) || slices.ContainsFunc(recovery, matches) {
		return ErrInvalid
	}
	root, err := os.OpenRoot(filepath.Dir(directory))
	if err != nil {
		return err
	}
	defer root.Close()
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	id := hex.EncodeToString(nonce[:])
	if _, err := root.Lstat(id); !errors.Is(err, os.ErrNotExist) {
		return errors.Join(ErrInvalid, err)
	}
	return root.Rename(filepath.Base(directory), id)
}

func mergeReady(id string, envelope []byte, old readyReceipt, loadErr error) (readyReceipt, error) {
	if loadErr != nil && !errors.Is(loadErr, os.ErrNotExist) {
		return readyReceipt{}, loadErr
	}
	r := readyReceipt{Envelope: envelope, Folders: []string{id}, History: map[string][]byte{id: envelope}}
	for _, entry := range old.Folders {
		if !slices.Contains(r.Folders, entry) {
			r.Folders = append(r.Folders, entry)
			r.History[entry] = old.History[entry]
		}
	}
	if len(r.Folders) > 64 {
		return readyReceipt{}, ErrInvalid
	}
	return r, nil
}

func RestoreReady(base, key string, current int) (string, Manifest, error) {
	readyGate.Lock()
	defer readyGate.Unlock()
	directory, m, b, err := readReadyArchive(base, key, current)
	if err != nil {
		return "", m, err
	}
	guard, err := securefs.OpenReadDirectory(directory)
	if err != nil {
		return "", m, err
	}
	defer guard.Close()
	if err = b.MatchDirectory(guard); err != nil {
		return "", m, err
	}
	return directory, m, nil
}

// ReadReadyForLaunch authenticates the original archive. The launcher must
// match the staged files to this bundle while holding its process-start pins.
func ReadReadyForLaunch(base, key string, current int) (string, Manifest, *updatebundle.Bundle, error) {
	readyGate.Lock()
	defer readyGate.Unlock()
	return readReadyArchive(base, key, current)
}

func readReadyArchive(base, key string, current int) (string, Manifest, *updatebundle.Bundle, error) {
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		return "", Manifest{}, nil, err
	}
	defer dir.Close()
	r, err := loadReady(dir)
	if err != nil {
		return "", Manifest{}, nil, err
	}
	m, err := Verify(r.Envelope, key)
	if err != nil {
		return "", m, nil, err
	}
	if m.Generation <= current {
		return "", m, nil, os.ErrNotExist
	}
	if r.Folders[0] != m.SHA256[:32] {
		return "", m, nil, ErrInvalid
	}
	archive, err := readCachedArchive(dir, archiveName(m), m.Size)
	// Read pre-migration caches only when the digest-named archive is absent.
	// A corrupt or inaccessible new archive must never fall back silently.
	if errors.Is(err, os.ErrNotExist) {
		archive, err = readCachedArchive(dir, "release-ready.zip", m.Size)
	}
	if err != nil {
		return "", m, nil, err
	}
	b, err := verifyArchive(archive, m)
	if err != nil {
		return "", m, nil, err
	}
	paths, _ := productidentity.ResolveWindowsPaths(base)
	directory := filepath.Join(paths.Root, "updates", r.Folders[0])
	return directory, m, b, nil
}

// PruneReady removes only recorded public-release stages. Keep the two newest,
// the running UI and the recovery record. Peer updates are never enumerated.
func PruneReady(base, key string) error {
	readyGate.Lock()
	defer readyGate.Unlock()
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		return err
	}
	defer dir.Close()
	r, err := loadReady(dir)
	if err != nil {
		return err
	}
	paths, _ := productidentity.ResolveWindowsPaths(base)
	parent := filepath.Join(paths.Root, "updates")
	if _, err = peercredentials.ValidateSecurityDirectory(parent); err != nil {
		return err
	}
	root, err := os.OpenRoot(parent)
	if err != nil {
		return err
	}
	defer root.Close()
	live, err := launchrecord.LiveDirectories()
	if err != nil {
		return err
	}
	recovery, err := launchrecord.RecoveryDirectories(base)
	if err != nil {
		return err
	}
	kept := []string{}
	var failures error
	for i, id := range r.Folders {
		m, e := Verify(r.History[id], key)
		if e != nil || m.SHA256[:32] != id {
			kept = append(kept, id)
			continue
		}
		folder := filepath.Join(parent, id)
		active := slices.ContainsFunc(live, func(path string) bool { return strings.EqualFold(path, folder) })
		if i < 2 || active || slices.ContainsFunc(recovery, func(path string) bool { return strings.EqualFold(path, folder) }) {
			kept = append(kept, id)
			continue
		}
		guard, e := securefs.OpenReadDirectory(folder)
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			failures = errors.Join(failures, e)
			kept = append(kept, id)
			continue
		}
		if guard != nil {
			e = guard.Close()
			if e == nil {
				e = root.RemoveAll(id)
			}
		} else {
			e = nil
		}
		if e == nil {
			e = dir.Remove(archiveName(m))
			if errors.Is(e, os.ErrNotExist) {
				e = nil
			}
		}
		if e != nil {
			failures = errors.Join(failures, e)
			kept = append(kept, id)
		}
	}
	r.Folders = kept
	for id := range r.History {
		if !slices.Contains(kept, id) {
			delete(r.History, id)
		}
	}
	data, _ := json.Marshal(r)
	return errors.Join(failures, writeCache(dir, "release-ready.json", data))
}
