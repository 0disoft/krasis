//go:build windows

package inputworker

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/0disoft/krasis/internal/handoff"
	"golang.org/x/sys/windows"
)

// Installation is constructed only from administrator-owned fixed files. A
// zero value cannot authorize service startup; JSON supplied by an agent or
// update request is never an installation source.
type Installation struct {
	mu                         sync.Mutex
	closed                     bool
	agentDigest, serviceDigest [sha256.Size]byte
	files                      []*os.File
	images                     [2]installationImage
	loadElapsed                time.Duration
	imageHash                  handoff.ImageHashProfile
	workerPending              bool
	observation                *os.File // Short-lived observer's transaction fence.
}

type installationImage struct {
	path   string
	digest [sha256.Size]byte
	file   *os.File
}

type installationRecord struct {
	Schema  string `json:"schemaVersion"`
	Agent   string `json:"agentSHA256"`
	Service string `json:"serviceSHA256"`
}

func LoadInstallation() (*Installation, error) {
	return loadFixedInstallation(false)
}

// LoadWorkerInstallation independently verifies the protected metadata and
// input/service image. It cannot authorize an agent or service startup until
// the authenticated service transfers its live agent-image pin.
func LoadWorkerInstallation() (*Installation, error) {
	return loadFixedInstallation(true)
}

func loadFixedInstallation(worker bool) (*Installation, error) {
	return loadFixedInstallationWithPin(worker, nil, installationTrace{})
}

func loadFixedInstallationWithPin(worker bool, verifiedPin *os.File, trace installationTrace) (*Installation, error) {
	endFolder := trace.at("known-folder").begin()
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	endFolder(err)
	if err != nil {
		return nil, ErrAuthority
	}
	return loadInstallationDirectoryMode(filepath.Join(root, "Krasis"), filepath.Join(root, "Krasis", "Input"), worker, verifiedPin, trace)
}

// Private directory selection is shared with the elevated installer for its
// three fixed staging locations. It is never selected by service/agent IPC.
func loadInstallationDirectory(root, directory string) (*Installation, error) {
	return loadInstallationDirectoryMode(root, directory, false, nil, installationTrace{})
}

func loadInstallationDirectoryMode(root, directory string, worker bool, verifiedPin *os.File, trace installationTrace) (*Installation, error) {
	started := time.Now()
	installation := &Installation{workerPending: worker}
	accepted := false
	defer func() {
		if !accepted {
			_ = installation.Close()
		}
	}()
	for _, dir := range [...]struct{ path, stage string }{{root, "root"}, {directory, "input-dir"}} {
		file, err := trace.at(dir.stage).openProtected(dir.path, true)
		if err != nil {
			return nil, err
		}
		installation.files = append(installation.files, file)
	}
	recordTrace := trace.at("record")
	metadata, err := recordTrace.openProtected(filepath.Join(directory, "INPUT-INSTALL.json"), false)
	if err != nil {
		return nil, err
	}
	installation.files = append(installation.files, metadata)
	endRead := recordTrace.at("read").begin()
	data, err := io.ReadAll(io.LimitReader(metadata, 4097))
	if err != nil || len(data) > 4096 {
		endRead(ErrAuthority)
		return nil, ErrAuthority
	}
	endRead(nil)
	endDecode := recordTrace.at("decode").begin()
	agent, service, err := decodeInstallation(data)
	endDecode(err)
	if err != nil {
		return nil, ErrAuthority
	}
	installation.agentDigest, installation.serviceDigest = agent, service
	var images [2]installationImage
	if worker {
		path := filepath.Clean(filepath.Join(directory, "krasis-input.exe"))
		var file *os.File
		var timing imageHashTimings
		if verifiedPin != nil {
			file, err = openMatchingWorkerImage(path, verifiedPin, trace.at("input-image"))
		} else {
			file, err = lockImageMeasured(path, service, &timing)
		}
		installation.imageHash = handoff.ImageHashProfile{Backend: timing.backend, Micros: [2]uint32{
			uint32(min(timing.read, handoff.Window).Microseconds()), uint32(min(timing.compute, handoff.Window).Microseconds()),
		}}
		images[1] = installationImage{path: path, digest: service, file: file}
	} else {
		images, err = lockInstallationImages(directory, [2][sha256.Size]byte{agent, service})
	}
	if err != nil {
		return nil, ErrAuthority
	}
	// Own both pins before checking ACLs, so either failure closes both.
	for _, image := range images {
		if image.file != nil {
			installation.files = append(installation.files, image.file)
		}
	}
	for _, image := range images {
		if image.file != nil && trace.at("image-final").protectedHandle(windows.Handle(image.file.Fd())) != nil {
			return nil, ErrAuthority
		}
	}
	installation.images = images
	installation.loadElapsed = time.Since(started)
	accepted = true
	return installation, nil
}

