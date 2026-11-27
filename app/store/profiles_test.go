package store

import "testing"

func TestProfilesCRUD(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if ps, err := st.Profiles(); err != nil || len(ps) != 0 {
		t.Fatalf("initial profiles: %v", err)
	}
	p := Profile{ID: "p1", Name: "Precise", Fields: map[string]any{"temperature": 0.2, "top_p": 0.9, "reasoning_effort": "high"}}
	if err := st.SaveProfile(p); err != nil {
		t.Fatal(err)
	}
	got, err := st.ProfileByID("p1")
	if err != nil || got.Name != "Precise" || got.Fields["temperature"] != 0.2 {
		t.Fatalf("got %+v err %v", got, err)
	}
	// update
	p.Name = "Precise v2"
	if err := st.SaveProfile(p); err != nil {
		t.Fatal(err)
	}
	ps, err := st.Profiles()
	if err != nil || len(ps) != 1 || ps[0].Name != "Precise v2" {
		t.Fatalf("profiles after update: %+v %v", ps, err)
	}
	// validation
	if err := st.SaveProfile(Profile{ID: "bad", Name: "Bad", Fields: map[string]any{"temperature": 5}}); err == nil {
		t.Fatal("out-of-range temperature accepted")
	}
	if err := st.SaveProfile(Profile{ID: "bad2", Name: "Bad2", Fields: map[string]any{"reasoning_effort": "nope"}}); err == nil {
		t.Fatal("invalid effort accepted")
	}
	if err := st.SaveProfile(Profile{ID: "bad3", Name: ""}); err == nil {
		t.Fatal("empty name accepted")
	}
}

func TestProfileAssignment(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SaveProfile(Profile{ID: "a", Name: "A", Fields: map[string]any{"temperature": 0.1}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveProfile(Profile{ID: "b", Name: "B", Fields: map[string]any{}}); err != nil {
		t.Fatal(err)
	}

	// no assignment, no default → none
	if _, err := st.ProfileForModel("m1"); err == nil {
		t.Fatal("expected none")
	}
	// default profile applies
	if err := st.SetSetting("default_profile", "b"); err != nil {
		t.Fatal(err)
	}
	p, err := st.ProfileForModel("m1")
	if err != nil || p.ID != "b" {
		t.Fatalf("default: %+v %v", p, err)
	}
	// assignment wins over default
	if err := st.SetModelProfile("m1", "a"); err != nil {
		t.Fatal(err)
	}
	if p, err = st.ProfileForModel("m1"); err != nil || p.ID != "a" {
		t.Fatalf("assigned: %+v %v", p, err)
	}
	// "general" clears the assignment
	if err := st.SetModelProfile("m1", "general"); err != nil {
		t.Fatal(err)
	}
	if p, err = st.ProfileForModel("m1"); err != nil || p.ID != "b" {
		t.Fatalf("after clear: %+v %v", p, err)
	}
	// deleting the default profile clears the pointer
	if err := st.DeleteProfile("b"); err != nil {
		t.Fatal(err)
	}
	if cur, _ := st.GetSetting("default_profile"); cur != "" {
		t.Fatalf("default_profile still %q", cur)
	}
	// deleting an assigned profile clears the assignment
	if err := st.SetModelProfile("m2", "a"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteProfile("a"); err != nil {
		t.Fatal(err)
	}
	mp, err := st.ModelProfiles()
	if err != nil || len(mp) != 0 {
		t.Fatalf("assignments after delete: %v %v", mp, err)
	}
}

func must[T any](t *testing.T, v T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return v
}
