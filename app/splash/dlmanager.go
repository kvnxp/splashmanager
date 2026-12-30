package splash

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"splashmanager/store"
)

// Download manager: background model downloads from the providers
// (HuggingFace, ModelScope) with a persisted queue, per-file progress,
// HTTP Range resume from .part files, pause/resume, cancel/retry,
// disk-space preflight, and a library rescan when a job completes. One
// download runs at a time (v1); files inside a job are sequential.

// Download job states.
const (
	DLQueued      = "queued"
	DLDownloading = "downloading"
	DLPaused      = "paused"
	DLDone        = "done"
	DLFailed      = "failed"
	DLCancelled   = "cancelled"
)

// DownloadFile is one repo file within a job: Size comes from the provider
// listing, Done tracks downloaded bytes (Done == Size skips the file).
type DownloadFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Done   int64  `json:"done"`
	SHA256 string `json:"sha256,omitempty"` // LFS integrity (HF); "" = size check only
}

// DownloadJob is one repo download: a selection of files into a library
// folder, with progress and outcome.
type DownloadJob struct {
	ID         string         `json:"id"`
	Provider   string         `json:"provider"`
	Repo       string         `json:"repo"`
	DestFolder string         `json:"dest_folder"`
	Revision   string         `json:"revision"` // branch/ref; "" = the provider's default
	Files      []DownloadFile `json:"files"`
	// RemovePaths are obsolete files (removed by the new revision) the
	// user opted to delete after this download succeeds.
	RemovePaths []string  `json:"remove_paths,omitempty"`
	Status      string    `json:"status"`
	Error       string    `json:"error"`
	CreatedAt   time.Time `json:"created_at"`
	FinishedAt  time.Time `json:"finished_at"`
}

// BytesTotal/BytesDone aggregate the job's file numbers.
func (j *DownloadJob) BytesTotal() int64 {
	var n int64
	for _, f := range j.Files {
		n += f.Size
	}
	return n
}

func (j *DownloadJob) BytesDone() int64 {
	var n int64
	for _, f := range j.Files {
		n += f.Done
	}
	return n
}

// downloadDir is where a job's repo lands inside the library folder:
// <folder>/<org>/<repo> — the layout the library scan already knows.
func (j *DownloadJob) downloadDir() string {
	org, name := j.Repo, j.Repo
	if i := strings.IndexByte(j.Repo, '/'); i >= 0 {
		org, name = j.Repo[:i], j.Repo[i+1:]
	}
	return filepath.Join(j.DestFolder, org, name)
}

// downloadsStatePath is overridable for tests.
var downloadsStatePath = filepath.Join(store.DataDir(), "downloads.json")

// DownloadManager owns the queue. State persists as JSON in the data dir;
// on restart a downloading job re-enters the queue and resumes from its
// partial files.
type DownloadManager struct {
	svc *Service

	mu      sync.Mutex
	jobs    []*DownloadJob
	cur     string // id of the running job, "" when idle
	cancel  context.CancelFunc
	wake    chan struct{}
	started bool
}

// NewDownloadManager attaches the manager to the service (the store is
// read at use time — SetStore may run later).
func NewDownloadManager(svc *Service) *DownloadManager {
	return &DownloadManager{svc: svc, wake: make(chan struct{}, 1)}
}

// logf writes a downloads line to the shared log buffer (Logs view,
// "downloads" filter).
func (m *DownloadManager) logf(format string, a ...any) {
	m.svc.pushLog("downloads", fmt.Sprintf(format, a...))
}

// Start loads persisted jobs and starts the worker loop. Calling twice is
// a no-op.
func (m *DownloadManager) Start() {
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return
	}
	m.started = true
	m.loadStateLocked()
	m.save()
	m.mu.Unlock()
	go m.loop()
}

