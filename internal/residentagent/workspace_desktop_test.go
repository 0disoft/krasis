//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/clipboardshelf"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func attachDesktop(t *testing.T, n flowNode) {
	t.Helper()
	m, e := peerupdate.Open(filepath.Dir(n.control), localapi.AgentGeneration)
	if e != nil {
		t.Fatal(e)
	}
	n.operations.updates = m
	n.operations.configureWorkspaceData()
	t.Cleanup(func() { m.Close() })
}

func desktopRolloutPair(t *testing.T, ctx context.Context) (flowNode, flowNode, *previewPair, *deviceFilePorts) {
	t.Helper()
	a, b := newFlowNode(t, ctx), newFlowNode(t, ctx)
	attachDesktop(t, a)
	attachDesktop(t, b)
	ports := newDeviceFilePorts(a)
	ports.link(t, a, b, "a", "b", ports.reserve(t).Addr().String())
	p := &previewPair{}
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	port := uint16(listener.Addr().(*net.TCPAddr).Port)
	listener.Close()
	for i, n := range []flowNode{a, b} {
		n.operations.localAppData = t.TempDir()
		check := n.operations.Migration(ctx, v1.Request{Action: "check"})
		stage := n.operations.Migration(ctx, v1.Request{Action: "stage", Plan: check.Plan, Operation: v1.SeedID("stage", check.Plan)})
		if !stage.Staged {
			t.Fatal(check, stage)
		}
		aliases := []string{"a", "b"}
		full := v1.Permissions{Text: true, Images: true, Files: true, Input: true}
		p.clients[i] = deviceFileTestClient(t, n)
		p.requests[i] = localapi.CutoverRequest{Operation: v1.SeedID("test", "desktop"), Revision: 1, Stage: stage.Revision, Port: port, Review: v1.PairReview{Peer: deviceFileTestPeer(t, n, aliases[1-i]), Plan: check.Plan, LocalDisplay: v1.SeedID("display", aliases[i]), RemoteDisplay: v1.SeedID("display", aliases[1-i]), Send: full, Receive: full}}
	}
	return a, b, p, ports
}

