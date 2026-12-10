//go:build windows

package inputworker

import (
	"context"
	"net"
	"testing"
	"testing/synctest"
)

func TestSourceStopConsumesAlreadyConfirmedRetirementWithoutAnotherCommand(t *testing.T) {
	live := &sourceClient{done: make(chan struct{})}
	live.retired.Store(true)
	close(live.done)
	if _, err := live.call(context.Background(), sourceStop); err != nil {
		t.Fatal("attempted another command after exact native retirement", err)
	}
}

func TestSourceStopKeepsThePipeWhenLocalReturnRacesRetirement(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		worker, pipe := net.Pipe()
		defer worker.Close()
		live := &sourceClient{channel: clientChannel(pipe, authorityService), done: make(chan struct{})}
		defer live.channel.Close()
		capture := &CaptureSource{current: live}
		live.mu.Lock()
		stopped := make(chan error, 1)
		go func() {
			_, err := live.call(t.Context(), sourceStop)
			stopped <- err
		}()
		synctest.Wait()
		returned := make(chan struct{})
		go func() {
			capture.DeactivateProfile(t.Context())
			close(returned)
		}()
		synctest.Wait()
		select {
		case <-returned:
		default:
			t.Error("local return tried to acquire the retiring owner's pipe")
		}
		live.retired.Store(true)
		close(live.done)
		live.mu.Unlock()
		<-returned
		if err := <-stopped; err != nil {
			t.Fatal("native retirement confirmation failed:", err)
		}
		if live.channel.closing || live.sequence != 0 {
			t.Fatal("local return sent a command or closed the retiring pipe")
		}
	})
}