// loadStateLocked reads the persisted queue and normalizes interrupted
// downloads back into the queue (completed files skip on the resumed
// run). Caller holds m.mu.
func (m *DownloadManager) loadStateLocked() {
	if jobs := readDownloadsState(); jobs != nil {
		m.jobs = jobs
	}
	for _, j := range m.jobs {
		if j.Status == DLDownloading {
			j.Status = DLQueued
		}
	}
}

func readDownloadsState() []*DownloadJob {
	b, err := os.ReadFile(downloadsStatePath)
	if err != nil {
		return nil
	}
	var jobs []*DownloadJob
	if json.Unmarshal(b, &jobs) != nil {
		return nil
	}
	return jobs
}

// save persists the queue (called with m.mu held).
func (m *DownloadManager) save() {
	b, err := json.MarshalIndent(m.jobs, "", " ")
	if err != nil {
		return
	}
	tmp := downloadsStatePath + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, downloadsStatePath)
	}
}

func (m *DownloadManager) byID(id string) *DownloadJob {
	for _, j := range m.jobs {
		if j.ID == id {
			return j
		}
	}
	return nil
}

// loop runs queued jobs one at a time until the queue drains.
func (m *DownloadManager) loop() {
	for {
		m.mu.Lock()
		var next *DownloadJob
		for _, j := range m.jobs {
			if j.Status == DLQueued {
				next = j
				break
			}
		}
		if next == nil {
			m.cur = ""
			m.cancel = nil
			m.mu.Unlock()
			<-m.wake
			continue
		}
		next.Status = DLDownloading
		m.cur = next.ID
		ctx, cancel := context.WithCancel(context.Background())
		m.cancel = cancel
		m.save()
		m.mu.Unlock()
		m.run(next, ctx, cancel)
	}
}

// run downloads one job's files sequentially; each file retries up to 3
// times with backoff. Files already complete skip; partials resume via
// Range when the server supports it.
func (m *DownloadManager) run(j *DownloadJob, ctx context.Context, cancel context.CancelFunc) {
	defer cancel()
	t0 := time.Now()
	m.logf("downloading %s — %d files", j.Repo, len(j.Files))
	dir := j.downloadDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		m.fail(j, "create destination: "+err.Error())
		return
	}
	if err := preflightDisk(dir, j.BytesTotal()-j.BytesDone()); err != nil {
		m.fail(j, err.Error())
		return
	}
	token := m.svc.tokenFor(j.Provider)
	for i := range j.Files {
		if ctx.Err() != nil {
			break
		}
		f := &j.Files[i]
		if f.Size > 0 && f.Done >= f.Size {
			continue
		}
		// a complete file on disk from an earlier run skips traffic
		if f.Size > 0 {
			if st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f.Path))); err == nil && st.Size() == f.Size {
				m.setProgress(j, i, f.Size)
				m.logf("%s: %s already on disk (%s) — skipping", j.Repo, f.Path, humanBytes(f.Size))
				continue
			}
		}
		var lastErr error
		for attempt := 0; attempt < 3; attempt++ {
			if attempt > 0 {
				select {
				case <-ctx.Done():
				case <-time.After(time.Duration(1<<uint(attempt-1)) * time.Second):
				}
			}
			if ctx.Err() != nil {
				break
			}
			lastErr = m.downloadFile(ctx, j, i, token)
			if lastErr == nil {
				break
			}
			if ctx.Err() == nil {
				m.logf("%s: %s attempt %d failed — %v", j.Repo, f.Path, attempt+1, lastErr)
			}
			// a 4xx will not improve with retries
			if strings.Contains(lastErr.Error(), "HTTP 4") {
				break
			}
		}
		if lastErr != nil {
			if ctx.Err() != nil || m.statusOf(j.ID) == DLCancelled || m.statusOf(j.ID) == DLPaused {
				m.markTerminal(j, m.stopStatus(j.ID), "")
			} else {
				m.markTerminal(j, DLFailed, f.Path+": "+lastErr.Error())
			}
			return
		}
	}
	if ctx.Err() != nil || m.statusOf(j.ID) == DLCancelled || m.statusOf(j.ID) == DLPaused {
		m.markTerminal(j, m.stopStatus(j.ID), "")
		return
	}
	m.finish(j, DLDone, "")
	m.removeObsolete(j)
	m.logf("%s done — %s in %.1fs, rescanning %s", j.Repo, humanBytes(j.BytesDone()), time.Since(t0).Seconds(), j.DestFolder)
	if st := m.svc.st; st != nil {
		_ = m.svc.rescanFolder(st, j.DestFolder)
		m.recordDownloadedRevision(st, j)
	}
}

