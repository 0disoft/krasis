//go:build linux && desktop

package workspacehost

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	artwork "github.com/0disoft/krasis/assets/windows"
	"github.com/0disoft/krasis/frontend"
	"github.com/0disoft/krasis/internal/launcher"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/productpanel"
	"github.com/0disoft/krasis/internal/productpath"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type WorkspaceService struct {
	visibleWindow           atomic.Pointer[application.WebviewWindow]
	uiReadyEpoch            atomic.Uint64
	recent                  recentClipboard
	shortcuts               inputShortcuts
	reporter                updateReporter
	faultWatch              faultWatch
	fileBatchFolder         batchFolderSelection
	diagnostics             *productpanel.DiagnosticsBridge
	updates                 *productpanel.UpdateSettingsBridge
	packages                packageUpdate
	packageResume           productpanel.SavedResume
	updateObservation       productpanel.UpdateObservation
	scheduledPackagePending atomic.Bool
	ctx                     context.Context
	control, base, self     string
	raw                     *productpanel.DesktopBridge
	pairs                   *productpanel.PairingBridge
	clipGate                sync.Mutex
	clipEpoch               atomic.Uint64
	shelfRequested          atomic.Bool
	waitingForDesktop       atomic.Bool
	updateTrayLabels        func(desktopLabels)
}

func (s *WorkspaceService) live() bool         { return s.raw != nil && s.pairs != nil }
func (s *WorkspaceService) WindowVersion() int { return localapi.AgentGeneration }
func (s *WorkspaceService) Refresh() productpanel.BridgeSnapshot {
	v := s.raw.Refresh()
	if v.State == "FAULTED" && v.Code == "recovery_required" {
		switch n := s.faultWatch.progress.Load(); {
		case n < 0:
			v.Code = "recovery_exhausted"
		case n > 0:
			v.Code = fmt.Sprintf("linux_recovery_attempt_%d", n)
		}
	}
	if v.State == "UNKNOWN" && s.waitingForDesktop.Load() {
		v.Code = "desktop_recovery_waiting"
	}
	v = s.updateObservation.Project(s.ctx, s.open, v, time.Now())
	return s.withPackageProgress(v)
}

func (s *WorkspaceService) withPackageProgress(v productpanel.BridgeSnapshot) productpanel.BridgeSnapshot {
	packageState := s.PackageUpdateStatus().State
	switch {
	case packageState == "INSTALLING" || packageState == "RESTARTING":
		v.UpdateStage = packageState
	case packageState == "WAITING_SAFE" || s.scheduledPackagePending.Load():
		v.UpdateStage = "WAITING_SAFE_RESTART"
	}
	v = v.WithUpdatePhase(packageState)
	if s.packages.approval.Load() {
		packageState = "APPROVAL"
	}
	return s.reportProgress(v, packageState)
}

func (s *WorkspaceService) RefreshNow() productpanel.BridgeSnapshot { return s.Refresh() }
func (s *WorkspaceService) Restart() productpanel.BridgeSnapshot {
	return s.packageResume.Explicit(func() productpanel.BridgeSnapshot {
		s.faultWatch.reset()
		ctx, cancel := context.WithTimeout(s.ctx, 20*time.Second)
		defer cancel()
		client, err := localapi.OpenClient(s.control)
		var code string
		if errors.Is(err, localapi.ErrUnavailable) {
			if err := launcher.EnsureAgent(ctx, s.base, s.self); err != nil {
				code = "linux_recovery_failed"
			}
		} else if err != nil {
			code = "linux_recovery_failed"
		} else {
			code = recoverLinuxAgent(ctx, client, func(ctx context.Context, retiring string) error {
				if retiring == "" {
					return launcher.EnsureAgent(ctx, s.base, s.self)
				}
				return launcher.EnsureAgentAfterUpgrade(ctx, s.base, s.self, retiring)
			})
		}
		value := s.Refresh()
		if code == "" && value.State == "FAULTED" {
			code = "linux_recovery_failed"
		}
		if code != "" {
			value.Code = code
		}
		return value
	})
}
func (s *WorkspaceService) Disconnect() productpanel.BridgeSnapshot {
	v := s.packageResume.Explicit(func() productpanel.BridgeSnapshot {
		s.faultWatch.reset()
		s.updateObservation.Supersede()
		return s.raw.Disconnect()
	})
	return s.withPackageProgress(v)
}
func (s *WorkspaceService) Connect(alias, fp string) productpanel.BridgeSnapshot {
	v := s.packageResume.Explicit(func() productpanel.BridgeSnapshot {
		s.faultWatch.reset()
		s.updateObservation.Supersede()
		return s.raw.Connect(alias, fp)
	})
	if v.Code == "ok" {
		s.requestPeerConnection(fp)
	}
	return s.withPackageProgress(v)
}
func (s *WorkspaceService) SwitchInput(alias, fp string) productpanel.BridgeSnapshot {
	v := s.packageResume.Explicit(func() productpanel.BridgeSnapshot {
		s.faultWatch.reset()
		s.updateObservation.Supersede()
		return s.raw.SwitchInput(alias, fp)
	})
	if v.Code == "ok" && (v.State == "CONNECTING" || v.State == "RECONNECTING") {
		s.requestPeerConnection(fp)
	}
	return s.withPackageProgress(v)
}

