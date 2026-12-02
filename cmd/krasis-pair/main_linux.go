// krasis-pair is the click-to-connect launcher for the left Wayland laptop.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/0disoft/krasis/internal/launcher"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/pinauth"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/productpath"
)

func dialog(ctx context.Context, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "zenity", append([]string{"--title=Krasis · 마우스 공유"}, args...)...)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx); err != nil {
		var exit *exec.ExitError
		if ctx.Err() != nil || errors.As(err, &exit) && exit.ExitCode() == 1 {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		_ = dialog(ctx, "--error", "--no-markup", "--text="+err.Error()).Run()
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	base, err := productpath.LocalData()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := launcher.EnsureAgent(ctx, base, self); err != nil {
		return fmt.Errorf("Ubuntu 에이전트를 시작하지 못했습니다: %w", err)
	}
	paths, err := productidentity.ResolveWindowsPaths(base)
	if err != nil {
		return err
	}
	c, err := localapi.OpenClient(paths.Control)
	if err != nil {
		return err
	}
	status, err := c.Status(ctx)
	if err != nil {
		return err
	}
	if status.State != "LOCAL" {
		if status.State != "CONNECTED" && status.State != "CONNECTING" {
			return fmt.Errorf("에이전트 상태: %s", status.State)
		}
		if err := dialog(ctx, "--question", "--text=현재 마우스 공유 연결을 종료할까요?", "--ok-label=연결 종료", "--cancel-label=유지").Run(); err != nil {
			return err
		}
		op, err := c.Disconnect(ctx)
		if err != nil {
			return err
		}
		if op.Status != "COMPLETED" {
			return errors.New(op.Code)
		}
		return nil
	}
	trust, err := c.Trust(ctx)
	if err != nil {
		return err
	}
	var peers []localapi.TrustedPeer
	for _, p := range trust.Peers {
		if !p.Revoked {
			peers = append(peers, p)
		}
	}
	if len(peers) == 0 {
		if err := dialog(ctx, "--question", "--text=오른쪽 Windows 노트북을 이 Wi-Fi에서 등록할까요?", "--ok-label=PIN 만들기", "--cancel-label=취소").Run(); err != nil {
			return err
		}
	} else {
		args := []string{"--list", "--text=연결할 기기를 선택하세요.", "--column=번호", "--column=기기", "--hide-column=1", "--print-column=1", "--", "0", "새 Windows 기기 등록"}
		for i, p := range peers {
			args = append(args, strconv.Itoa(i+1), p.Alias)
		}
		choice, err := dialog(ctx, args...).Output()
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(choice)))
		if err != nil || n < 0 || n > len(peers) {
			return errors.New("기기를 선택하세요.")
		}
		if n > 0 {
			p := peers[n-1]
			if err := connect(localapi.WithPeerFingerprint(ctx, p.Fingerprint), c, p.Alias); err != nil {
				return err
			}
			// A running trusted peer can accept this through its existing management channel.
			result, err := c.OpenApp(ctx, localapi.AppOpenRequest{Action: "CONNECT", Peer: p.Fingerprint})
			if err != nil || result.Code != "queued" && result.Code != "busy" {
				return errors.New("Ubuntu에서 연결을 시작했습니다. Windows의 Krasis에서 등록된 기기를 선택하고 연결을 누르세요.")
			}
			return nil
		}
	}
	return invite(ctx, c)
}

func connect(ctx context.Context, c *localapi.Client, alias string) error {
	result, err := c.Connect(ctx, alias)
	if err != nil {
		return err
	}
	if result.Status != "COMPLETED" {
		return fmt.Errorf("연결 요청 실패: %s", result.Code)
	}
	return nil
}

func invite(parent context.Context, c *localapi.Client) error {
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute+5*time.Second)
	defer cancel()
	const alias = "Windows"
	inbound := false
	req := localapi.OperationRequest{PairingAction: "PIN_LISTEN", PeerAlias: alias, AllowInboundControl: &inbound}
	op, err := c.Pair(ctx, req)
	if err != nil {
		return err
	}
	if op.Code != "pin_waiting" || len(op.PairingID) != 32 || !pinauth.Valid(op.Confirmation) {
		return fmt.Errorf("PIN을 생성하지 못했습니다: %s", op.Code)
	}
	job := op.PairingID
	completed := false
	defer func() {
		if !completed {
			cleanup, stop := context.WithTimeout(context.Background(), 2*time.Second)
			defer stop()
			_, _ = c.Pair(cleanup, localapi.OperationRequest{PairingAction: "CANCEL", PairingID: job})
		}
	}()
	pin := dialog(ctx, "--text-info", "--width=495", "--height=245", "--ok-label=초대 닫기")
	pin.Stdin = strings.NewReader("Windows에서 ‘주변 기기 찾기’를 누른 뒤 아래 PIN을 입력하세요.\n\n" + op.Confirmation + "\n\nPIN은 2분간 유효합니다. 등록되면 이 창이 자동으로 닫힙니다.")
	if err := pin.Start(); err != nil {
		return err
	}
	closed := make(chan struct{})
	go func() { _ = pin.Wait(); close(closed) }()
	defer func() { _ = pin.Process.Kill(); <-closed }()
	tick := time.NewTicker(350 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-closed:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			state, err := c.Pair(ctx, localapi.OperationRequest{PairingAction: "STATUS", PairingID: job})
			if err != nil {
				return err
			}
			switch state.Code {
			case "pin_waiting", "pairing_registering":
				continue
			case "pairing_completed":
				completed = true
				return connect(parent, c, alias+"-"+job[:8])
			default:
				return fmt.Errorf("등록이 종료됐습니다 (%s). 다시 PIN을 만들 수 있습니다.", state.Code)
			}
		}
	}
}