func TestWorkspaceDesktopFirstCopy(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	a, b, p, ports := desktopRolloutPair(t, ctx)
	nodes := []flowNode{a, b}
	clip := func(i int, r localapi.ClipboardRequest) peerupdate.ClipboardValue {
		t.Helper()
		r.Peer = p.requests[i].Review.Peer
		if r.Action == "" {
			r.Action = "SYNC"
		}
		result, e := p.clients[i].Clipboard(ctx, r)
		if e != nil || result.Code != "ok" {
			t.Fatal(i, r.Action, result.Code, e)
		}
		return result.Value
	}
	for i := range nodes {
		clip(i, localapi.ClipboardRequest{Action: "ENABLE"})
	}
	q := p.requests[0]
	q.Intent = "activate"
	q.Review.Receive.Images = false
	if r, e := p.clients[0].Cutover(ctx, q); e != nil || r.Code != "clipboard_mismatch" || !appsettings.LegacyInputAllowed(a.operations.localAppData) {
		t.Fatal("unsafe activation", r, e)
	}
	for _, n := range nodes {
		n.operations.updates.WorkspaceRuntime = n.operations.workspaceRuntime
	}
	ports.start(t, ctx)
	p.review(t, ctx, "activate")
	p.both(t, ctx, "activated")
	var encoded bytes.Buffer
	if e := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 3, 3))); e != nil {
		t.Fatal(e)
	}
	for i, n := range nodes {
		for _, kind := range []string{"text", "png", "shelf"} {
			target := 1 - i
			text := "first copy " + p.requests[i].Review.LocalDisplay
			clip(target, localapi.ClipboardRequest{})
			switch kind {
			case "text":
				clip(i, localapi.ClipboardRequest{Text: &text})
			case "png":
				clip(i, localapi.ClipboardRequest{Format: "png", Data: encoded.Bytes()})
			case "shelf":
				base := n.operations.localAppData
				list, e := clipboardshelf.List(base, "")
				if e != nil || list.Count != 0 {
					t.Fatal("unexpected history", e)
				}
				text = "local " + text
				draft := clipboardshelf.Draft{Text: text}
				if e := clipboardshelf.Add(base, draft); e != nil {
					t.Fatal(e)
				}
				list, e = clipboardshelf.List(base, "")
				if e != nil || list.Count != 1 {
					t.Fatal(e)
				}
				clip(i, localapi.ClipboardRequest{Action: "SHARE_SHELF", ShelfID: list.Items[0].ID})
			}
			_, id, _ := n.operations.updates.ClipboardInfo(p.requests[i].Review.Peer)
			if id == "" {
				t.Fatal("no outgoing copy", kind)
			}
			waitDeviceFile(t, ctx, kind, func() bool { return nodes[target].operations.updates.Status().ClipboardTransfer.State == "READY" })
			v := clip(target, localapi.ClipboardRequest{})
			if v.ID != id || kind == "png" && (!bytes.Equal(v.Data, encoded.Bytes()) || v.Format != "png") || kind != "png" && v.Text != text {
				t.Fatal("first read mismatch", i, kind)
			}
			if got := clip(target, localapi.ClipboardRequest{Ack: id}); got.ID != "" {
				t.Fatal("repeated delivery")
			}
			waitDeviceFile(t, ctx, "receipt", func() bool {
				_, pending, _ := n.operations.updates.ClipboardInfo(p.requests[i].Review.Peer)
				return pending == ""
			})
		}
	}
	src := filepath.Join(t.TempDir(), "review.bin")
	if e := os.WriteFile(src, encoded.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	offer := deviceFileRequest(t, ctx, p.clients[0], localapi.DeviceFilesRequest{Action: "SEND", Peer: p.requests[0].Review.Peer, Path: src})
	if offer.Code != "ok" || offer.Transfers.Outgoing == nil {
		t.Fatal(offer.Code)
	}
	id, peer := offer.Transfers.Outgoing.ID, p.requests[1].Review.Peer
	waitDeviceFile(t, ctx, "approval", func() bool {
		v := deviceFileRequest(t, ctx, p.clients[1], localapi.DeviceFilesRequest{Action: "STATUS_HISTORY"}).Transfers
		return len(v.History) == 0 && len(v.Incoming) == 1 && v.Incoming[0].Peer == peer && v.Incoming[0].ID == id && v.Incoming[0].State == "WAITING"
	})
	folder := t.TempDir()
	if v := deviceFileRequest(t, ctx, p.clients[1], localapi.DeviceFilesRequest{Action: "ACCEPT", Peer: peer, ID: id, Path: folder}); v.Code != "ok" {
		t.Fatal(v.Code)
	}
	waitDeviceFile(t, ctx, "verified history", func() bool {
		h := deviceFileRequest(t, ctx, p.clients[1], localapi.DeviceFilesRequest{Action: "STATUS_HISTORY"}).Transfers.History
		return len(h) == 1 && h[0].Peer == peer && h[0].ID == id && h[0].State == "COMPLETED" && h[0].Directory == filepath.Join(folder, peerupdate.ReceivedDirectory)
	})
}

