package splash

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"splashmanager/store"
)

// generalLaunchFlag maps a launch_options key to the serve-native flag.
// Positionals are handled separately.
func generalLaunchFlag(k string) string {
	switch k {
	case "max_memory":
		return "" // positional — handled via buildArgs
	case "max_cache_disk":
		return "" // positional
	default:
		return "--" + strings.Replace(k, "_", "-", -1)
	}
}

// ProcessManager owns the `splash serve` subprocess (subtask 4). Splash has
// no load/unload HTTP API: loading a model = (re)starting the server with
// that model; unloading = soft release, then termination.
type ProcessManager struct {
	svc     *Service
	st      *store.Store
	binPath string // path to the splash binary (setting splash_path)

	opMu    sync.Mutex
	mu      sync.Mutex
	cmd     *exec.Cmd
	loadID  string // model id being served, "" when none
	status  string // stopped | starting | ready | failed
	lastErr string // last failure's engine output tail (for the UI error modal)
	stage   string // load stage from the engine's log lines: starting | loading | warming | ready
	warmN   int    // "Warming up · N of M steps"
	warmM   int
	cancel  context.CancelFunc
	quit    chan struct{}
	deadCh  chan struct{} // closed by run() when the process is reaped
	logSink func(line string)

	// llama.cpp per-request view, parsed from the engine's log stream
	llamaReq llamaRequestStore

	// engine fallback: the load walks the chain when an engine gives up
	chain        []EngineKind   // remaining candidates, preferred first
	curKind      EngineKind     // kind of the running attempt
	engineID     string         // the engine's own id for the loaded model (mlx-serve: the dir basename)
	tried        []string       // per-engine skip/failure notes for the final error
	pendPath     string         // model dir of the pending load
	pendFormat   string         // format of the pending load (mlx | gguf) — steers engine-specific flag mappings
	pendOvr      map[string]any // per-model flags of the pending load
	pendGL       map[string]string
	pendPort     int
	stopSeq      int              // bumped by stop(); guards the fallback handoff
	warmGen      int              // bumped by startChain(); ties the stall watch to one attempt
	warmStall    *warmStallState  // the running attempt's warmup-stall watch
	stallRetries int              // warmup-stall retries of the current load (reset on a fresh load)
	offlineTicks int              // consecutive poll ticks the ready engine did not answer
	residents    map[string]int64 // mlx-serve resident model IDs → last-used Unix milli
}

// LoadProgress is the engine load's progress, parsed from its log lines.
type LoadProgress struct {
	Stage string `json:"stage"` // starting | loading | warming | ready
	Step  int    `json:"step"`
	Steps int    `json:"steps"`
}

func NewProcessManager(svc *Service, st *store.Store) *ProcessManager {
	p := &ProcessManager{svc: svc, st: st, status: "stopped", residents: map[string]int64{}}
	if v, _ := st.GetSetting("splash_path"); v != "" {
		p.binPath = v
	}
	return p
}

// SetLogSink registers the engine output sink (source, line).
func (p *ProcessManager) SetLogSink(fn func(line string)) { p.logSink = fn }

// BinaryPath returns the configured splash executable.
func (p *ProcessManager) BinaryPath() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.binPath
}

// SetBinaryPath sets the splash executable used by future loads.
func (p *ProcessManager) SetBinaryPath(path string) error {
	p.mu.Lock()
	p.binPath = path
	p.mu.Unlock()
	return p.st.SetSetting("splash_path", path)
}

// Status returns the process state: stopped | starting | ready | failed.
func (p *ProcessManager) Status() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

// LastError returns the last failure's engine output tail ("" when none).
func (p *ProcessManager) LastError() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastErr
}

// Serving returns the model id currently requested to serve.
func (p *ProcessManager) Serving() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.loadID
}

// IsServing reports whether id is actively being served: the current
// load is starting or ready, or id is a live mlx-serve resident. A
// failed/stopped load keeps its loadID by design (the UI shows the
// failure against that model), so loadID alone must not count as
// serving — guards like model deletion would otherwise refuse forever
// after a failed load.
func (p *ProcessManager) IsServing(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.curKind == EngineMLXServe && p.status == "ready" {
		if _, ok := p.residents[id]; ok {
			return true
		}
	}
	if p.loadID != id {
		return false
	}
	return p.status == "starting" || p.status == "ready"
}

// ForgetModel drops any stale load/resident state for a deleted model
// (its loadID may linger from a failed load by design).
func (p *ProcessManager) ForgetModel(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.loadID == id {
		p.loadID = ""
	}
	delete(p.residents, id)
}

// ResidentLimit returns the configured multi-model resident cap for mlx-serve.
// Splash and llama.cpp always have an effective cap of 1.
func (p *ProcessManager) ResidentLimit() int {
	if p.curKind != EngineMLXServe {
		return 1
	}
	if p.st == nil {
		return 1
	}
	gl, err := p.st.GetLaunchOptions()
	if err != nil {
		return 1
	}
	n, err := strconv.Atoi(gl["resident_models"])
	if err != nil || n < 1 || n > 10 {
		return 1
	}
	return n
}

