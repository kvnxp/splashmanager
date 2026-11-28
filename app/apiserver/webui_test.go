package apiserver

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

type calc struct{ Base int }

func (c calc) Add(a, b int) (int, error) { return a + b, nil }
func (c calc) Name() (string, error)     { return "calc", nil }
func (c calc) Fail(_ string) (string, error) {
	return "", fmt.Errorf("boom")
}

func TestRPCDispatch(t *testing.T) {
	rpc := NewRPC()
	rpc.Register("T", calc{})

	v, err := rpc.Dispatch("T.Add", []json.RawMessage{json.RawMessage(`2`), json.RawMessage(`3`)})
	if err != nil || v != 5 {
		t.Fatalf("Add: got %v, err %v", v, err)
	}
	v, err = rpc.Dispatch("T.Name", nil)
	if err != nil || v != "calc" {
		t.Fatalf("Name: got %v, err %v", v, err)
	}
	if _, err = rpc.Dispatch("T.Fail", []json.RawMessage{json.RawMessage(`x`)}); err == nil {
		t.Fatal("Fail: expected error")
	}
	if _, err = rpc.Dispatch("T.Nope", nil); err == nil {
		t.Fatal("unknown method: expected error")
	}
	if _, err = rpc.Dispatch("X.Add", nil); err == nil {
		t.Fatal("unknown type: expected error")
	}
	if _, err = rpc.Dispatch("T.Add", []json.RawMessage{json.RawMessage(`"a"`), json.RawMessage(`3`)}); err == nil {
		t.Fatal("bad arg type: expected error")
	}
}

func TestHubFanout(t *testing.T) {
	h := NewHub()
	ch := h.attach()
	h.Publish("splashState", map[string]int{"n": 1})
	b, ok := <-ch
	if !ok {
		t.Fatal("no message")
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["name"] != "splashState" {
		t.Fatalf("got %v", m)
	}
	h.detach(ch)
	h.Publish("splashState", map[string]int{"n": 2})
	select {
	case <-ch:
		t.Fatal("detached client still receives")
	case <-time.After(50 * time.Millisecond):
	}
}
