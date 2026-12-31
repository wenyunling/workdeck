//go:build windows

package main

import (
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"tempodesk"
	"tempodesk/internal/reminder"
	"tempodesk/internal/server"
	"tempodesk/internal/store"
	"tempodesk/internal/types"
)

const appTitle = "Workdeck"

type trayMsg struct {
	today  int
	target int
}

type balloonMsg struct {
	title string
	body  string
}

func main() {
	runtime.LockOSThread()
	enablePerMonitorDPI()

	mutex, ok := ensureSingleInstance(appTitle)
	if !ok {
		return
	}
	if mutex != 0 {
		defer windows.CloseHandle(mutex)
	}

	st := store.New(store.DefaultDataDir())
	distSub, err := fs.Sub(tempodesk.DistFS, "dist")
	if err != nil {
		return
	}

	var (
		mu             sync.Mutex
		pendingTray    *trayMsg
		pendingBalloon []balloonMsg
		hwnd           uintptr
		trayHwnd       uintptr
		tray           *trayManager
	)

	postTray := func(today, target int) {
		mu.Lock()
		pendingTray = &trayMsg{today: today, target: target}
		h := trayHwnd
		if h == 0 {
			h = hwnd
		}
		mu.Unlock()
		if h != 0 {
			procPostMessageW.Call(h, wmTrayUpdate, 0, 0)
		}
	}

	postBalloon := func(title, body string) {
		mu.Lock()
		pendingBalloon = append(pendingBalloon, balloonMsg{title: title, body: body})
		h := trayHwnd
		if h == 0 {
			h = hwnd
		}
		mu.Unlock()
		if h != 0 {
			procPostMessageW.Call(h, wmTrayNotify, 0, 0)
		}
	}

	srv := server.New(st, distSub, server.Callbacks{
		OnProgress:   postTray,
		OnAutoLaunch: syncAutoLaunch,
		OnNotify:     postBalloon,
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return
	}
	defer ln.Close()

	httpSrv := &http.Server{Handler: srv.Handler()}
	go func() {
		_ = httpSrv.Serve(ln)
	}()
	defer httpSrv.Close()

	serverURL := fmt.Sprintf("http://%s/", ln.Addr().String())

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  filepath.Join(st.DataDir(), "webview2"),
		WindowOptions: webview2.WindowOptions{
			Title:  appTitle,
			Width:  960,
			Height: 640,
			Center: true,
		},
	})
	if w == nil {
		return
	}
	defer w.Destroy()

	w.SetSize(820, 560, webview2.HintMin)
	w.Init("window.__TEMPODESK_GO__ = true;")

	hwnd = uintptr(w.Window())

	bigIcon := createIconFromPNG(tempodesk.IconPNG, 64)
	smallIcon := createIconFromPNG(tempodesk.IconPNG, 32)
	normalTrayIcon := createIconFromPNG(tempodesk.TrayNormalPNG, 32)
	doneTrayIcon := createIconFromPNG(tempodesk.TrayDonePNG, 32)
	defer destroyIcon(bigIcon)
	defer destroyIcon(smallIcon)
	defer destroyIcon(normalTrayIcon)
	defer destroyIcon(doneTrayIcon)

	setWindowIcons(hwnd, bigIcon, smallIcon)

	// Host the tray icon on an invisible top-level helper window so right-clicking the tray
	// never brings the main WebView2 window to the foreground.
	trayHwnd = createTrayHostWindow()
	if trayHwnd == 0 {
		trayHwnd = hwnd
	} else {
		defer destroyTrayHostWindow(trayHwnd)
	}

	var hooks *windowHooks
	popup := newTrayPopupMenu(func(action trayMenuAction) {
		if hooks == nil {
			return
		}
		switch action {
		case actionOpen:
			if hooks.onOpen != nil {
				hooks.onOpen()
			}
		case actionQuickLog:
			if hooks.onQuickLog != nil {
				hooks.onQuickLog()
			}
		case actionRefresh:
			if hooks.onRefresh != nil {
				hooks.onRefresh()
			}
		case actionQuit:
			if hooks.onQuit != nil {
				hooks.onQuit()
			}
		}
	})
	defer popup.destroy()

	tray = newTrayManager(trayHwnd, normalTrayIcon, doneTrayIcon, popup)
	tray.add()
	defer tray.remove()

	sched := reminder.NewScheduler(
		func() types.TempoSettings { return st.LoadSettings() },
		func() (int, error) { return srv.FetchTodaySeconds() },
		postBalloon,
	)
	sched.Start()
	defer sched.Stop()

	hooks = &windowHooks{
		taskbarCreated: registerTaskbarCreated(),
		tray:           tray,
		onOpen: func() {
			showWindow(hwnd)
			srv.BroadcastEvent("focus-today")
		},
		onQuickLog: func() {
			showWindow(hwnd)
			srv.BroadcastEvent("open-quick-log")
		},
		onRefresh: func() {
			srv.RefreshProgressAsync()
			srv.BroadcastEvent("refresh")
		},
		onDrainTray: func() {
			mu.Lock()
			m := pendingTray
			pendingTray = nil
			mu.Unlock()
			if m != nil {
				tray.updateProgress(m.today, m.target)
			}
		},
		onDrainBalloon: func() {
			mu.Lock()
			list := pendingBalloon
			pendingBalloon = nil
			mu.Unlock()
			for _, b := range list {
				tray.showBalloon(b.title, b.body)
			}
		},
	}
	hooks.onQuit = func() {
		hooks.isQuitting = true
		w.Terminate()
	}
	subclassWindow(hwnd, hooks)

	syncAutoLaunch(st.LoadSettings().AutoLaunch)
	srv.StartMCPFromSettings()
	defer srv.StopMCP()
	srv.RefreshProgressAsync()

	w.Navigate(serverURL)
	w.Run()
}