// removeObsolete deletes the files the user opted to drop (removed by
// the new revision) after a successful update download. Paths were
// validated at Enqueue; containment is re-checked before deleting.
func (m *DownloadManager) removeObsolete(j *DownloadJob) {
	dir := j.downloadDir()
	for _, rp := range j.RemovePaths {
		target := filepath.Join(dir, filepath.FromSlash(rp))
		if target == dir || !strings.HasPrefix(target, dir+string(filepath.Separator)) {
			continue
		}
		if err := os.Remove(target); err == nil {
			m.logf("removed obsolete %s", rp)
		}
	}
}

// recordDownloadedRevision stamps the registry row for a finished
// download with its provider and remote revision, so update checks can
// tell "current" from "stale" for plain-layout downloads (the scan
// reports neither). Best-effort: any failure just leaves the model
// flagged available by the next check.
func (m *DownloadManager) recordDownloadedRevision(st *store.Store, j *DownloadJob) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if j.Provider == "modelscope" {
		// no branch sha to stamp: the manifest digest is the revision
		entries, err := listMSFiles(ctx, j.Repo, j.Revision, m.svc.API().downloadKeys().ModelScope)
		if err != nil || len(entries) == 0 {
			return
		}
		manifest, err := json.Marshal(entries)
		if err != nil {
			return
		}
		ms, err := st.Models()
		if err != nil {
			return
		}
		dir := j.downloadDir()
		for _, mm := range ms {
			if mm.Path == dir {
				_ = st.SetModelRevisionManifest(mm.ID, j.Provider, manifestDigest(entries), string(manifest))
				return
			}
		}
		return
	}
	rev, err := remoteRevision(ctx, j.Provider, j.Repo, m.svc.API().downloadKeys().HF)
	if err != nil || rev == "" {
		return
	}
	ms, err := st.Models()
	if err != nil {
		return
	}
	dir := j.downloadDir()
	for _, mm := range ms {
		if mm.Path == dir {
			_ = st.SetModelRevisionProvider(mm.ID, j.Provider, rev)
			return
		}
	}
}

