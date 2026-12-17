package main

import (
	"context"
	"flag"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"splashmanager/apiserver"
	"splashmanager/logbuf"
	"splashmanager/routerd"
	"splashmanager/routerstate"
	"splashmanager/splash"
	"splashmanager/store"
)

// SplashStateEvent is sent to the page every time the poll loop runs.
var SplashStateEvent = mygo.NewEvent[splash.SplashState]("splashState")

// LogLineEvent is sent to the page for every new log line.
var LogLineEvent = mygo.NewEvent[logbuf.Line]("logLine")

// NavigateEvent asks the page to switch to a view (tray menu items).
var NavigateEvent = mygo.NewEvent[string]("navigate")

func main() {
	// Hidden router mode: RouterCtl spawns this same binary with
	// --splashrouter so the daemon always exists — a production .app bundle
	// has no bin/ directory next to it, and a file search for the router
	// binary fails there. The daemon code lives in the routerd package.
	if len(os.Args) > 1 && os.Args[1] == "--splashrouter" {
		fs := flag.NewFlagSet("splashrouter", flag.ExitOnError)
		statePath := fs.String("state", routerstate.Path(), "router state file")
		dbPath := fs.String("db", routerd.DefaultDBPath(), "SQLite registry (read-only)")
		_ = fs.Parse(os.Args[2:])
		if err := routerd.Run(*statePath, *dbPath); err != nil {
			log.Fatal(err)
		}
		return
	}
	svc := splash.NewService("http://127.0.0.1:8000")
	st, err := store.Open(store.DataDir())
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	// Restore the last configured Splash base URL.
	if base, _ := st.GetSetting("splash_base"); base != "" {
		svc.SetBase(base)
	}
	svc.SetStore(st)
	// First run: everything lives under ~/splashmanager — seed the models
	// folder when no folders are configured yet.
	if fs, _ := st.Folders(); len(fs) == 0 {
		models := filepath.Join(store.DataDir(), "models")
		_ = os.MkdirAll(models, 0o755)
		_ = st.AddFolder(models)
	}

	logs := logbuf.New()
	svc.SetLogs(logs)

	logs.Push("app", "SplashManager started — app/engine/api lines stream here live")
	// First run: the app installs the engine it runs itself (progress in
	// Settings → Engine; on success splash_path already points at it).
	if sp, _ := st.GetSetting("splash_path"); sp == "" {
		logs.Push("app", "First run: installing the latest engine — Settings → Engine")
		_ = svc.API().InstallEngineWeb("")
	}

	// Auto-update: on startup (when enabled), compare the installed Splash
	// version with the latest release and notify when a newer one exists.
	if st.AutoUpdateEngine() {
		go func() {
			latest, err := svc.API().LatestEngineVersion()
			if err != nil || latest == "" {
				return
			}
			engines := svc.API().InstalledEngines()
			current := ""
			for _, e := range engines {
				if e.Current {
					current = e.Version
					break
				}
			}
			if current != "" && latest != current {
				logs.Push("update", "New engine version available: "+latest+" (current "+current+") — Settings → Engine")
			}
		}()
	}
	relay := apiserver.New(st, svc.RelayBase)
	relay.SetLogSink(logs.Push)
	relay.SetAutoLoad(svc.AutoLoad)
	relay.SetEngineModelID(svc.EngineModelID)
	// The web UI (served at the relay's root) calls these same methods over
	// the network bridge.
	relay.RPC().Register("API", svc.API())
	if err := svc.SetRelay(relay); err != nil {
		log.Println("api relay:", err) // app still runs; UI shows the error
	}
	// The standalone router owns the public API port and survives quit while
	// an engine is active. Sync it from the poll loop; stop it on quit when
	// no engine is running. A dedicated ticker re-spawns it if it dies
	// mid-session (independent of engine ticks, which stop when no engine
	// runs — exactly when the router must still serve).
	routerCtl := splash.NewRouterCtl(svc, logs.Push)
	routerCtl.EnsureRunning()
	svc.SetRouterSync(routerCtl.Sync)
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for range t.C {
			routerCtl.EnsurePeriodic()
		}
	}()
	// Self-heal: the router is a detached daemon, but if it dies mid-session
	// (crash, external kill) the API port must not stay dead. A dedicated
	// ticker runs even when the engine is idle (no poll ticks).
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for range t.C {
			routerCtl.EnsurePeriodic()
		}
	}()
	mygo.Bind(svc.API())

	// First scan of the configured folders (models upsert into the registry
	// the relay's /models serves).
	go func() { _, _ = svc.API().ScanAll() }()

	// The WhenReady callback runs on the main thread and returns right away,
	// so anything it defers (ctx cancel, unsubscribe) dies with it: the poll
	// loop and the window log stream must live in the main scope instead.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = svc.API().ScanAll()
			}
		}
	}()
	logCh := logs.Subscribe()
	defer logs.Unsubscribe(logCh)
	webLogCh := logs.Subscribe()
	defer logs.Unsubscribe(webLogCh)
	go func() {
		for l := range webLogCh {
			relay.Publish("logLine", l) // web-UI clients
		}
	}()

	quitting := false
	// The tray submenu and the web UI's Exit button both quit through
	// API.ExitApp, which unloads the model first on "exit complete" and
	// then runs this hook.
	svc.SetExit(func() {
		quitting = true
		mygo.App.Quit()
	})
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           "SplashManager",
			Width:           1080,
			Height:          700,
			MinWidth:        700,
			MinHeight:       460,
			BackgroundColor: "light-dark(#ececec, #1e1e1e)", // the page's --bg in src/style.css
			StateKey:        "main",
			URL:             "/",
		})
		// X hides the window: the app lives in the menu bar. The Dock icon
		// brings the window back. Only a real quit may close the window —
		// prepareQuit closes the windows through OnClose, so an
		// unconditional PreventDefault would cancel the quit itself.
		win.OnClose(func(e *mygo.CloseEvent) {
			if quitting {
				return
			}
			e.PreventDefault()
			win.Hide()
		})
		mygo.App.OnActivate(func(hasVisible bool) {
			if !hasVisible {
				win.Show()
				win.Focus()
			}
		})

		// Menu-bar icon with a live model status line.
		var statusItem *mygo.MenuItem
		var modelSync func(splash.SplashState)
		if tray, err := mygo.NewTray(mygo.TrayOptions{ID: "splashmanager", Icon: trayIcon(), IconIsTemplate: true}); err == nil {
			statusItem = &mygo.MenuItem{ID: "status", Label: "SplashManager", Subtitle: "no model", Disabled: true}
			statusItem.SetBadgeShape(mygo.BadgeShapePill)
			openView := func(view string) func(*mygo.MenuItem, *mygo.Window) {
				return func(*mygo.MenuItem, *mygo.Window) {
					if !win.IsVisible() {
						win.Show()
					}
					win.Focus()
					_ = NavigateEvent.Emit(win, view)
				}
			}
			var (
				modelMu  sync.Mutex
				modelNow string
				lastSync string
			)
			currentModel := func() string {
				modelMu.Lock()
				defer modelMu.Unlock()
				return modelNow
			}
			unloadModel := func(*mygo.MenuItem, *mygo.Window) {
				go func() {
					if _, err := svc.API().UnloadModel(); err != nil {
						log.Println("unload from menu:", err)
					}
				}()
			}
			exitApp := func(complete bool) func(*mygo.MenuItem, *mygo.Window) {
				return func(*mygo.MenuItem, *mygo.Window) {
					// the unload (exit complete) runs off the main thread;
					// App.Quit posts to the main loop itself
					go func() {
						if _, err := svc.API().ExitApp(complete); err != nil {
							log.Println("exit from menu:", err)
						}
					}()
				}
			}
			modelSettings := func(*mygo.MenuItem, *mygo.Window) {
				if !win.IsVisible() {
					win.Show()
				}
				win.Focus()
				if id := currentModel(); id != "" {
					_ = NavigateEvent.Emit(win, "model:"+id)
				}
			}
			// The whole menu is rebuilt when the model state changes: updating
			// a submenu's items in place does not refresh them in the tray.
			buildTrayMenu := func(name, status string) *mygo.Menu {
				nameLabel, subtitle := "No model loaded", "no model"
				if name != "" {
					nameLabel, subtitle = name, status
				}
				return mygo.NewMenu([]*mygo.MenuItem{
					statusItem,
					mygo.Separator(),
					{ID: "model", Label: "Model", Subtitle: subtitle, Submenu: []*mygo.MenuItem{
						{ID: "model-name", Label: nameLabel, Disabled: true},
						mygo.Separator(),
						{ID: "model-unload", Label: "Unload model", Disabled: name == "", Click: unloadModel},
						{ID: "model-settings", Label: "Model settings…", Disabled: name == "", Click: modelSettings},
					}},
					mygo.Separator(),
					{ID: "models", Label: "Models", Click: openView("models")},
					{ID: "settings", Label: "Settings", Click: openView("settings")},
					mygo.Separator(),
					{ID: "quit", Label: "Quit", Submenu: []*mygo.MenuItem{
						// both run the quit sequence (OnBeforeQuit → the
						// router stops when no engine runs); exit complete
						// unloads the model first
						{ID: "quit-front", Label: "Exit front", Subtitle: "keep the model loaded", Click: exitApp(false)},
						{ID: "quit-complete", Label: "Exit complete", Subtitle: "unload the model and exit", Click: exitApp(true)},
					}},
				})
			}
			tray.SetMenu(buildTrayMenu("", "stopped"))
			modelSync = func(st splash.SplashState) {
				name := svc.API().ProcessServing()
				if name == "" {
					name = st.Model
				}
				status := svc.API().ProcessStatus()
				key := name + "|" + status
				if key == lastSync {
					return
				}
				lastSync = key
				modelMu.Lock()
				modelNow = name
				modelMu.Unlock()
				// derive <provider>/<modelname> for the tray menu subtitle
				displayName := name
				if name != "" {
					if models := svc.API().KnownModels(); models != nil {
						for _, m := range models {
							if m.ID == name {
								// derive provider from parent folder
								parts := strings.Split(m.Path, "/")
								if len(parts) >= 2 {
									provider := parts[len(parts)-2]
									displayName = provider + "/" + name
								}
								break
							}
						}
					}
				}
				tray.SetMenu(buildTrayMenu(displayName, status))
			}
		} else {
			log.Println("tray:", err)
		}

		tick := make(chan splash.SplashState, 1)
		go svc.RunPollLoop(ctx, tick)
		go func() {
			for st := range tick {
				relay.Publish("splashState", st) // web-UI clients
				routerCtl.Sync()                 // keep the router state fresh
				// menu-bar status line (in-memory calls, no network)
				if modelSync != nil {
					modelSync(st)
				}
				if statusItem != nil {
					switch procStatus := svc.API().ProcessStatus(); {
					case procStatus == "starting" && svc.API().ProcessServing() != "":
						statusItem.SetSubtitle("loading " + svc.API().ProcessServing() + "…")
						statusItem.SetBadge("")
					case st.Model != "":
						statusItem.SetSubtitle(st.Model)
						statusItem.SetBadge("loaded")
					default:
						statusItem.SetSubtitle("no model")
						statusItem.SetBadge("")
					}
				}
				// an emit before the page finishes loading must not kill
				// the poll loop — drop the tick and keep pumping
				if SplashStateEvent.Emit(win, st) != nil {
					continue
				}
			}
		}()
		go func() {
			var lastFail time.Time
			for l := range logCh {
				// same: a failed emit (page not ready yet) drops one line,
				// not the whole log stream — but record it in the buffer so
				// a permanently broken bridge becomes visible in Logs
				if err := LogLineEvent.Emit(win, l); err != nil && time.Since(lastFail) > 10*time.Second {
					lastFail = time.Now()
					logs.Push("app", "(log event delivery failed: "+err.Error()+")")
				}
			}
		}()
	})
	// The engine must not outlive the app: an orphaned engine keeps its port
	// and weights, and the next load would start a second engine on a new
	// port. stop() is a hard kill — synchronous and fast (a soft release is
	// pointless right before the process goes).
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		// OnBeforeQuit also runs when macOS is shutting down. Mark the app as
		// quitting before the window's OnClose handler runs, otherwise the
		// menu-bar window can cancel the system's quit request. Do not unload:
		// the engine is independent and must remain in the background. The
		// router follows the same rule: it stays while the engine lives and
		// is killed here only when no engine is running.
		quitting = true
		routerCtl.StopIfIdle()
	})
	mygo.App.OnQuitCanceled(func() {
		quitting = false
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