// Exactly two independent fixed images, never caller-sized fan-out. Join both
// verifications before returning or closing a successful sibling's write/delete
// pin. No digest cache or pathname-only trust is introduced.
func lockInstallationImages(directory string, digests [2][sha256.Size]byte) ([2]installationImage, error) {
	var images [2]installationImage
	var failures [2]error
	var done sync.WaitGroup
	for i, name := range [2]string{"krasis-agent.exe", "krasis-input.exe"} {
		done.Add(1)
		go func() {
			defer done.Done()
			path := filepath.Clean(filepath.Join(directory, name))
			file, err := lockImage(path, digests[i])
			images[i] = installationImage{path: path, digest: digests[i], file: file}
			failures[i] = err
		}()
	}
	done.Wait()
	if failures[0] != nil || failures[1] != nil {
		for _, image := range images {
			if image.file != nil {
				_ = image.file.Close()
			}
		}
		return [2]installationImage{}, ErrAuthority
	}
	return images, nil
}

func decodeInstallation(data []byte) ([sha256.Size]byte, [sha256.Size]byte, error) {
	var agent, service [sha256.Size]byte
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var record installationRecord
	if decoder.Decode(&record) != nil || record.Schema != "krasis.input.install/v1" || decoder.Decode(new(any)) != io.EOF {
		return agent, service, ErrAuthority
	}
	for _, field := range []struct {
		text   string
		output *[sha256.Size]byte
	}{{record.Agent, &agent}, {record.Service, &service}} {
		value, err := hex.DecodeString(field.text)
		if err != nil || len(value) != sha256.Size {
			return [sha256.Size]byte{}, [sha256.Size]byte{}, ErrAuthority
		}
		copy(field.output[:], value)
		if *field.output == ([sha256.Size]byte{}) {
			return [sha256.Size]byte{}, [sha256.Size]byte{}, ErrAuthority
		}
	}
	return agent, service, nil
}

func openProtected(path string, directory bool) (*os.File, error) {
	return (installationTrace{}).openProtected(path, directory)
}