// ResidentModels returns resident mlx-serve app model IDs.
func (p *ProcessManager) ResidentModels() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.residents))
	for id := range p.residents {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// TouchResident marks a resident model as recently used.
func (p *ProcessManager) TouchResident(modelID string) {
	p.mu.Lock()
	if p.residents != nil {
		p.residents[modelID] = time.Now().UnixMilli()
	}
	p.mu.Unlock()
}

// EvictLRU removes one resident model when a new mlx-serve load is needed.
// It never evicts the requested model or the active process target.
func (p *ProcessManager) EvictLRU(exceptModel string) (string, error) {
	p.mu.Lock()
	if p.curKind != EngineMLXServe {
		p.mu.Unlock()
		return "", fmt.Errorf("LRU eviction is only available for mlx-serve")
	}
	limit := p.ResidentLimit()
	if len(p.residents) < limit {
		p.mu.Unlock()
		return "", nil
	}
	var victim string
	var oldest int64
	for id, used := range p.residents {
		if id == exceptModel {
			continue
		}
		if victim == "" || used < oldest {
			victim, oldest = id, used
		}
	}
	p.mu.Unlock()
	if victim == "" {
		return "", fmt.Errorf("resident limit reached and no evictable model")
	}
	var modelPath string
	if ms, err := p.st.Models(); err == nil {
		for _, m := range ms {
			if m.ID == victim {
				modelPath = m.Path
				break
			}
		}
	}
	if modelPath == "" {
		p.mu.Lock()
		delete(p.residents, victim)
		p.mu.Unlock()
		return victim, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := p.svc.client.UnloadModelByPath(ctx, modelPath); err != nil {
		return "", err
	}
	p.mu.Lock()
	delete(p.residents, victim)
	p.mu.Unlock()
	return victim, nil
}

// UnloadResident frees one resident model without stopping mlx-serve.
func (p *ProcessManager) UnloadResident(modelID string) error {
	p.mu.Lock()
	multi := p.curKind == EngineMLXServe && p.ResidentLimit() > 1
	p.mu.Unlock()
	if !multi {
		return p.UnloadModel()
	}
	var modelPath string
	if ms, err := p.st.Models(); err == nil {
		for _, m := range ms {
			if m.ID == modelID {
				modelPath = m.Path
				break
			}
		}
	}
	if modelPath == "" {
		return fmt.Errorf("model path not found: %s", modelID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := p.svc.client.UnloadModelByPath(ctx, modelPath); err != nil {
		return err
	}
	p.mu.Lock()
	delete(p.residents, modelID)
	if p.loadID == modelID {
		p.loadID = ""
	}
	p.mu.Unlock()
	return nil
}

// LoadProgress returns the stage parsed from the engine's log lines.
func (p *ProcessManager) LoadProgress() LoadProgress {
	p.mu.Lock()
	defer p.mu.Unlock()
	return LoadProgress{Stage: p.stage, Step: p.warmN, Steps: p.warmM}
}

// readyGrace is how many consecutive poll ticks (2 s each) a ready engine may
// stop answering before it is treated as dead.
const readyGrace = 3

// watchReady fails a ready engine that stops answering: the status must not
// keep saying "loaded" while nothing is listening. The engine process is
// killed so the supervisor in run() restarts it or falls back.
func (p *ProcessManager) watchReady(online bool) {
	p.mu.Lock()
	if online || p.status != "ready" {
		p.offlineTicks = 0
		p.mu.Unlock()
		return
	}
	p.offlineTicks++
	if p.offlineTicks < readyGrace {
		p.mu.Unlock()
		return
	}
	p.offlineTicks = 0
	p.status = "failed"
	p.lastErr = "engine stopped answering"
	var pid int
	if p.cmd != nil && p.cmd.Process != nil {
		pid = p.cmd.Process.Pid
	}
	kind, modelID := p.curKind, p.loadID
	p.mu.Unlock()
	p.logf("engine stopped answering while ready — failing the load")
	if kind == EngineMLXServe {
		// loadFailed stops the server and hands the load to the next engine;
		// a bare restart would not reload the model by path
		go p.loadFailed(modelID, "the engine stopped answering")
		return
	}
	if pid != 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}

// SetReady flips the process to "ready" (the poll loop calls it once the
// engine reports the requested model served).
func (p *ProcessManager) SetReady() {
	p.mu.Lock()
	if p.status == "starting" {
		p.status = "ready"
		p.stage = "ready"
	}
	p.mu.Unlock()
}

// noteProgress tracks the load stage from the engine's own log lines.
// Lines may carry the launcher's "HH:MM:SS " prefix — strip it first.
func (p *ProcessManager) noteProgress(raw string) {
	line := raw
	if i := strings.IndexByte(raw, ' '); i >= 0 && len(raw[:i]) == 8 {
		line = raw[i+1:]
	}
	switch {
	case strings.HasPrefix(line, "Server listening on "):
		p.setStage("loading", 1, 6)
	case strings.Contains(line, "parsed tokenizer"):
		p.setStage("loading", 2, 6)
	case strings.HasPrefix(line, "Loaded ") && strings.Contains(line, " weights from "):
		p.setStage("loading", 3, 6)
	case strings.HasPrefix(line, "Eval all weights"):
		p.setStage("warming", 4, 6)
	case strings.HasPrefix(line, "ngram table warm: done"):
		p.setStage("warming", 5, 6)
	case strings.HasPrefix(line, "Loading ·"):
		p.setStage("loading", 0, 0)
	case strings.HasPrefix(line, "Weights loaded in"):
		p.setStage("warming", 0, 0)
	case strings.HasPrefix(line, "Ready ·"):
		p.setStage("ready", 0, 0)
	case strings.HasPrefix(line, "Warming up ·"):
		if n, m, ok := parseWarmSteps(line); ok {
			p.setStage("warming", n, m)
		}
	}
}

func (p *ProcessManager) setStage(stage string, n, m int) {
	p.mu.Lock()
	p.stage, p.warmN, p.warmM = stage, n, m
	p.mu.Unlock()
}

// parseWarmSteps reads "Warming up · N of M steps".
func parseWarmSteps(line string) (int, int, bool) {
	rest := strings.TrimPrefix(line, "Warming up · ")
	nStr, mStr, ok := strings.Cut(rest, " of ")
	if !ok {
		return 0, 0, false
	}
	n, err1 := strconv.Atoi(nStr)
	m, err2 := strconv.Atoi(strings.TrimSuffix(mStr, " steps"))
	return n, m, err1 == nil && err2 == nil
}

// warmStallWindow is how long the warmup may stay on the same step before
// the app kills the attempt and retries it: the memory governor denies
// reservations while the host has no headroom, and the warmup step waits
// for them — a cold shader compile can take minutes, so the window is
// generous (the user's stall showed 50+ s without moving).
var warmStallWindow = 3 * time.Minute

// maxWarmStallRetries bounds the automatic retries of one load: after the
// engine has stalled this many times mid-warmup, the load fails for real
// (the user's unload → load stays the manual remedy).
const maxWarmStallRetries = 2

// warmStallTick is the watch's check interval (tests shorten it).
var warmStallTick = 10 * time.Second

// warmStallRetryDelay lets the stalled engine's port and memory settle
// before the retry launches (tests shorten it).
var warmStallRetryDelay = 2 * time.Second

// warmStallState is one attempt's warmup-stall watch. A goroutine started
// with the attempt checks, every 10 s, whether the warmup step counter has
// moved; when it has not for warmStallWindow, it asks the manager to retry
// the load. The generation ties the watch to its attempt: a new load, a
// stop, or a retry invalidates it and it stands down.
type warmStallState struct {
	gen      int
	modelID  string
	lastStep int // warmN at the last observed change
	lastMove time.Time
	kill     bool          // the watch killed the attempt: run() must not restart it
	done     chan struct{} // closed when the watch stops (retry fired, or superseded)
}

// LoadModel (re)starts the server with the model id from the registry.
// Restart-on-failure with backoff, up to 2 consecutive failures before
// giving up (the docs' quarantine pattern, simplified).
func (p *ProcessManager) LoadModel(modelID string) error {
	return p.load(modelID, nil)
}

// LoadChoice is the engine picked for one load from the UI's "Load with…"
// modal. It overrides the model's engine override in memory only.
type LoadChoice struct {
	Kind   EngineKind
	Runner string // llama.cpp runner id ("official:<version>" or a custom id); "" = default
}

// LoadModelWith loads the model with the chosen engine for this load only.
func (p *ProcessManager) LoadModelWith(modelID string, choice LoadChoice) error {
	return p.load(modelID, &choice)
}

func (p *ProcessManager) load(modelID string, choice *LoadChoice) error {
	p.opMu.Lock()
	defer p.opMu.Unlock()
	return p.loadLocked(modelID, choice, false)
}

// loadLocked is load()'s body; opMu must be held by the caller (the
// warmup-stall retry calls it under the same lock it already holds).
// retry marks a warmup-stall retry: the stall-retry counter survives it;
// a fresh load resets it.
func (p *ProcessManager) loadLocked(modelID string, choice *LoadChoice, retry bool) error {
	m, err := p.modelByID(modelID)
	if err != nil {
		return err
	}
	ovr, err := p.st.Overrides(modelID)
	if err != nil {
		log.Println("overrides:", err)
	}
	if choice != nil {
		flags := map[string]any{}
		for k, v := range ovr.Flags {
			flags[k] = v
		}
		flags[store.OverrideEngine] = string(choice.Kind)
		if choice.Runner != "" {
			flags[store.OverrideLlamaRunner] = choice.Runner
		} else {
			delete(flags, store.OverrideLlamaRunner)
		}
		ovr.Flags = flags
	}
	gl, err := p.st.GetLaunchOptions()
	if err != nil {
		log.Println("launch options:", err)
	}
	p.mu.Lock()
	curKind, curStatus := p.curKind, p.status
	alreadyResident := p.residents != nil && p.residents[modelID] > 0
	p.mu.Unlock()
	if curKind == EngineMLXServe && curStatus == "ready" && p.ResidentLimit() > 1 {
		if alreadyResident {
			p.TouchResident(modelID)
			p.mu.Lock()
			p.loadID = modelID
			p.status = "ready"
			p.stage = "ready"
			p.mu.Unlock()
			p.setStage("ready", 6, 6)
			return nil
		}
		if _, err := p.EvictLRU(modelID); err != nil {
			return err
		}
		loadCtx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		if err := p.svc.client.LoadModelByPath(loadCtx, m.Path); err != nil {
			p.mu.Lock()
			p.status = "failed"
			p.lastErr = "mlx-serve load failed: " + err.Error()
			p.mu.Unlock()
			return err
		}
		p.mu.Lock()
		p.loadID = modelID
		p.status = "ready"
		p.stage = "ready"
		p.engineID = filepath.Base(m.Path)
		if p.residents == nil {
			p.residents = map[string]int64{}
		}
		p.residents[modelID] = time.Now().UnixMilli()
		p.mu.Unlock()
		p.setStage("ready", 6, 6)
		p.logf("mlx-serve resident load %s", modelID)
		return nil
	}
	p.mu.Lock()
	oldDead := p.deadCh
	p.mu.Unlock()
	p.stop() // any previous process first (stop sets "stopped")
	if oldDead != nil {
		// SIGKILL is async: wait for the reap so the engine has released
		// its port, or the free-port probe below sees the dying socket as
		// busy and drifts to the next one
		select {
		case <-oldDead:
		case <-time.After(3 * time.Second):
		}
	}
	port, err := p.enginePort()
	if err != nil {
		return err
	}
	// fallback is an auto-mode feature: with no per-model engine override the
	// load walks the whole chain (general default first, then the rest in
	// canonical order); a pinned engine (explicit override) runs alone — an
	// engine that is not installed is skipped either way
	kind := EngineKindFrom(p.st.EngineKind())
	pinned := ""
	if e := stringDefault(ovr.Flags[store.OverrideEngine], ""); e != "" {
		kind = EngineKindFrom(e)
		pinned = string(kind)
	}
	// a pinned engine that is not installed hands the load to the default
	// engine (Settings → Engine) for this load; the pin itself stays saved
	if pinned != "" && p.engineBinPathFor(kind, ovr.Flags) == "" {
		p.logf("%s is not installed — loading %s with the default engine", pinned, modelID)
		pinned = ""
		kind = EngineKindFrom(p.st.EngineKind())
	}
	// GGUF models default to llama.cpp first (the priority engine for
	// GGUF); the model modal can pin splash or mlx-serve. The default
	// (unpinned) keeps the auto chain — llama.cpp first, then the rest
	// in canonical order as fallback.
	if pinned == "" && strings.EqualFold(m.Format, "gguf") {
		kind = EngineLlamaCpp
	}
	p.mu.Lock()
	p.loadID = modelID
	var chain []EngineKind
	if pinned == "" {
		chain = EngineChain(kind)
	} else {
		chain = []EngineKind{kind}
	}
	p.chain = chain
	p.tried = nil
	if !retry {
		// a fresh load starts the stall-retry budget over; a warmup-stall
		// retry keeps its count so the retries stay bounded
		p.stallRetries = 0
	}
	p.curKind = ""
	p.pendPath = m.Path
	p.pendFormat = m.Format
	p.pendOvr = ovr.Flags
	// engine-level mlx-serve options ride the launch options map (the
	// launch reads them by key; per-model overrides still win)
	for k, v := range p.st.MLXOptions() {
		if v != "" {
			gl[k] = v
		}
	}
	if v := gl["resident_models"]; v != "" {
		n, err := strconv.Atoi(v)
		if err == nil && n >= 1 && n <= 10 {
			gl["max_resident_models"] = strconv.Itoa(n)
		}
	}
	// llama.cpp engine options ride the same map (keys are llama_*-prefixed,
	// so they never clash with the mlx-serve ones)
	for k, v := range p.st.LlamaOptions() {
		if v != "" {
			gl[k] = v
		}
	}
	p.pendGL = gl
	p.pendPort = port
	p.mu.Unlock()

	if !p.startChain() {
		err := fmt.Errorf("no usable engine for %s — %s", modelID, p.triedSnapshot())
		p.mu.Lock()
		p.status = "failed"
		p.lastErr = err.Error()
		p.mu.Unlock()
		return err
	}
	return nil
}

// startChain walks the pending fallback chain, launching the first engine
// whose launch plan resolves; engines that are not usable (not installed,
// no launcher) are skipped and logged. The launched attempt carries the
// rest of the chain with it: when it gives up, run() hands the load to the
// next kind. False when nothing could start.
func (p *ProcessManager) startChain() bool {
	for {
		p.mu.Lock()
		if len(p.chain) == 0 || p.loadID == "" {
			p.mu.Unlock()
			return false
		}
		kind := p.chain[0]
		p.chain = p.chain[1:]
		modelID, modelPath, modelFormat, ovr, gl, port, seq := p.loadID, p.pendPath, p.pendFormat, p.pendOvr, p.pendGL, p.pendPort, p.stopSeq
		p.mu.Unlock()
		bin := p.engineBinPathFor(kind, ovr)
		plan, err := launchEngine(kind, bin, modelID, modelPath, modelFormat, ovr, gl, port, true)
		if err != nil {
			p.logf("skipping %s: %v", kind, err)
			p.mu.Lock()
			p.tried = append(p.tried, string(kind)+": "+err.Error())
			p.mu.Unlock()
			continue
		}
		for _, w := range plan.Warnings {
			p.logf("warning: %s", w)
		}
		if kind == EngineSplash && gl[aneCalibrateOnceKey] == "1" {
			// Consumed by this launch: clear the persisted
			// one-shot (gl itself keeps it for buildServeArgs).
			cleared := make(map[string]string, len(gl))
			for k, v := range gl {
				cleared[k] = v
			}
			delete(cleared, aneCalibrateOnceKey)
			if err := p.st.SetLaunchOptions(cleared); err != nil {
				p.logf("clear ANE calibrate once: %v", err)
			}
		}
		p.launchPlan(kind, plan, modelID, modelPath, port, seq)
		return true
	}
}

// launchPlan installs a resolved launch plan as the running attempt: state
// resets, a fresh dead channel and the supervision goroutine. seq is the
// stop() generation the decision was made under — a stop in between
// discards the launch. mlx-serve attempts also start the load-by-path
// sequence: the headless server loads the model via /v1/load-model.
func (p *ProcessManager) launchPlan(kind EngineKind, plan EngineLaunch, modelID, modelPath string, port int, seq int) {
	p.mu.Lock()
	if p.loadID != modelID || p.stopSeq != seq {
		p.mu.Unlock()
		return
	}
	p.curKind = kind
	p.engineID = ""
	p.status = "starting"
	p.lastErr = ""
	p.stage, p.warmN, p.warmM = "starting", 0, 0
	deadCh := make(chan struct{})
	p.deadCh = deadCh
	ctx, cancel := context.WithCancel(context.Background())
	p.cmd, p.cancel, p.quit = nil, cancel, make(chan struct{})
	quit := p.quit
	// the warmup-stall watch belongs to this attempt: the generation ties
	// it to the state it reads, and a superseded watch stands down on its own
	p.warmGen++
	p.warmStall = &warmStallState{
		gen:      p.warmGen,
		modelID:  modelID,
		lastStep: 0,
		lastMove: time.Now(),
		done:     make(chan struct{}),
	}
	watch := p.warmStall
	p.mu.Unlock()

	go p.watchWarmStall(watch, quit)

	if p.st != nil {
		_ = p.st.SetSetting("engine_model", modelID)
		_ = p.st.SetSetting("engine_kind", string(kind))
		// the session library reads slot state files from the running
		// model's slot-save directory
		if kind == EngineLlamaCpp {
			_ = p.st.SetSetting("slot_save_dir", filepath.Join(store.DataDir(), "slots", modelCacheDirName(modelID)))
		}
	}

	go p.run(plan.Bin, plan.Args, plan.Env, deadCh, ctx, quit)
	if kind == EngineMLXServe {
		go p.loadMLXModel(ctx, quit, modelID, modelPath, port, seq)
	}
}

// watchWarmStall guards one attempt's warmup: while it has not reached
// ready, it checks every 10 s whether the warmup step counter (warmN of
// warmM, fed from the engine's "Warming up · N of M steps" lines) has
// moved. A step that has not moved for warmStallWindow — the memory
// governor denying reservations while the host has no headroom — kills the
// attempt and retries the same load, up to maxWarmStallRetries times; past
// that the load is left to fail for real (the user's unload → load stays
// the manual remedy). The watch stands down on quit, on a superseded
// generation, and once the attempt is ready.
func (p *ProcessManager) watchWarmStall(w *warmStallState, quit chan struct{}) {
	t := time.NewTicker(warmStallTick)
	defer t.Stop()
	for {
		select {
		case <-quit:
			return
		case <-w.done:
			return
		case <-t.C:
		}
		p.mu.Lock()
		if p.warmStall != w || p.warmGen != w.gen {
			p.mu.Unlock()
			return // superseded by a newer load or a retry
		}
		status := p.status
		warmN, warmM := p.warmN, p.warmM
		p.mu.Unlock()
		if status == "stopped" || status == "ready" {
			return // the attempt ended (or the app is quitting)
		}
		// only a warmup the engine itself announced can stall: without its
		// "Warming up · N of M steps" lines (warmM 0) the watch has nothing
		// to watch — a slow start, a cold shader compile, or a slow weight
		// load are the engine's own business, not a stall to retry
		if warmM == 0 {
			w.lastStep, w.lastMove = warmN, time.Now()
			continue
		}
		// the counter moves: re-arm the window
		if warmN != w.lastStep {
			w.lastStep = warmN
			w.lastMove = time.Now()
			continue
		}
		// a step that has not moved: the window runs from the last move
		if time.Since(w.lastMove) < warmStallWindow {
			continue
		}
		// stalled. Retire this watch (the retry bumps the generation and
		// starts a fresh one), then retry — same model, same settings.
		// w.kill tells run() the engine's death is deliberate: its own
		// restart loop must not race the retry's launch. The retry count
		// lives on the manager (p.stallRetries): a fresh watch per attempt
		// would otherwise reset it and retry forever.
		p.mu.Lock()
		p.stallRetries++
		n := p.stallRetries
		w.kill = true
		p.warmStall = nil
		close(w.done)
		p.mu.Unlock()
		if n > maxWarmStallRetries {
			p.logf("warmup stalled at %d of %d steps %d times — giving up on the load", warmN, warmM, n-1)
			return
		}
		p.logf("warmup stalled at %d of %d steps — retrying the load (%d/%d)", warmN, warmM, n, maxWarmStallRetries)
		p.retryAfterWarmStall(w.modelID)
		return
	}
}

// retryAfterWarmStall relaunches the pending load after a warmup stall:
// stop() reaps the stalled engine (freeing the memory the governor was
// denying), then the load re-runs from the top — load() rebuilds the engine
// chain (startChain consumes it, so a bare startChain would find it empty)
// and re-reads the model's overrides, so the retry changes nothing the user
// set: same model, same context, same draft.
func (p *ProcessManager) retryAfterWarmStall(modelID string) {
	p.opMu.Lock()
	defer p.opMu.Unlock()
	p.mu.Lock()
	if p.loadID != modelID {
		p.mu.Unlock()
		return // unloaded meanwhile
	}
	p.mu.Unlock()
	time.Sleep(warmStallRetryDelay) // let the stalled engine's port and memory settle
	p.stop()
	// loadLocked, not load: opMu is already held here (Go mutexes are not
	// reentrant), and load() would take it again and deadlock. retry=true
	// keeps the stall-retry counter across attempts.
	if err := p.loadLocked(modelID, nil, true); err != nil {
		p.logf("retry after warmup stall failed — %v", err)
	}
}

// loadMLXModel runs the mlx-serve load sequence for the attempt: wait for
// the server to listen, then load the model by path via /v1/load-model
// (verified against the live engine: the POST blocks until the weights are
// resident, and the engine-side model id is the path's basename). Success
// records the engine id and flips the attempt ready; failure stops the
// server and hands the load to the next engine in the chain.
func (p *ProcessManager) loadMLXModel(ctx context.Context, quit chan struct{}, modelID, modelPath string, port int, seq int) {
	// wait for the server to listen (mlx-serve binds quickly; 30 s is ample)
	waitCtx, waitCancel := context.WithTimeout(ctx, 30*time.Second)
	defer waitCancel()
	for {
		select {
		case <-ctx.Done():
			return
		case <-quit:
			return
		default:
		}
		hctx, hcancel := context.WithTimeout(waitCtx, 2*time.Second)
		err := p.svc.client.Health(hctx)
		hcancel()
		if err == nil {
			break
		}
		if waitCtx.Err() != nil {
			if ctx.Err() == nil {
				p.logf("mlx-serve did not start listening: %v", waitCtx.Err())
				p.loadFailed(modelID, "the server never started listening")
			}
			return
		}
		time.Sleep(300 * time.Millisecond)
	}

	// the load itself: big MLX/GGUF models take minutes — 15 min budget
	loadCtx, loadCancel := context.WithTimeout(ctx, 15*time.Minute)
	defer loadCancel()
	if err := p.svc.client.LoadModelByPath(loadCtx, modelPath); err != nil {
		if ctx.Err() != nil {
			return // stopped/unloaded while loading — not an engine failure
		}
		p.logf("mlx-serve failed to load %s: %v", modelPath, err)
		p.loadFailed(modelID, err.Error())
		return
	}
	engineID := filepath.Base(modelPath)
	// the engine names the loaded model its own way — a HF hub snapshot
	// loads by path but registers under its repo id ("unsloth/gpt-oss-20b-GGUF",
	// NOT the snapshot hash a basename guess yields) — ask /v1/models for
	// the served entry instead of guessing
	mctx, mcancel := context.WithTimeout(ctx, 10*time.Second)
	defer mcancel()
	if models, err := p.svc.client.Models(mctx); err == nil {
		for _, mi := range models {
			if mi.Served && mi.ID != "" {
				engineID = mi.ID
				break
			}
		}
	}
	p.mu.Lock()
	if p.loadID != modelID || p.stopSeq != seq {
		p.mu.Unlock()
		return
	}
	p.engineID = engineID
	if p.residents == nil {
		p.residents = map[string]int64{}
	}
	p.residents[modelID] = time.Now().UnixMilli()
	p.mu.Unlock()
	p.setStage("ready", 6, 6)
	p.logf("mlx-serve loaded %s — serving as %q", modelPath, engineID)
	p.SetReady()
}

// loadFailed marks the attempt failed and hands the load to the next engine
// in the fallback chain (the running server is dead weight — stop it first).
// detail is the real error text: it lands in lastErr (the UI's error modal
// reads it) and in the tried notes (the exhausted summary carries it). The
// failed status is restored right after the stop so the UI's watcher —
// polling every 500 ms — cannot miss the failure in the stopped window.
func (p *ProcessManager) loadFailed(modelID string, detail string) {
	p.mu.Lock()
	p.status = "failed"
	p.tried = append(p.tried, "mlx-serve: load failed — "+detail)
	p.mu.Unlock()
	p.logf("mlx-serve load failed: %s", detail)
	p.stop() // bumps stopSeq — the next launch reads its own generation
	p.mu.Lock()
	if p.loadID == modelID {
		p.status = "failed" // stay visibly failed through the handoff window
		p.lastErr = "mlx-serve load failed: " + detail
	}
	p.mu.Unlock()
	time.Sleep(500 * time.Millisecond)
	if !p.startChain() {
		p.mu.Lock()
		if p.loadID == modelID {
			p.status = "failed"
			p.lastErr = p.failureMessageLocked(modelID)
		}
		p.mu.Unlock()
		p.logf("all engines failed for %s — %s", modelID, p.triedSnapshot())
	}
}

// engineBinPath is the executable the given kind runs: the splash runtime
// for EngineSplash; for EngineMLXServe the configured path when it points
// at an mlx-serve binary, else the managed install (so a load can fall back
// to mlx-serve even while splash_path still points at the splash runtime).
func (p *ProcessManager) engineBinPath(kind EngineKind) string {
	if bp := p.BinaryPath(); bp != "" {
		switch kind {
		case EngineMLXServe:
			if strings.Contains(filepath.Base(bp), "mlx-serve") {
				return bp
			}
			return mlxServeBin()
		case EngineLlamaCpp:
			if strings.Contains(filepath.Base(bp), "llama-server") {
				return bp
			}
			return llamaCppBin()
		}
	}
	switch kind {
	case EngineMLXServe:
		return mlxServeBin()
	case EngineLlamaCpp:
		return llamaCppBin()
	}
	return p.BinaryPath()
}

// engineBinPathFor resolves a llama.cpp runner override before the normal
// managed llama-server path. Other engine kinds keep their existing resolution.
func (p *ProcessManager) engineBinPathFor(kind EngineKind, ovr map[string]any) string {
	if kind != EngineLlamaCpp {
		return p.engineBinPath(kind)
	}
	runnerID := ""
	if ovr != nil {
		runnerID = stringDefault(ovr[store.OverrideLlamaRunner], "")
	}
	p.mu.Lock()
	st := p.st
	p.mu.Unlock()
	if runnerID == "" && st != nil {
		runnerID = st.LlamaRunner()
	}
	if st != nil && runnerID != "" {
		if strings.HasPrefix(runnerID, "official:") {
			version := strings.TrimPrefix(runnerID, "official:")
			bin := filepath.Join(llamaCppEnginesRoot(), version, "llama-server")
			if fi, err := os.Stat(bin); err == nil && !fi.IsDir() {
				return bin
			}
		} else if bin := customLlamaRunnerBin(st, runnerID); bin != "" {
			return bin
		}
		// the pinned runner is gone: the load uses the default installed build
		p.logf("llama.cpp runner %q is not installed — using the default llama.cpp", runnerID)
	}
	return p.engineBinPath(kind)
}

// fallbackAfterFailure runs from the supervising run() when it gives up on
// an engine (2 failed starts): hand the load to the next kind in the chain,
// or record the final failure when nothing is left.
func (p *ProcessManager) fallbackAfterFailure() {
	p.mu.Lock()
	modelID, cur, seq := p.loadID, p.curKind, p.stopSeq
	remaining := len(p.chain)
	p.mu.Unlock()
	if modelID == "" {
		return // unloaded meanwhile
	}
	if remaining == 0 {
		p.mu.Lock()
		p.tried = append(p.tried, string(cur)+": failed to stay up")
		p.status = "failed"
		p.lastErr = p.failureMessageLocked(modelID)
		p.mu.Unlock()
		p.logf("no other engine to fall back to — %s exhausted", cur)
		return
	}
	p.mu.Lock()
	p.tried = append(p.tried, string(cur)+": failed to stay up")
	p.mu.Unlock()
	p.logf("%s failed to stay up — falling back to the next engine", cur)
	go func() {
		time.Sleep(500 * time.Millisecond) // let the dead engine's port settle
		p.mu.Lock()
		same := p.loadID == modelID && p.stopSeq == seq
		p.mu.Unlock()
		if !same {
			return // superseded by a newer load/unload
		}
		if !p.startChain() {
			p.mu.Lock()
			p.status = "failed"
			p.lastErr = p.failureMessageLocked(modelID)
			p.mu.Unlock()
			p.logf("all engines failed for %s — %s", modelID, p.triedSnapshot())
		}
	}()
}

// triedSnapshot copies the per-engine failure notes under the lock.
func (p *ProcessManager) triedSnapshot() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.tried, "; ")
}

// failureMessageLocked renders the terminal load failure for lastErr: the
// all-engines summary plus the last engine output lines (run() keeps them
// in lastErr until this point), so the UI's load-error modal shows what
// the engine actually said instead of only the generic summary. mu held.
func (p *ProcessManager) failureMessageLocked(modelID string) string {
	msg := "all engines failed for " + modelID + " — " + strings.Join(p.tried, "; ")
	prev := strings.TrimSpace(p.lastErr)
	if prev == "" || strings.HasPrefix(prev, "all engines failed") {
		return msg
	}
	if tail := lastLines(prev, 8); tail != "" {
		return msg + "\n\n" + tail
	}
	return msg
}

// lastLines returns the last n non-empty lines of out, skipping shell
// command echoes ("$ ...").
func lastLines(out string, n int) string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "$ ") {
			continue
		}
		lines = append(lines, l)
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// UnloadModel stops the server, trying the soft path first
// (POST /v1/memory/release frees weights while idle; 409 if busy — but a
// full model switch needs the process gone either way).
func (p *ProcessManager) UnloadModel() error {
	p.opMu.Lock()
	defer p.opMu.Unlock()

	p.mu.Lock()
	p.loadID = ""
	p.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = p.svc.client.Release(ctx) // soft unload if a server is up

	p.stop()
	return nil
}

// stop kills the current process group — the launcher AND the engine child
// it spawned (killing only the launcher orphaned the engine, which kept
// holding the port and the next load silently got a different one).
// run()'s cmd.Wait reaps the launcher; stop itself never waits on I/O.
func (p *ProcessManager) stop() {
	p.mu.Lock()
	cmd, cancel, quit := p.cmd, p.cancel, p.quit
	// quit is nil-ed once closed: stop() runs on every load/unload/quit and
	// closing the same channel twice panics
	p.cmd, p.cancel, p.quit = nil, nil, nil
	p.status = "stopped"
	p.lastErr = ""
	p.stage = "starting"
	p.warmN, p.warmM = 0, 0
	p.residents = map[string]int64{}
	p.stopSeq++ // invalidates any in-flight fallback handoff
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if quit != nil {
		close(quit)
	}
	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	// the persisted PID kills a process run() has not exposed in p.cmd yet
	// (mid-start) and is the last resort when the in-memory cmd is gone;
	// the setting is cleared either way so the next start sees no orphan
	if p.st != nil {
		if pidStr, _ := p.st.GetSetting("engine_pid"); pidStr != "" {
			if pid, err := strconv.Atoi(pidStr); err == nil {
				_ = syscall.Kill(-pid, syscall.SIGKILL)
			}
		}
		p.clearRunningMetadata()
	}
}

func (p *ProcessManager) clearRunningMetadata() {
	if p.st == nil {
		return
	}
	_ = p.st.SetSetting("engine_pid", "")
	_ = p.st.SetSetting("engine_model", "")
	_ = p.st.SetSetting("engine_kind", "")
}

// killOrphanEngine reclaims an engine that outlived a previous session of
// this app (a crash or a forced kill skips the quit handlers) — called at
// startup, before the next load would find the engine's port taken.
func (p *ProcessManager) killOrphanEngine() {
	if p.st == nil {
		return
	}
	pidStr, _ := p.st.GetSetting("engine_pid")
	if pidStr == "" {
		return
	}
	pid, err := strconv.Atoi(pidStr)
	if err != nil || !isSplashProcess(pid) {
		// gone, or a recycled PID belonging to another program:
		// drop the stale reference without killing anything
		_ = p.st.SetSetting("engine_pid", "")
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	_ = p.st.SetSetting("engine_pid", "")
	log.Printf("killed engine left by a previous session (pid %s)", pidStr)
	p.logf("killed engine left by a previous session (pid %s)", pidStr)
}

// isSplashProcess reports whether pid is a splash launcher or engine — the
// guard against SIGKILLing an unrelated program that recycled the PID.
func isSplashProcess(pid int) bool {
	out, err := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return false // no such process
	}
	cmd := strings.ToLower(string(out))
	return strings.Contains(cmd, "splash") ||
		strings.Contains(cmd, "launcher.py") ||
		strings.Contains(cmd, "mlx-serve") ||
		strings.Contains(cmd, "llama-server") ||
		strings.Contains(cmd, "llama-cpp")
}

// RecoverRunningEngine reconnects the process manager to an engine that
// outlived the app window/session. It never kills a live engine. A dead,
// recycled, or unusable PID/reference is cleared.
func (p *ProcessManager) RecoverRunningEngine() {
	if p.st == nil {
		return
	}
	pidStr, _ := p.st.GetSetting("engine_pid")
	modelID, _ := p.st.GetSetting("engine_model")
	kindStr, _ := p.st.GetSetting("engine_kind")
	if pidStr == "" || modelID == "" || kindStr == "" {
		return
	}
	pid, err := strconv.Atoi(pidStr)
	if err != nil || pid <= 0 || !isSplashProcess(pid) {
		p.clearRunningMetadata()
		return
	}

	kind := EngineKindFrom(kindStr)
	p.mu.Lock()
	p.loadID = modelID
	p.curKind = kind
	p.status = "starting"
	p.stage = "starting"
	p.lastErr = ""
	p.mu.Unlock()
	p.logf("recovering running engine pid %d for %s", pid, modelID)

	go p.recoverRunningEngine(pid, modelID, kind)
}

func (p *ProcessManager) recoverRunningEngine(pid int, modelID string, kind EngineKind) {
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err != nil {
			p.clearRunningMetadata()
			p.mu.Lock()
			p.loadID, p.status, p.stage = "", "stopped", "starting"
			p.mu.Unlock()
			return
		}
		hctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := p.svc.client.Health(hctx)
		cancel()
		if err == nil {
			if kind == EngineMLXServe {
				mctx, mcancel := context.WithTimeout(context.Background(), 10*time.Second)
				models, mctxErr := p.svc.client.Models(mctx)
				mcancel()
				served := false
				if mctxErr == nil {
					p.mu.Lock()
					if p.residents == nil {
						p.residents = map[string]int64{}
					}
					for _, m := range models {
						if m.Served {
							served = true
							p.residents[m.ID] = time.Now().UnixMilli()
						}
					}
					p.mu.Unlock()
				}
				if !served {
					var modelPath string
					if ms, err := p.st.Models(); err == nil {
						for _, m := range ms {
							if m.ID == modelID {
								modelPath = m.Path
								break
							}
						}
					}
					if modelPath != "" {
						loadCtx, loadCancel := context.WithTimeout(context.Background(), 15*time.Minute)
						err = p.svc.client.LoadModelByPath(loadCtx, modelPath)
						loadCancel()
						if err != nil {
							p.mu.Lock()
							p.status = "failed"
							p.stage = "starting"
							p.lastErr = "mlx-serve recovery load failed: " + err.Error()
							p.mu.Unlock()
							p.logf("mlx-serve recovery load failed: %v", err)
							return
						}
					}
				}
			}
			p.mu.Lock()
			p.status = "ready"
			p.stage = "ready"
			p.lastErr = ""
			p.mu.Unlock()
			p.logf("restored running engine pid %d for %s", pid, modelID)
			return
		}
		time.Sleep(500 * time.Millisecond)
	}

	p.mu.Lock()
	p.status = "failed"
	p.stage = "starting"
	p.lastErr = "running engine did not become reachable"
	p.mu.Unlock()
	p.logf("running engine pid %d did not become reachable", pid)
}