// downloadFile fetches one file with resume support. A partial .part file
// continues via Range when the server honors it; otherwise the file
// restarts. Success atomically renames the .part onto the final path.
func (m *DownloadManager) downloadFile(ctx context.Context, j *DownloadJob, idx int, token string) error {
	f := &j.Files[idx]
	rev := j.Revision
	if rev == "" {
		rev = "main"
		if j.Provider == "modelscope" {
			rev = "master"
		}
	}
	fileURL := hfFileURL + "/" + j.Repo + "/resolve/" + rev + "/" + f.Path
	if j.Provider == "modelscope" {
		fileURL = msFileURL + "/api/v1/models/" + j.Repo + "/repo?Revision=" + url.QueryEscape(rev) + "&FilePath=" + url.QueryEscape(f.Path)
	}
	target := filepath.Join(j.downloadDir(), filepath.FromSlash(f.Path))
	part := target + ".part"
	if f.Size == 0 {
		// empty file: create it and move on
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, nil, 0o644)
	}
	var done int64
	if st, err := os.Stat(part); err == nil {
		done = st.Size()
	}
	// never trust recorded bytes beyond the real partial (a crash between
	// write and rename leaves the queue ahead of the file)
	if done > f.Size {
		done = 0
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if done > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(done, 10)+"-")
	}
	resp, err := providerDownloadHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusPartialContent:
		// resume from the partial bytes
	case resp.StatusCode == http.StatusOK && done > 0:
		// range ignored: restart the file
		done = 0
	case resp.StatusCode == http.StatusOK:
		// fresh download
	default:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return fmt.Errorf("HTTP %d %s (gated or private model? accept the license on the provider and set the provider token)", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		return fmt.Errorf("HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := os.MkdirAll(filepath.Dir(part), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	if done > 0 {
		if _, err := out.Seek(done, io.SeekStart); err != nil {
			return err
		}
	} else if err := out.Truncate(0); err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	var lastSave time.Time
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return werr
			}
			done += int64(n)
			if time.Since(lastSave) > 250*time.Millisecond {
				lastSave = time.Now()
				m.setProgress(j, idx, done)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			m.setProgress(j, idx, done)
			return rerr
		}
		if ctx.Err() != nil {
			m.setProgress(j, idx, done)
			return ctx.Err()
		}
	}
	m.setProgress(j, idx, done)
	if f.Size > 0 && done != f.Size {
		return fmt.Errorf("truncated: got %d of %d bytes", done, f.Size)
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Rename(part, target); err != nil {
		return err
	}
	// integrity: LFS files carry a sha256 the provider lists — hash the
	// finished file and delete a mismatch (the retry refetches it)
	if f.SHA256 != "" {
		sum, err := fileSHA256(target)
		if err != nil {
			return err
		}
		if sum != f.SHA256 {
			_ = os.Remove(target)
			return fmt.Errorf("sha256 mismatch — corrupt download removed")
		}
	}
	return nil
}

// fileSHA256 hashes a file with crypto/sha256.
func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// setProgress records one file's byte count and persists (throttled by the
// caller's 250 ms tick).
func (m *DownloadManager) setProgress(j *DownloadJob, idx int, done int64) {
	m.mu.Lock()
	if cur := m.byID(j.ID); cur != nil && cur.Status == DLDownloading {
		cur.Files[idx].Done = done
		m.save()
	}
	m.mu.Unlock()
}

func (m *DownloadManager) fail(j *DownloadJob, msg string) {
	m.finish(j, DLFailed, msg)
}

// markTerminal records a terminal state and logs the outcome.
func (m *DownloadManager) markTerminal(j *DownloadJob, status string, errMsg string) {
	m.finish(j, status, errMsg)
	switch status {
	case DLFailed:
		m.logf("%s FAILED — %s", j.Repo, errMsg)
	case DLCancelled:
		m.logf("%s cancelled", j.Repo)
	case DLPaused:
		m.logf("%s paused", j.Repo)
	}
}

// finish records a terminal state and persists. A terminal write never
// clobbers a status the UI changed meanwhile (a retry requeue racing the
// just-cancelled run, or a job already failed) — the run's outcome only
// lands while the job is still downloading.
func (m *DownloadManager) finish(j *DownloadJob, status string, errMsg string) {
	m.mu.Lock()
	if cur := m.byID(j.ID); cur != nil && cur.Status == DLDownloading {
		cur.Status = status
		cur.Error = errMsg
		cur.FinishedAt = time.Now()
		m.save()
	}
	m.mu.Unlock()
}

// stopStatus is where a stopped run lands: paused when the user paused
// it mid-download, cancelled otherwise. finish() never clobbers the
// paused status PauseDownload already recorded; this only picks the log
// line (and the state if a queued-job cancel raced the run start).
func (m *DownloadManager) stopStatus(id string) string {
	if m.statusOf(id) == DLPaused {
		return DLPaused
	}
	return DLCancelled
}

// statusOf reads one job's current status (the run loop's view of a
// cancellation that happened mid-download).
func (m *DownloadManager) statusOf(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.byID(id)
	if j == nil {
		return ""
	}
	return j.Status
}

