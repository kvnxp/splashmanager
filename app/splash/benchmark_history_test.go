package splash

import (
	"path/filepath"
	"testing"

	"splashmanager/store"
)

// TestBenchmarkHistory: the history round-trips through the database —
// appended entries come back newest first, an entry without At gets the
// current time, and Clear wipes everything.
func TestBenchmarkHistory(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	api := NewService("http://127.0.0.1:1").API()
	api.svc.SetStore(st)

	empty, err := api.ListBenchmarkHistory()
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty history: %d %v", len(empty), err)
	}

	e1 := BenchmarkHistoryEntry{
		Label: "5k", Model: "m1", PromptTokens: 4976, GeneratedTokens: 256,
		TTFTMs: 5177, PrefillTokS: 961.2, DecodeTokS: 64.3, DecodeMs: 3965, TotalMs: 9141, At: 1000,
	}
	e2 := BenchmarkHistoryEntry{Label: "10k", Model: "m2", At: 2000}
	if err := api.AppendBenchmarkHistory(e1); err != nil {
		t.Fatal(err)
	}
	if err := api.AppendBenchmarkHistory(e2); err != nil {
		t.Fatal(err)
	}
	// an entry without At is stamped with the current time
	if err := api.AppendBenchmarkHistory(BenchmarkHistoryEntry{Label: "now"}); err != nil {
		t.Fatal(err)
	}

	got, err := api.ListBenchmarkHistory()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Label != "now" || got[1].Label != "10k" || got[2].Label != "5k" {
		t.Fatalf("history order: %+v", got)
	}
	if got[0].At <= 0 {
		t.Fatalf("At not defaulted: %+v", got[0])
	}
	if got[2].PrefillTokS != 961.2 || got[2].PromptTokens != 4976 || got[2].TotalMs != 9141 {
		t.Fatalf("fields lost: %+v", got[2])
	}

	if err := api.ClearBenchmarkHistory(); err != nil {
		t.Fatal(err)
	}
	got, err = api.ListBenchmarkHistory()
	if err != nil || len(got) != 0 {
		t.Fatalf("after clear: %d %v", len(got), err)
	}
}

// TestBenchmarkHistoryCap: the stored history is capped at the limit,
// keeping the newest entries.
func TestBenchmarkHistoryCap(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	api := NewService("http://127.0.0.1:1").API()
	api.svc.SetStore(st)

	for i := 0; i < benchmarkHistoryLimit+50; i++ {
		e := BenchmarkHistoryEntry{Label: "run", At: int64(i)}
		if err := api.AppendBenchmarkHistory(e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := api.ListBenchmarkHistory()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != benchmarkHistoryLimit {
		t.Fatalf("cap: %d entries", len(got))
	}
	if got[0].At != int64(benchmarkHistoryLimit+49) || got[benchmarkHistoryLimit-1].At != 50 {
		t.Fatalf("wrong window kept: first %d last %d", got[0].At, got[benchmarkHistoryLimit-1].At)
	}
}