// run starts the engine (`splash serve --model <dir>` for the Splash kind,
// `mlx-serve serve …` for the native one) and supervises it: backoff
// restarts (1 s, 2 s, 4 s…), give up after 2 consecutive failures — and at
// the give-up the load falls back to the next engine in the chain, the final
// failure only when nothing is left. env carries the engine's extra
// requirements (DYLD_LIBRARY_PATH for the native mlx-serve binary). deadCh
// is this attempt's own channel: closed on reap, never touching a
// successor's state.
func (p *ProcessManager) run(bin string, args []string, env []string, deadCh chan struct{}, ctx context.Context, quit chan struct{}) {
	// the warmup-stall watch of the attempt this run belongs to: when the
	// watch kills the engine (its step stalled), run() must not restart it —
	// the watch's retry relaunches the whole attempt instead, and a restart
	// from here would race that launch for the port and the memory
	var stall *warmStallState
	p.mu.Lock()
	if p.warmStall != nil {
		stall = p.warmStall
	}
	p.mu.Unlock()
	stalled := func() bool {
		if stall == nil {
			return false
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		return stall.kill && p.warmGen == stall.gen
	}
	pid := 0
	defer func() {
		if pid != 0 && p.st != nil {
			// only clear if still ours — a restart has already written a
			// newer PID by the time this deferred run exits
			if saved, _ := p.st.GetSetting("engine_pid"); saved == strconv.Itoa(pid) {
				_ = p.st.SetSetting("engine_pid", "")
				_ = p.st.SetSetting("engine_model", "")
				_ = p.st.SetSetting("engine_kind", "")
			}
			p.mu.Lock()
			p.residents = map[string]int64{}
			p.mu.Unlock()
		}
		if deadCh != nil {
			close(deadCh)
		}
	}()
	backoff := time.Second
	failures := 0
	for {
		if err := ctx.Err(); err != nil {
			return
		}
		select {
		case <-quit:
			p.mu.Lock()
			p.status = "stopped"
			p.mu.Unlock()
			return
		default:
		}

		cmd := exec.CommandContext(ctx, bin, args...)
		// own process group, so stop() can kill launcher + engine child
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Env = append(os.Environ(), env...)
		// ensure the cache dir exists (the engine may expect it)
		for i, a := range args {
			if a == "--cache-dir" && i+1 < len(args) {
				_ = os.MkdirAll(args[i+1], 0o755)
			}
		}
		// downloads (model + family draft) land in the app's data dir,
		// not ~/.cache/huggingface — the app keeps everything under
		// ~/splashmanager. An HF_HUB_CACHE already in the environment wins.
		if os.Getenv("HF_HUB_CACHE") == "" {
			hf := filepath.Join(store.DataDir(), "hf-cache")
			_ = os.MkdirAll(hf, 0o755)
			cmd.Env = append(os.Environ(), "HF_HUB_CACHE="+hf)
		}
		// the engine's stdout/stderr streams line-by-line into the log
		// sink, and a small tail ring keeps the last failure's output for
		// the UI error modal (the buffer is never reset under a reader).
		tail := newTailBuf(2000)
		pr, pw := io.Pipe()
		cmd.Stdout = io.MultiWriter(pw, tail)
		cmd.Stderr = io.MultiWriter(pw, tail)
		done := make(chan struct{})
		go p.streamLogs(pr, quit, done)
		p.mu.Lock()
		p.cmd = cmd
		p.status = "starting"
		p.mu.Unlock()

		// the exact argv a failed load ran with (draft, context, … flags)
		p.logf("$ %s %s", bin, strings.Join(args, " "))
		startErr := cmd.Start()
		if startErr == nil && p.st != nil {
			// the PID (= the process-group id, Setpgid) lets the app's exit
			// — and the next start, after a crash or forced kill — find and
			// kill the engine even when no in-memory cmd remains
			pid = cmd.Process.Pid
			_ = p.st.SetSetting("engine_pid", strconv.Itoa(pid))
		}
		if startErr != nil {
			log.Println("splash start:", startErr)
			p.logf("failed to start splash: %v", startErr)
			p.mu.Lock()
			p.status = "failed"
			p.lastErr = startErr.Error()
			p.mu.Unlock()
			failures++
			if failures >= 2 {
				p.fallbackAfterFailure()
				return
			}
			select {
			case <-quit:
				return
			case <-time.After(backoff):
			}
			backoff *= 2
			continue
		}
		err := cmd.Wait()
		_ = pw.Close() // ends the streaming scanner
		<-done
		if ctx.Err() != nil {
			return // intentional stop
		}
		if stalled() {
			// the warmup-stall watch killed this engine on purpose: the
			// retry relaunches the attempt — do not record a failure, do
			// not fall back, do not restart from here
			return
		}
		out := tail.String()
		if err != nil {
			log.Println("splash exited:", err)
			p.logf("splash exited: %v", err)
		}
		p.mu.Lock()
		// a crash after a successful load starts a new consecutive-failure
		// cycle — the counter is for back-to-back launch failures
		if p.status == "ready" {
			failures = 0
		}
		p.status = "failed"
		p.lastErr = out
		p.mu.Unlock()
		failures++
		if failures >= 2 {
			p.fallbackAfterFailure()
			return
		}
		select {
		case <-quit:
			return
		case <-time.After(backoff):
		}
		backoff *= 2
	}
}

// logf pushes a formatted app-side line to the log sink (no-op without one).
func (p *ProcessManager) logf(format string, a ...any) {
	if p.logSink != nil {
		p.logSink(fmt.Sprintf(format, a...))
	}
}

// streamLogs feeds the engine's output to the log sink one line at a time
// (no mid-line splits, no duplicates) until the pipe closes or the process
// is stopped, then closes done.
func (p *ProcessManager) streamLogs(r io.Reader, quit chan struct{}, done chan struct{}) {
	defer close(done)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		select {
		case <-quit:
			return
		default:
		}
		line := sc.Text()
		p.noteProgress(line)
		// llama.cpp per-request timings only exist in the log — parse
		// them off the stream (no-op for the other kinds)
		p.mu.Lock()
		isLlama := p.curKind == EngineLlamaCpp
		p.mu.Unlock()
		if isLlama {
			p.noteLlamaLine(line)
		}
		if p.logSink != nil {
			p.logSink(line)
		}
	}
}