// Enqueue adds a job for the selected paths (empty selection = every file)
// and wakes the worker. Returns the job id.
func (m *DownloadManager) Enqueue(provider, repo, destFolder, revision string, paths, removePaths []string) (string, error) {
	cleanRemove := make([]string, 0, len(removePaths))
	for _, rp := range removePaths {
		clean := filepath.Clean(filepath.FromSlash(rp))
		if rp == "" || filepath.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("invalid remove path %q", rp)
		}
		cleanRemove = append(cleanRemove, filepath.ToSlash(clean))
	}
	files, err := listProviderFiles(provider, repo, revision, m.svc.tokenFor(provider))
	if err != nil {
		return "", err
	}
	if len(paths) > 0 {
		want := map[string]bool{}
		for _, p := range paths {
			want[p] = true
		}
		kept := files[:0]
		for _, f := range files {
			if want[f.Path] {
				kept = append(kept, f)
			}
		}
		files = kept
	}
	if len(files) == 0 {
		return "", fmt.Errorf("no files to download")
	}
	j := &DownloadJob{
		ID:          fmt.Sprintf("dl-%d", time.Now().UnixNano()),
		Provider:    provider,
		Repo:        repo,
		DestFolder:  destFolder,
		Revision:    revision,
		Files:       make([]DownloadFile, len(files)),
		RemovePaths: cleanRemove,
		Status:      DLQueued,
		CreatedAt:   time.Now(),
	}
	for i, f := range files {
		j.Files[i] = DownloadFile{Path: f.Path, Size: f.Size, SHA256: f.SHA256}
	}
	m.mu.Lock()
	m.jobs = append(m.jobs, j)
	m.save()
	m.mu.Unlock()
	m.logf("queued %s → %s (%d files, %s)", j.Repo, j.DestFolder, len(files), humanBytes(j.BytesTotal()))
	select {
	case m.wake <- struct{}{}:
	default:
	}
	return j.ID, nil
}

// Snapshot returns every job (progress included) for the UI.
func (m *DownloadManager) Snapshot() []DownloadJob {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]DownloadJob, len(m.jobs))
	for i, j := range m.jobs {
		out[i] = *j
	}
	return out
}

// CancelDownload stops a queued, running or paused job; partial files
// stay for a later retry.
func (m *DownloadManager) CancelDownload(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.byID(id)
	if j == nil {
		return fmt.Errorf("no such download")
	}
	switch j.Status {
	case DLQueued, DLDownloading, DLPaused:
		wasRunning := j.Status == DLDownloading && m.cur == id
		j.Status = DLCancelled
		j.FinishedAt = time.Now()
		m.save()
		if wasRunning && m.cancel != nil {
			m.cancel()
		}
	}
	return nil
}

// PauseDownload stops a queued or running job without cancelling it:
// partial files stay on disk and ResumeDownload requeues the job, which
// then continues from the partials via Range. Paused is not terminal
// (no FinishedAt) and survives restarts untouched.
func (m *DownloadManager) PauseDownload(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.byID(id)
	if j == nil {
		return fmt.Errorf("no such download")
	}
	switch j.Status {
	case DLQueued, DLDownloading:
		wasRunning := j.Status == DLDownloading && m.cur == id
		j.Status = DLPaused
		m.save()
		if wasRunning && m.cancel != nil {
			m.cancel()
		}
	}
	return nil
}

// ResumeDownload requeues a paused job; completed files skip and
// partials continue via Range, exactly like a retry.
func (m *DownloadManager) ResumeDownload(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.byID(id)
	if j == nil {
		return fmt.Errorf("no such download")
	}
	if j.Status != DLPaused {
		return fmt.Errorf("only paused downloads resume")
	}
	j.Status = DLQueued
	j.Error = ""
	m.save()
	select {
	case m.wake <- struct{}{}:
	default:
	}
	return nil
}