func TestWorkspaceDesktopV2Copies(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	a, b := pairNodes(t, ctx)
	for _, n := range []pairNode{a, b} {
		attachDesktop(t, n.flowNode)
		if e := n.operations.updates.SetClipboardPeer(n.run.Review.Peer); e != nil {
			t.Fatal(e)
		}
	}
	runPair(t, ctx, a, b, "clean")
	var img bytes.Buffer
	if e := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 5, 6))); e != nil {
		t.Fatal(e)
	}
	sync := func(n pairNode, r localapi.ClipboardRequest) peerupdate.ClipboardValue {
		t.Helper()
		r.Action, r.Peer = "SYNC", n.run.Review.Peer
		v, e := n.operations.Clipboard(ctx, r)
		if e != nil || v.Code != "ok" {
			t.Fatal(e, v.Code)
		}
		return v.Value
	}
	dib := make([]byte, 44)
	binary.LittleEndian.PutUint32(dib, 40)
	binary.LittleEndian.PutUint32(dib[4:], 1)
	binary.LittleEndian.PutUint32(dib[8:], 1)
	binary.LittleEndian.PutUint16(dib[12:], 1)
	binary.LittleEndian.PutUint16(dib[14:], 32)
	copy(dib[40:], []byte{30, 20, 10, 0})
	for range 2 {
		text := "workspace copy"
		for _, value := range []localapi.ClipboardRequest{{Text: &text}, {Format: "png", Data: img.Bytes()}, {Format: "dib", Data: dib}} {
			sync(b, localapi.ClipboardRequest{})
			sync(a, value)
			offer, e := a.operations.WorkspaceCopy(a.run.Review.Peer)
			if e != nil {
				t.Fatal("descriptor", e)
			}
			l, r := net.Pipe()
			a.run.Sending, b.run.Sending = true, false
			done := make(chan error, 1)
			go func() { done <- a.operations.RunWorkspaceCopy(ctx, l, a.run, offer) }()
			re := b.operations.RunWorkspaceCopy(ctx, r, b.run, offer)
			if se := <-done; se != nil || re != nil {
				t.Fatal(se, re)
			}
			got := sync(b, localapi.ClipboardRequest{})
			if got.ID != offer.ID || got.Format != value.Format || value.Text != nil && got.Text != text || !bytes.Equal(got.Data, value.Data) {
				t.Fatal("first read")
			}
			if sync(b, localapi.ClipboardRequest{Ack: offer.ID}).ID != "" {
				t.Fatal("duplicate")
			}
		}
		a, b = b, a
	}
	old, newer := "old", "new"
	sync(a, localapi.ClipboardRequest{Text: &old})
	offer, e := a.operations.WorkspaceCopy(a.run.Review.Peer)
	if e != nil {
		t.Fatal(e)
	}
	sync(a, localapi.ClipboardRequest{Text: &newer})
	l, r := net.Pipe()
	defer r.Close()
	a.run.Sending = true
	if e := a.operations.RunWorkspaceCopy(ctx, l, a.run, offer); e == nil {
		t.Fatal("superseded copy admitted")
	}
}

func TestWorkspaceDesktopRetainedReceipt(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	a, b := pairNodes(t, ctx)
	runPair(t, ctx, a, b, "clean")
	attachDesktop(t, b.flowNode)
	data := bytes.Repeat([]byte("r"), 1<<20)
	a, b, path := jobFile(t, a, b, data, func(int64) {
		if len(b.operations.updates.FileTransfersWithHistory().History) != 0 {
			t.Error("receipt before publish")
		}
	})
	done := startJobPair(ctx, a, b)
	for range 2 {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
	history := b.operations.updates.FileTransfersWithHistory().History
	if len(history) != 1 || history[0].ID != b.run.Transfer.ID || history[0].Peer != b.run.Review.Peer || history[0].Directory != filepath.Dir(path) || history[0].State != "COMPLETED" {
		t.Fatal("receipt mismatch", history)
	}
}

func TestWorkspaceDesktopScope(t *testing.T) {
	ctx := t.Context()
	a, b := pairNodes(t, ctx)
	attachDesktop(t, a.flowNode)
	m := a.operations.updates
	fp := a.run.Review.Peer
	if e := m.SetClipboardPeer(fp); e != nil {
		t.Fatal(e)
	}
	text := "old selection"
	if _, e := m.SyncClipboard(fp, &text, ""); e != nil {
		t.Fatal(e)
	}
	before := m.DataAuthorization(fp, "text", true, func() bool { return true })
	if !before() {
		t.Fatal("legacy unavailable")
	}
	a.run.Review.Send.Images = false
	b.run.Review.Receive.Images = false
	runPair(t, ctx, a, b, "clean")
	if before() {
		t.Fatal("old transfer inherited the new grant")
	}
	if _, e := a.operations.WorkspaceCopy(fp); e == nil {
		t.Fatal("stale copy available")
	}
	for _, tc := range []struct {
		peer, kind string
		send, want bool
	}{
		{fp, "png", true, false}, {fp, "png", false, true}, {fp, "text", true, true}, {fp, "device-files", true, true}, {b.run.Review.Peer, "text", true, false},
	} {
		if got := m.DataAuthorization(tc.peer, tc.kind, tc.send, func() bool { return true })(); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	if m.DataAuthorization(fp, "text", true, func() bool { return false })() {
		t.Fatal("workspace overrode revoked trust")
	}
}
