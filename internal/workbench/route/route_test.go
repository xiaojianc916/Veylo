package route_test

import (
	"testing"

	"poietica/internal/workbench/route"
)

func TestPushNotifiesOnce(t *testing.T) {
	r := route.New("/")
	var seen []string
	r.Subscribe(func(path string) { seen = append(seen, path) })
	r.Push("/settings")
	if len(seen) != 1 || seen[0] != "/settings" {
		t.Fatalf("seen = %v", seen)
	}
	r.Sync()
	if len(seen) != 1 {
		t.Fatalf("Sync notified without a change: %v", seen)
	}
}

func TestBackAndForward(t *testing.T) {
	r := route.New("/")
	r.Push("/a")
	r.Push("/b")
	if !r.CanGoBack() {
		t.Fatal("CanGoBack false after two pushes")
	}
	r.Back()
	if got := r.Path(); got != "/a" {
		t.Fatalf("after Back = %q", got)
	}
	r.Forward()
	if got := r.Path(); got != "/b" {
		t.Fatalf("after Forward = %q", got)
	}
}

func TestUnsubscribe(t *testing.T) {
	r := route.New("/")
	called := 0
	cancel := r.Subscribe(func(string) { called++ })
	cancel()
	r.Push("/x")
	if called != 0 {
		t.Fatal("cancelled subscriber was called")
	}
}

func TestRouteFor(t *testing.T) {
	cases := map[string]string{"": "/", "a": "/a", "/b": "/b"}
	for in, want := range cases {
		if got := route.RouteFor(in); got != want {
			t.Errorf("RouteFor(%q) = %q, want %q", in, got, want)
		}
	}
}