// RetryDownload requeues a failed or cancelled job (completed files skip).
func (m *DownloadManager) RetryDownload(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.byID(id)
	if j == nil {
		return fmt.Errorf("no such download")
	}
	if j.Status != DLFailed && j.Status != DLCancelled {
		return fmt.Errorf("only failed or cancelled downloads retry")
	}
	j.Status = DLQueued
	j.Error = ""
	m.save()
	select {
	case m.wake <- struct{}{}:
	default:
	}
	return nil
}

// ClearDownload removes a job from the history, deleting its .part files.
// Complete files stay (use DeleteDownload to remove the model itself).
func (m *DownloadManager) ClearDownload(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.byID(id)
	if j == nil {
		return fmt.Errorf("no such download")
	}
	if j.Status == DLDownloading {
		return fmt.Errorf("cancel the download before clearing")
	}
	if j.Status == DLQueued {
		j.Status = DLCancelled
	}
	for _, f := range j.Files {
		if f.Done > 0 && f.Done < f.Size {
			_ = os.Remove(filepath.Join(j.downloadDir(), filepath.FromSlash(f.Path)+".part"))
		}
	}
	m.removeLocked(id)
	return nil
}

// ClearCompletedDownloads removes every completed job from the history
// (the panel's Clear completed action) and returns how many were
// removed. Active, paused, failed and cancelled jobs stay; complete
// files stay on disk, like ClearDownload.
func (m *DownloadManager) ClearCompletedDownloads() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, j := range m.jobs {
		if j.Status == DLDone {
			n++
		}
	}
	if n == 0 {
		return 0
	}
	kept := make([]*DownloadJob, 0, len(m.jobs)-n)
	for _, j := range m.jobs {
		if j.Status != DLDone {
			kept = append(kept, j)
		}
	}
	m.jobs = kept
	m.save()
	return n
}

// DeleteDownload removes a job from the history and, with deleteFiles,
// also deletes the downloaded model directory.
func (m *DownloadManager) DeleteDownload(id string, deleteFiles bool) error {
	m.mu.Lock()
	j := m.byID(id)
	if j == nil {
		m.mu.Unlock()
		return fmt.Errorf("no such download")
	}
	if j.Status == DLDownloading {
		m.mu.Unlock()
		return fmt.Errorf("cancel the download before deleting")
	}
	dir := j.downloadDir()
	folder := j.DestFolder
	m.removeLocked(id)
	m.mu.Unlock()
	if deleteFiles && dir != "" && strings.HasPrefix(dir, folder+string(filepath.Separator)) {
		return os.RemoveAll(dir)
	}
	return nil
}

// removeLocked drops a job from the queue (m.mu held).
func (m *DownloadManager) removeLocked(id string) {
	for i, cur := range m.jobs {
		if cur.ID == id {
			m.jobs = append(m.jobs[:i], m.jobs[i+1:]...)
			break
		}
	}
	m.save()
}

// preflightDisk fails early when the destination volume cannot hold the
// remaining bytes (10 % headroom for metadata and staging).
func preflightDisk(dir string, needed int64) error {
	if needed <= 0 {
		return nil
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return nil // unknown volume: let the download surface real errors
	}
	free := int64(st.Bavail) * int64(st.Bsize)
	if free < needed+needed/10 {
		return fmt.Errorf("not enough disk space: need %s, free %s", humanBytes(needed), humanBytes(free))
	}
	return nil
}

// humanBytes renders a byte count for error messages (1.4 GB).
func humanBytes(n int64) string {
	const gb = 1 << 30
	const mb = 1 << 20
	switch {
	case n >= gb:
		return fmt.Sprintf("%.1f GB", float64(n)/gb)
	case n >= mb:
		return fmt.Sprintf("%.0f MB", float64(n)/mb)
	default:
		return fmt.Sprintf("%d B", n)
	}
}
