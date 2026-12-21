//go:build linux || windows

package residentagent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func TestPairTransfer(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	a, b := pairNodes(t, ctx)
	runPair(t, ctx, a, b, "clean")
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"text", "png", "file", "resume", "bad-prefix", "stale-grant", "wrong-hash", "invalid-image", "denied"} {
		t.Run(mode, func(t *testing.T) {
			src, dst := a, b
			data := []byte("Krasis 한글")
			format := "text"
			switch mode {
			case "png":
				data = pngData.Bytes()
				format = "png"
				src, dst = b, a
			case "invalid-image":
				format = "png"
			case "file", "resume", "bad-prefix", "stale-grant":
				data = bytes.Repeat([]byte("xyz"), 400000)
				format = "file"
			case "denied":
				dst.run.Review.Receive.Text = false
			}
			hash := sha256.Sum256(data)
			if mode == "wrong-hash" {
				hash[0] ^= 1
			}
			tx := PairTransfer{ID: v1.SeedID("offer", mode), Format: format, Size: int64(len(data)), SHA256: hex.EncodeToString(hash[:]), Source: bytes.NewReader(data)}
			file, err := os.Create(filepath.Join(t.TempDir(), "incoming.part"))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			published := 0
			rx := tx
			rx.Source = nil
			rx.Staging = file
			rx.Publish = func(context.Context) error {
				published++
				for _, node := range []pairNode{src, dst} {
					if mode := node.operations.workspaceRuntime().Mode; mode != "IDLE" {
						t.Errorf("data-only transfer advertised input mode %s", mode)
					}
				}
				return nil
			}
			if mode == "resume" || mode == "bad-prefix" || mode == "stale-grant" {
				d := pairState(t, src).Document
				target := pairState(t, dst).Document.Local
				cp := v1.Checkpoint{Workspace: d.Active, Source: d.Local, Target: target, Key: d.Devices[target].Key, SourceKey: d.Devices[d.Local].Key, ContentHash: tx.SHA256, Grant: 1, Generation: 1, Size: tx.Size, Offset: 1 << 20, Until: time.Now().Add(time.Minute)}
				if mode == "stale-grant" {
					cp.Grant++
				}
				tx.Resume = &cp
				rx.Resume = &cp
				prefix := bytes.Clone(data[:cp.Offset])
				if mode == "bad-prefix" {
					prefix[0] ^= 1
				}
				if _, err = file.Write(prefix); err != nil {
					t.Fatal(err)
				}
			}
			src.run.Sending = true
			src.run.Transfer = &tx
			dst.run.Transfer = &rx
			l, r := net.Pipe()
			sent := make(chan error, 1)
			go func() { sent <- src.operations.RunWorkspacePair(ctx, l, src.run) }()
			re := dst.operations.RunWorkspacePair(ctx, r, dst.run)
			se := <-sent
			if ctx.Err() != nil {
				t.Fatal(ctx.Err())
			}
			switch mode {
			case "text", "png", "file", "resume":
				if re != nil || se != nil || published != 1 {
					t.Fatal(se, re, published)
				}
				saved, err := os.ReadFile(file.Name())
				if err != nil || !bytes.Equal(data, saved) {
					t.Fatal("payload mismatch", err)
				}
			default:
				if se == nil || re == nil || published != 0 {
					t.Fatal("unexpected publication", se, re, published)
				}
			}
		})
	}
}

func BenchmarkWorkspaceHashRange(b *testing.B) {
	const size = 1 << 20
	src := bytes.NewReader(make([]byte, size))
	l := pairLink{check: func() error { return nil }}
	h := sha256.New()
	buf := make([]byte, 64<<10)
	b.SetBytes(size)
	b.ReportAllocs()
	for b.Loop() {
		if err := l.hashRange(src, h, size, buf); err != nil {
			b.Fatal(err)
		}
	}
}

func TestHashRangeShortCheckpoint(t *testing.T) {
	data := bytes.Repeat([]byte{42}, (1<<20)+17)
	l := pairLink{check: func() error { return nil }}
	h := sha256.New()
	buf := make([]byte, 64<<10)
	if err := l.hashRange(bytes.NewReader(data), h, int64(len(data)+1), buf); err != io.EOF {
		t.Fatalf("short final checkpoint: got %v, want EOF", err)
	}
	h.Reset()
	if err := l.hashRange(bytes.NewReader(data), h, int64(len(data)-1), buf); err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256(data[:len(data)-1])
	if !bytes.Equal(h.Sum(nil), want[:]) {
		t.Fatal("wrong digest at partial checkpoint")
	}
}
