package inputworker

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"testing/synctest"
)

func TestInstallSetJoinsWritesBeforeRecordOrRecovery(t *testing.T) {
	for _, mode := range []string{"ok", "agent", "input", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				started, release := make(chan struct{}), make(chan struct{})
				failure := errors.New("write failed")
				var out [3]string
				err := writeInstallSet(ctx, strings.NewReader("agent"), strings.NewReader("input"), []byte("metadata"), func(i int, r io.Reader) error {
					switch i {
					case 0:
						close(started)
						<-release
					case 1:
						<-started
						if mode == "cancel" {
							cancel()
						}
						close(release)
					case 2:
						if out[0] != "agent" || out[1] != "input" {
							t.Error("early metadata")
						}
					}
					data, err := io.ReadAll(r)
					out[i] = string(data)
					if mode == out[i] {
						return failure
					}
					return err
				})
				want := map[string]error{"agent": failure, "input": failure, "cancel": ErrAuthority}[mode]
				if !errors.Is(err, want) || out[0] != "agent" || out[1] != "input" || (out[2] == "metadata") != (mode == "ok") {
					t.Fatal(err, out)
				}
			})
		})
	}
}

func TestBackupImageReaderUsesPinnedFileFromStartAndEnforcesLimit(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "image")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err = f.WriteString("executable"); err != nil {
		t.Fatal(err)
	}
	r, err := backupImageReader(f)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	if err != nil || string(data) != "executable" {
		t.Fatal(err, string(data))
	}
	for _, size := range []int64{60 << 20, 60<<20 + 1} {
		if err := f.Truncate(size); err != nil {
			t.Fatal(err)
		}
		if _, err := backupImageReader(f); (err == nil) != (size == 60<<20) {
			t.Fatal(size, err)
		}
	}
}

type installWriteCounter struct {
	bytes.Buffer
	writes int
	cancel context.CancelFunc
}

func (c *installWriteCounter) Write(data []byte) (int, error) {
	c.writes++
	if c.cancel != nil {
		c.cancel()
	}
	return c.Buffer.Write(data)
}

func TestInstallDataBatchesWriteThroughWithoutDroppingTail(t *testing.T) {
	data := bytes.Repeat([]byte("abc"), 1<<20+1)
	var out installWriteCounter
	if err := copyInstallData(t.Context(), &out, bytes.NewReader(data)); err != nil || out.writes != 4 || !bytes.Equal(data, out.Bytes()) {
		t.Fatal(err, out.writes, out.Len())
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stopped := installWriteCounter{cancel: cancel}
	if err := copyInstallData(ctx, &stopped, bytes.NewReader(data)); !errors.Is(err, ErrAuthority) || stopped.writes != 1 {
		t.Fatal(err, stopped.writes)
	}
}

func TestUpgradeStagingJoinsBothDirectoriesBeforeReturning(t *testing.T) {
	for _, mode := range []string{"success", "backup", "candidate", "cancel", "already cancelled"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if mode == "already cancelled" {
					cancel()
				}
				failure := errors.New("readback failure")
				started, release := make(chan struct{}), make(chan struct{})
				backupDone, candidateDone := false, false
				err := joinInstallDirectories(ctx, func() error {
					close(started)
					<-release
					backupDone = true
					if mode == "backup" {
						return failure
					}
					return nil
				}, func() error {
					<-started
					candidateDone = true
					if mode == "cancel" {
						cancel()
					}
					close(release)
					if mode == "candidate" {
						return failure
					}
					return nil
				})
				want := map[string]error{"backup": failure, "candidate": failure, "cancel": context.Canceled, "already cancelled": context.Canceled}[mode]
				run := mode != "already cancelled"
				if !errors.Is(err, want) || backupDone != run || candidateDone != run {
					t.Fatal(err, backupDone, candidateDone)
				}
			})
		})
	}
}

func TestVerifyInstallReplacementBeforeRename(t *testing.T) {
	for _, tc := range []struct {
		name           string
		target, active bool
	}{
		{"first install", true, false},
		{"removal", false, true},
		{"already removed", false, false},
		{"upgrade", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				candidateFailed := errors.New("candidate invalid")
				activeFailed := errors.New("active invalid")
				candidateRead, activeRead := false, false
				started, release := make(chan struct{}), make(chan struct{})
				err := verifyInstallReplacement(t.Context(), tc.target, tc.active, func() error {
					close(started)
					if tc.active {
						<-release
					}
					candidateRead = true
					return candidateFailed
				}, func() error {
					if tc.target {
						<-started
					}
					activeRead = true
					close(release)
					return activeFailed
				})
				if candidateRead != tc.target || activeRead != tc.active {
					t.Fatal("incorrect verification set", candidateRead, activeRead)
				}
				var want error
				if tc.target {
					want = candidateFailed
				} else if tc.active {
					want = activeFailed
				}
				if !errors.Is(err, want) {
					t.Fatal("wrong verification failure", err)
				}
			})
		})
	}
}