// tailBuf keeps the last n bytes written (mutex-guarded; the reader never
// races a reset).
type tailBuf struct {
	mu   sync.Mutex
	max  int
	buf  []byte
	full bool
}

func newTailBuf(max int) *tailBuf { return &tailBuf{max: max} }

func (t *tailBuf) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	for len(t.buf) > t.max {
		cut := len(t.buf) - t.max
		if i := bytes.IndexByte(t.buf[:cut+1], '\n'); i >= 0 && i < cut {
			cut = i + 1 // keep whole lines
		} else {
			cut = len(t.buf) - t.max
		}
		t.buf = t.buf[cut:]
	}
	return len(b), nil
}

func (t *tailBuf) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// enginePort returns the port to serve on: the Splash URL's port when it is
// free on its host, else the next free one up to 49 ports higher. A switch
// repoints the app's connection (poller and relay) and persists splash_base,
// so the UI, the relay and the running server agree on the port.
func (p *ProcessManager) enginePort() (int, error) {
	p.svc.mu.RLock()
	base := p.svc.client.base
	p.svc.mu.RUnlock()
	port, host := 8000, "127.0.0.1"
	if parsed, err := url.Parse(base); err == nil {
		if h := parsed.Hostname(); h != "" {
			host = h
		}
		if parsed.Port() != "" {
			if n, err := strconv.Atoi(parsed.Port()); err == nil {
				port = n
			}
		}
	}
	if portFree(host, port) {
		return port, nil
	}
	for n := port + 1; n < port+50; n++ {
		if portFree(host, n) {
			scheme := "http"
			if parsed, err := url.Parse(base); err == nil && parsed.Scheme != "" {
				scheme = parsed.Scheme
			}
			p.svc.SetBase(scheme + "://" + net.JoinHostPort(host, strconv.Itoa(n)))
			_ = p.st.SetSetting("splash_base", scheme+"://"+net.JoinHostPort(host, strconv.Itoa(n)))
			p.logf("port %d in use — using %d", port, n)
			return n, nil
		}
	}
	return 0, fmt.Errorf("port %d and the next 49 are all in use", port)
}

