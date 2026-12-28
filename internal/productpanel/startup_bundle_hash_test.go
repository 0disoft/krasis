package productpanel

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type growingBundleReader struct{ read int64 }

func (r *growingBundleReader) Read(data []byte) (int, error) {
	clear(data)
	r.read += int64(len(data))
	return len(data), nil // The stream keeps growing; only the verifier can bound it.
}

func TestStartupBundleHashBoundsActualReads(t *testing.T) {
	boundary := &growingBundleReader{}
	if digest, err := hashStartupBundleImage(io.LimitReader(boundary, maxStartupImageBytes)); err != nil || digest == ([sha256.Size]byte{}) || boundary.read != maxStartupImageBytes {
		t.Fatal("image at the exact limit was rejected", boundary.read, err)
	}
	reader := &growingBundleReader{}
	digest, err := hashStartupBundleImage(reader)
	if !errors.Is(err, errStartupBundleFile) || digest != ([sha256.Size]byte{}) {
		t.Fatal("oversized image returned a usable digest", digest, err)
	}
	if reader.read != maxStartupImageBytes+1 {
		t.Fatal("verifier exceeded its overflow-detection byte", reader.read)
	}
}

func TestStartupBundleHashPreservesDigestAndReadFailure(t *testing.T) {
	data := []byte("complete executable bytes")
	digest, err := hashStartupBundleImage(bytes.NewReader(data))
	if err != nil || digest != sha256.Sum256(data) {
		t.Fatal("complete image digest changed", digest, err)
	}
	want := errors.New("image read failed")
	digest, err = hashStartupBundleImage(io.MultiReader(bytes.NewReader(data), bundleReadFailure{want}))
	if !errors.Is(err, want) || digest != ([sha256.Size]byte{}) {
		t.Fatal("partial image returned a usable digest", digest, err)
	}
}

type bundleReadFailure struct{ err error }

func (r bundleReadFailure) Read([]byte) (int, error) { return 0, r.err }

func TestStartupAgentProofOnlyReusesLiveFileIdentity(t *testing.T) {
	root := t.TempDir()
	open := func(name string) *os.File {
		f, err := os.Open(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	for _, name := range []string{"agent", "other"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var proof startupAgentProof
	want := sha256.Sum256([]byte("agent"))
	release := proof.hold(open("agent"), want)
	same := open("agent")
	if got, err := proof.hash(same); err != nil || got != want {
		t.Fatal(got, err)
	}
	if n, err := same.Seek(0, io.SeekCurrent); err != nil || n != 0 {
		t.Fatal("read pinned image again", n, err)
	}
	if got, err := proof.hash(open("other")); err != nil || got != sha256.Sum256([]byte("other")) {
		t.Fatal("reused unrelated image", got, err)
	}
	release()
	if got, err := proof.hash(same); err != nil || got != want {
		t.Fatal(got, err)
	}
	if n, err := same.Seek(0, io.SeekCurrent); err != nil || n != 5 {
		t.Fatal("released proof was reused", n, err)
	}
}

func TestStartupPairVerifiesBothImages(t *testing.T) {
	ui, agent := []byte("ui"), []byte("agent")
	a, b, err := hashStartupPair(bytes.NewReader(ui), bytes.NewReader(agent))
	if err != nil || a != sha256.Sum256(ui) || b != sha256.Sum256(agent) {
		t.Fatal(a, b, err)
	}
	first, second := errors.New("ui"), errors.New("agent")
	_, _, err = hashStartupPair(bundleReadFailure{first}, bundleReadFailure{second})
	if !errors.Is(err, first) || !errors.Is(err, second) {
		t.Fatal(err)
	}
}