func (s *WorkspaceService) SetInboundControl(fp string, allow bool) bool {
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	c, err := localapi.OpenClient(s.control)
	if err != nil {
		return false
	}
	v, err := c.SetInboundControl(ctx, fp, allow)
	return err == nil && v.Status == "COMPLETED" && v.Code == "inbound_control_saved"
}

func (s *WorkspaceService) requestPeerConnection(fp string) {
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	if c, err := localapi.OpenClient(s.control); err == nil {
		_, _ = c.OpenApp(ctx, localapi.AppOpenRequest{Action: "CONNECT", Peer: fp})
	}
}
func Run() error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	base, err := productpath.PrepareLocalData()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	paths, err := productidentity.ResolveWindowsPaths(base)
	if err != nil {
		return err
	}
	// Graphical applications may be launched by the user manager outside the
	// logind session scope. The agent verifies this session's UID and state.
	if os.Getenv("XDG_SESSION_ID") == "" {
		query, done := context.WithTimeout(ctx, time.Second)
		if out, e := exec.CommandContext(query, "loginctl", "show-user", fmt.Sprint(os.Getuid()), "-p", "Display", "--value").Output(); e == nil {
			os.Setenv("XDG_SESSION_ID", strings.TrimSpace(string(out)))
		}
		done()
	}
	s := &WorkspaceService{ctx: ctx, base: base, self: self, control: paths.Control}
	if s.self == packagedWorkspace && len(os.Args) == 2 && os.Args[1] == "--package-resume" {
		s.beginPackageObservation()
	}
	s.setupLinuxTools()
	s.raw = productpanel.NewDesktopBridge(ctx, s.open)
	s.pairs = productpanel.NewSourcePairingBridge(ctx, func() (productpanel.PairingClient, error) { return localapi.OpenClient(paths.Control) })
	assets, err := fs.Sub(frontend.NativeAssets, "dist-linux")
	if err != nil {
		return err
	}
	var win *application.WebviewWindow
	showWindow := func(args []string) {
		if win != nil {
			presentWorkspace(win, args)
			s.reportUIReady()
		}
	}
	show := func() { showWindow(nil) }
	app := application.New(application.Options{Name: "Krasis", Linux: application.LinuxOptions{ApplicationID: "io.github.krasis.Workspace"}, Icon: artwork.Icon, Assets: application.AssetOptions{Handler: application.AssetFileServerFS(assets)}, Services: []application.Service{application.NewService(s)}, SingleInstance: &application.SingleInstanceOptions{UniqueID: "io.github.krasis.Workspace", OnSecondInstanceLaunch: func(data application.SecondInstanceData) { application.InvokeAsync(func() { showWindow(data.Args) }) }}})
	if err := launcher.EnsureAgent(ctx, base, self); err != nil {
		return err
	}
	win = app.Window.NewWithOptions(application.WebviewWindowOptions{Title: "Krasis", Frameless: true, Width: 1000, Height: 640, MinWidth: 720, MinHeight: 480, BackgroundColour: application.NewRGB(24, 27, 33)})
	if s.self == packagedWorkspace {
		s.visibleWindow.Store(win)
		win.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) { s.reportUIReady() })
		go s.runUIReadyReporter()
	}
	tray := app.SystemTray.New()
	tray.SetIcon(artwork.Icon)
	tray.SetLabel("Krasis")
	tray.SetTooltip("Krasis")
	menu := app.NewMenu()
	labels := desktopLocales["en"]
	open := menu.Add(labels.open).OnClick(func(*application.Context) { show() })
	s.shortcuts.showShelf = func() { show(); s.openClipboardShelf(app) }
	shelf := menu.Add(labels.shelf).OnClick(func(*application.Context) { s.shortcuts.showShelf() })
	disconnect := menu.Add(labels.disconnect).OnClick(func(*application.Context) {
		go func() {
			s.Disconnect()
			if ctx.Err() == nil {
				app.Event.Emit("krasis:workspace-changed")
			}
		}()
	})
	menu.AddSeparator()
	quit := menu.Add(labels.quit).OnClick(func(*application.Context) { app.Quit() })
	s.updateTrayLabels = func(labels desktopLabels) {
		open.SetLabel(labels.open)
		shelf.SetLabel(labels.shelf)
		disconnect.SetLabel(labels.disconnect)
		quit.SetLabel(labels.quit)
	}
	tray.SetMenu(menu)
	tray.OnClick(show)
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) { win.Hide(); e.Cancel() })
	go func() {
		s.preparePackagedAgent()
		if s.self == packagedWorkspace {
			err := launcher.WatchPackagedAgent(ctx, s.base, s.self, s.mayRecoverAgent, func(waiting bool) {
				if s.waitingForDesktop.Swap(waiting) != waiting && ctx.Err() == nil {
					app.Event.Emit("krasis:workspace-changed")
				}
			}, s.recoverFault, func() {
				if ctx.Err() == nil {
					app.Event.Emit("krasis:workspace-changed")
				}
			})
			if err != nil {
				fmt.Fprintln(os.Stderr, "Krasis desktop recovery watcher unavailable:", err)
			}
		}
	}()
	go s.followInstalledPackage()
	return app.Run()
}