// portFree probes whether the port can be bound. shortcut: a process that
// grabs it between the probe and the engine's bind fails loudly in the log.
func portFree(host string, port int) bool {
	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

// serveFlags maps a launch_options / override key to its `splash serve`
// flag (docs/server.md server options). Keys absent here are not passed —
// an unknown option makes the launcher refuse the start.
var serveFlags = map[string]string{
	"max_memory":              "--max-memory",
	"max_cache_disk":          "--max-cache-disk",
	"max_cache_disk_writes":   "--max-cache-disk-writes",
	"cache_dir":               "--cache-dir",
	"persistent_cache":        "--persistent-cache",
	"idle_release":            "--idle-release",
	"relaunch_context":        "", // serve-native-only; serve refuses it
	"ane":                     "", // special: "off" → --disable-ane
	"idle_sleep":              "", // special: "allow" → --allow-idle-sleep
	"kv_format":               "--kv-format",
	"state_format":            "--state-format",
	"cached_states":           "--cached-states",
	"ple_memory":              "--ple-memory",
	"expert_memory":           "--expert-memory",
	"sparse_kv_memory":        "--sparse-kv-memory",
	"verify_rows":             "--verify-rows",
	"prefill_mode":            "--prefill-mode",
	"prefill_bound_ms":        "--prefill-bound-ms",
	"prefill_bound_scope":     "--prefill-bound-scope",
	"contended_prefill_rows":  "--contended-prefill-rows",
	"decode_share":            "--decode-share",
	"max_image_patches":       "--max-image-pixels",
	"max_concurrent_requests": "--max-concurrent-requests",
	"activations":             "--activations",
	"ane_ffn_share":           "--ane-ffn-share",
	"ane_ffn_minimum_rows":    "--ane-ffn-minimum-rows",
	"kv_window_trim":          "--kv-window-trim",
}

var (
	probeMu    sync.Mutex
	probeCache = map[string]bool{}
)

// persistentCacheTakesValue asks the engine's own argparse whether
// --persistent-cache takes a spelled value (older engines) or is a bare
// flag (1.7.3+), by feeding it "on" and reading the complaint. Memoized per
// launcher, so the probe runs once per engine install.
func persistentCacheTakesValue(bin string, launchArgs []string) bool {
	key := bin + " " + strings.Join(launchArgs, " ")
	probeMu.Lock()
	if v, ok := probeCache[key]; ok {
		probeMu.Unlock()
		return v
	}
	probeMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// probe/probe passes --model's format check; /nonexistent makes the run
	// fail validation before anything is loaded or bound. On a bare-flag
	// engine argparse's "unrecognized arguments: on" report wins over every
	// later validation.
	cmd := exec.CommandContext(ctx, bin, append(append([]string{}, launchArgs...),
		"serve", "--persistent-cache", "on", "--model", "probe/probe",
		"--model-dir", "/nonexistent", "--port", "1")...)
	out, _ := cmd.CombinedOutput()
	takes := strings.TrimSpace(string(out)) != "" && !strings.Contains(string(out), "unrecognized arguments")
	probeMu.Lock()
	probeCache[key] = takes
	probeMu.Unlock()
	return takes
}

// buildServeArgs renders the `splash serve` argv for a model: source options
// first (launcher prepares target/ + draft/), then general and per-model
// flags in the serve options' vocabulary. modelID becomes the API model name
// as local/<id>.
// modelCacheDirName flattens a model id into a single cache subfolder name
// ("unsloth/Qwen4…" → "unsloth__Qwen4…"); any character outside
// [A-Za-z0-9._-] becomes "_".
func modelCacheDirName(modelID string) string {
	var b strings.Builder
	for _, r := range modelID {
		switch {
		case r == '/':
			b.WriteString("__")
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "model"
	}
	return b.String()
}

func buildServeArgs(modelID, modelPath string, overrideFlags map[string]any, launchOpts map[string]string, port int, persistentTakesValue bool) []string {
	args := []string{
		"serve",
		"--model", "local/" + modelID,
		"--model-dir", modelPath,
		"--port", strconv.Itoa(port),
	}
	// offline unless the user allows downloads (first launch then fetches the
	// model and its family's DFlash2 draft from the Hub)
	if launchOpts["allow_downloads"] != "on" {
		args = append(args, "--offline")
	}

	// merged options: general launch options overridden by per-model values.
	get := func(k string) string {
		if v := stringDefault(overrideFlags[k], ""); v != "" {
			return v
		}
		return launchOpts[k]
	}

	// special mappings
	if get("idle_sleep") == "allow" {
		args = append(args, "--allow-idle-sleep")
	}
	if get("ane") == "off" {
		args = append(args, "--disable-ane")
	}
	if get("recalibrate_ane") == "on" || launchOpts[aneCalibrateOnceKey] == "1" {
		args = append(args, "--recalibrate-ane")
	}
	// per-model draft: a local DFlash2 draft directory (empty = the family's
	// released draft from the HF cache).
	// DSpark drafts are llama.cpp only: Splash does not load them
	if d := get(store.OverrideDraftPath); d != "" && pathExists(d) && draftKind(d) != "dspark" {
		args = append(args, "--draft-model", d)
	}
	// GGUF vision on Splash: the local launcher serves a GGUF target
	// text-only unless --mmproj names its vision projector file (a
	// mmproj-*.gguf beside the weights is NOT auto-detected for
	// --model-dir targets). The splash_mmproj override carries it; a
	// stale path is skipped like draft_path. --mmproj requires
	// --model-dir (always passed here) and cannot combine with
	// --language-only (the app never passes that flag).
	if mm := get(store.OverrideSplashMmproj); mm != "" && pathExists(mm) {
		args = append(args, "--mmproj", mm)
	}
	// max context: per-model only (a per-request-agnostic engine setting).
	if v := stringDefault(overrideFlags[store.OverrideMaxContext], ""); v != "" && v != "auto" {
		args = append(args, "--max-context", v)
	}

	// SSD cache: the engine has no flag to relocate its temporary cache
	// (system temp), and it refuses --cache-dir without --persistent-cache.
	// App default: persistent, under the app data dir — the only way to keep
	// the cache out of /var/folders. An explicit "off" still means no flags.
	appPersistent := get("persistent_cache")
	if appPersistent == "" {
		appPersistent = "on"
	}
	if appPersistent == "on" && get("max_cache_disk") == "0" {
		appPersistent = "off" // the engine refuses persistent without the SSD cache
	}

	// everything else by name, sorted for deterministic argv
	keys := make([]string, 0, len(serveFlags))
	for k := range serveFlags {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		flag := serveFlags[k]
		if flag == "" {
			continue
		}
		v := get(k)
		if k == "cache_dir" {
			if appPersistent != "on" {
				continue
			}
			if v == "" {
				v = filepath.Join(store.DataDir(), "cache") // next to the database
			}
			// one cache folder per model under the cache root
			v = filepath.Join(v, modelCacheDirName(modelID))
		}
		if k == "persistent_cache" && v == "" {
			v = appPersistent // app default
		}
		if v == "" {
			continue
		}
		if k == "persistent_cache" {
			if v != "on" {
				continue // only "on" needs the flag
			}
			args = append(args, flag)
			if persistentTakesValue {
				args = append(args, "on") // older engines take the spelled value
			}
			continue
		}
		args = append(args, flag, v)
	}
	return args
}

// launchCmd derives the runtime launch command from the configured path.
// Accepted: the runtime's `splash` wrapper script, its `install/launcher.py`,
// the native engine binary (`engine/splash` or `build/splash`), a runtime root
// directory, or a Splash.app bundle. The engine (Mach-O, serve-native) speaks
// only the SPLH pipe protocol and cannot serve HTTP alone — every launch goes
// through the runtime's launcher.py (it prepares target/ + draft/ and spawns
// the engine), exactly like the official Splash.app does.
func launchCmd(path string) (string, []string, error) {
	root, wrapper, err := runtimeRoot(path)
	if err != nil {
		return "", nil, err
	}
	if wrapper != "" {
		return wrapper, nil, nil // the shell wrapper resolves its own python
	}
	py, err := pythonFor(root)
	if err != nil {
		return "", nil, err
	}
	return py, []string{"-u", filepath.Join(root, "install", "launcher.py")}, nil
}

// runtimeRoot finds the runtime root for a configured path and the `splash`
// wrapper inside it when there is one.
func runtimeRoot(path string) (root, wrapper string, err error) {
	if resolved, e := filepath.EvalSymlinks(path); e == nil {
		path = resolved
	}
	fi, err := os.Stat(path)
	if err != nil {
		return "", "", err
	}
	switch {
	case fi.IsDir():
		root = path
		if strings.HasSuffix(path, ".app") {
			root = filepath.Join(path, "Contents", "Resources", "splash")
		}
	default:
		switch base := filepath.Base(path); {
		case base == "launcher.py": // <root>/install/launcher.py
			root = filepath.Dir(filepath.Dir(path))
		case !isMachO(path): // the shell wrapper at the runtime root
			root = filepath.Dir(path)
		default: // the native engine: <root>/{engine,build}/splash
			root = filepath.Dir(filepath.Dir(path))
		}
	}
	if _, err := os.Stat(filepath.Join(root, "install", "launcher.py")); err != nil {
		return "", "", fmt.Errorf("%s: no install/launcher.py under %s — point at a Splash runtime (its `splash` launcher, install/launcher.py, the engine binary, the runtime root, or Splash.app)", path, root)
	}
	w := filepath.Join(root, "splash")
	if fi, err := os.Stat(w); err == nil && fi.Mode().IsRegular() && !isMachO(w) {
		wrapper = w
	}
	return root, wrapper, nil
}

// pythonFor picks a Python for launcher.py: the checkout's venv, the runtime's
// vendored CPython, then a system 3.12–3.14 (the wrapper's own order). Each
// candidate is probed — a broken binary (e.g. one macOS kills on exec) falls
// through to the next instead of failing the launch.
func pythonFor(root string) (string, error) {
	candidates := []string{
		filepath.Join(root, ".venv", "bin", "python"),
		filepath.Join(root, "python", "bin", "python3"),
	}
	if p, err := exec.LookPath("python3.13"); err == nil {
		candidates = append(candidates, p)
	}
	if p, err := exec.LookPath("python3"); err == nil {
		candidates = append(candidates, p)
	}
	if p, err := exec.LookPath("python3.12"); err == nil {
		candidates = append(candidates, p)
	}
	if p, err := exec.LookPath("python3.14"); err == nil {
		candidates = append(candidates, p)
	}
	for _, p := range candidates {
		if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		probe := exec.Command(p, "-c", "import sys; raise SystemExit(not ((3, 12) <= sys.version_info[:2] < (3, 15)))")
		if probe.Run() == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("no working Python 3.12–3.14 to run the runtime's launcher (install Python, or use a runtime that bundles one)")
}

// isMachO reports whether the file starts with a Mach-O magic number.
func isMachO(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [4]byte
	if _, err := f.Read(magic[:]); err != nil {
		return false
	}
	// 64/32-bit, little/big endian
	switch string(magic[:]) {
	case "\xcf\xfa\xed\xfe", "\xca\xfe\xba\xbe", "\xce\xfa\xed\xfe", "\xfe\xed\xfa\xcf":
		return true
	}
	return false
}

// stringDefault renders a flag value (numbers arrive as float64 from JSON).
func stringDefault(v any, def string) string {
	if v == nil {
		return def
	}
	switch t := v.(type) {
	case string:
		if t == "" {
			return def
		}
		return t
	case float64:
		if t == 0 {
			return def
		}
		return fmt.Sprintf("%g", t)
	default:
		return fmt.Sprint(v)
	}
}

func (p *ProcessManager) modelByID(id string) (store.Model, error) {
	ms, err := p.st.Models()
	if err != nil {
		return store.Model{}, err
	}
	for _, m := range ms {
		if m.ID == id {
			return m, nil
		}
	}
	return store.Model{}, fmt.Errorf("unknown model: %s", id)
}
