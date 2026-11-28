package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"

	"splashmanager/apiserver"
	"splashmanager/logbuf"
	"splashmanager/store"
	"splashmanager/splash"
)

// SplashStateEvent is sent to the page every time the poll loop runs.
var SplashStateEvent = mygo.NewEvent[splash.SplashState]("splashState")

// LogLineEvent is sent to the page for every new log line.
var LogLineEvent = mygo.NewEvent[logbuf.Line]("logLine")

func main() {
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
	relay := apiserver.New(st, svc.RelayBase)
	relay.SetLogSink(logs.Push)
	// The web UI (served at the relay's root) calls these same methods over
	// the network bridge.
	relay.RPC().Register("API", svc.API())
	if err := svc.SetRelay(relay); err != nil {
		log.Println("api relay:", err) // app still runs; UI shows the error
	}
	mygo.Bind(svc.API())

	// First scan of the configured folders (models upsert into the registry
	// the relay's /models serves).
	go func() { _, _ = svc.API().ScanAll() }()

	// The WhenReady callback runs on the main thread and returns right away,
	// so anything it defers (ctx cancel, unsubscribe) dies with it: the poll
	// loop and the window log stream must live in the main scope instead.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	logCh := logs.Subscribe()
	defer logs.Unsubscribe(logCh)
	webLogCh := logs.Subscribe()
	defer logs.Unsubscribe(webLogCh)
	go func() {
		for l := range webLogCh {
			relay.Publish("logLine", l) // web-UI clients
		}
	}()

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
		_ = win

		tick := make(chan splash.SplashState, 1)
		go svc.RunPollLoop(ctx, tick)
		go func() {
			for st := range tick {
				relay.Publish("splashState", st) // web-UI clients
				// an emit before the page finishes loading must not kill the
				// poll loop — drop the tick and keep pumping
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
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