func (trace installationTrace) openProtected(path string, directory bool) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, ErrAuthority
	}
	flags := uint32(windows.FILE_FLAG_OPEN_REPARSE_POINT)
	if directory {
		flags |= windows.FILE_FLAG_BACKUP_SEMANTICS
	}
	endOpen := trace.at("open").begin()
	handle, err := windows.CreateFile(name, windows.GENERIC_READ|windows.READ_CONTROL, protectedShareMode(directory), nil, windows.OPEN_EXISTING, flags, 0)
	endOpen(err)
	if err != nil {
		return nil, installNativeError("file_open", ErrAuthority, err)
	}
	file := os.NewFile(uintptr(handle), "protected-input-installation")
	var info windows.ByHandleFileInformation
	endInfo := trace.at("info").begin()
	err = windows.GetFileInformationByHandle(handle, &info)
	endInfo(err)
	if err != nil {
		file.Close()
		return nil, installNativeError("file_attributes", ErrAuthority, err)
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || (info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != directory || (!directory && info.NumberOfLinks != 1) {
		_ = file.Close()
		return nil, ErrAuthority
	}
	if err := trace.protectedHandle(handle); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

// A directory pin must allow writes to its children, including journal/receipt
// renames. Denying write sharing on the parent makes our own MoveFileEx fail
// with ERROR_SHARING_VIOLATION. Never share DELETE: the pinned directory itself
// cannot be replaced. Metadata and executable file pins still deny all writes.
func protectedShareMode(directory bool) uint32 {
	sharing := uint32(windows.FILE_SHARE_READ)
	if directory {
		sharing |= windows.FILE_SHARE_WRITE
	}
	return sharing
}

func protectedHandle(handle windows.Handle) error {
	return (installationTrace{}).protectedHandle(handle)
}

func (trace installationTrace) protectedHandle(handle windows.Handle) error {
	endQuery := trace.at("acl-query").begin()
	descriptor, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	endQuery(err)
	if err != nil {
		return installNativeError("file_security", ErrAuthority, err)
	}
	endCheck := trace.at("acl-check").begin()
	err = protectedDescriptor(descriptor)
	endCheck(err)
	return err
}

func administratorSID(sid *windows.SID) bool {
	return sid != nil && sid.IsValid() && (sid.IsWellKnown(windows.WinLocalSystemSid) || sid.IsWellKnown(windows.WinBuiltinAdministratorsSid))
}

func protectedDescriptor(descriptor *windows.SECURITY_DESCRIPTOR) error {
	if descriptor == nil {
		return ErrAuthority
	}
	owner, _, err := descriptor.Owner()
	if err != nil || !administratorSID(owner) {
		return ErrAuthority
	}
	dacl, _, err := descriptor.DACL()
	if err != nil || dacl == nil || dacl.AceCount > 256 {
		return ErrAuthority
	}
	// Win32 FILE_DELETE_CHILD (0x40) is not exported by x/sys v0.46.
	const fileDeleteChild = 0x40
	const writes = uint32(windows.GENERIC_ALL | windows.GENERIC_WRITE | windows.MAXIMUM_ALLOWED | windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER | windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA | windows.FILE_WRITE_EA | windows.FILE_WRITE_ATTRIBUTES | fileDeleteChild)
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(dacl, i, &ace) != nil || ace == nil || ace.Header.AceSize < 16 {
			return ErrAuthority
		}
		if ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return ErrAuthority
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !sid.IsValid() || sid.Len() > int(ace.Header.AceSize)-8 {
			return ErrAuthority
		}
		if uint32(ace.Mask)&writes != 0 && !administratorSID(sid) {
			return ErrAuthority
		}
	}
	return nil
}

func (installation *Installation) digests() ([sha256.Size]byte, [sha256.Size]byte, error) {
	if installation == nil {
		return [sha256.Size]byte{}, [sha256.Size]byte{}, ErrAuthority
	}
	installation.mu.Lock()
	defer installation.mu.Unlock()
	if installation.closed || len(installation.files) != 5 || installation.agentDigest == ([sha256.Size]byte{}) || installation.serviceDigest == ([sha256.Size]byte{}) {
		return [sha256.Size]byte{}, [sha256.Size]byte{}, ErrAuthority
	}
	return installation.agentDigest, installation.serviceDigest, nil
}

// Reuse only this live installation's exact, verified file object. The source
// pin denies writes and deletion from initial hashing through duplication; no
// pathname is reopened and no digest-only or cross-process cache is consulted.
// Each caller owns its duplicate, so closing a proof cannot release other pins.
func (installation *Installation) duplicateImage(path string, expected [sha256.Size]byte) (*os.File, error) {
	if installation == nil || expected == ([sha256.Size]byte{}) {
		return nil, ErrAuthority
	}
	installation.mu.Lock()
	defer installation.mu.Unlock()
	if installation.closed || (len(installation.files) != 5 && !(installation.workerPending && len(installation.files) == 4)) {
		return nil, ErrAuthority
	}
	for _, image := range installation.images {
		if image.file == nil || image.digest != expected || !strings.EqualFold(image.path, filepath.Clean(path)) {
			continue
		}
		var duplicate windows.Handle
		if windows.DuplicateHandle(windows.CurrentProcess(), windows.Handle(image.file.Fd()), windows.CurrentProcess(), &duplicate, 0, false, windows.DUPLICATE_SAME_ACCESS) != nil {
			return nil, ErrAuthority
		}
		return os.NewFile(uintptr(duplicate), "verified-input-image"), nil
	}
	return nil, ErrAuthority
}

func pinIdentityImage(installation *Installation, path string, expected [sha256.Size]byte) (*os.File, error) {
	if installation != nil {
		// A failed pinned lookup must never fall back to trusting a fresh path.
		return installation.duplicateImage(path, expected)
	}
	return lockImage(path, expected)
}

func (installation *Installation) Close() error {
	if installation == nil {
		return nil
	}
	installation.mu.Lock()
	defer installation.mu.Unlock()
	if installation.closed {
		return nil
	}
	installation.closed = true
	var result error
	for _, file := range installation.files {
		if file.Close() != nil {
			result = ErrAuthority
		}
	}
	if installation.observation != nil && installation.observation.Close() != nil {
		result = ErrAuthority
	}
	return result
}
