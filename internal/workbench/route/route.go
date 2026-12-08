// Package route wraps mygo's Router with the typed paths the app uses.
//
// Features contribute one page per path through the route.page slot; the
// router only tracks which path is current and notifies subscribers when it
// changes, so each module can refresh itself without polling.
package route

import (
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

type Router struct {
	router *ui.Router
	mu     sync.RWMutex
	subs   map[int]func(path string)
	nextID int
	last   string
}

// New returns a router starting at initial, or "/" when it is empty.
func New(initial string) *Router {
	if initial == "" {
		initial = "/"
	}
	r := &Router{router: ui.NewRouter(initial), last: initial, subs: map[int]func(path string){}}
	return r
}

// Path returns the current path. It does not follow the router: views read it
// in their body, which runs once. A binding that must follow navigation reads
// PathTracked instead.
func (r *Router) Path() string {
	var path string
	ui.Untrack(func() struct{} {
		path = r.router.Path()
		return struct{}{}
	})
	return path
}

// PathTracked returns the current path as a tracked read, for the binding that
// remakes a page as navigation changes.
func (r *Router) PathTracked() string { return r.router.Path() }

// Push navigates to path, adding a history entry.
func (r *Router) Push(path string) {
	r.router.Push(path)
	r.notify()
}

// Replace navigates without adding history.
func (r *Router) Replace(path string) {
	r.router.Replace(path)
	r.notify()
}

func (r *Router) Back() {
	r.router.Back()
	r.notify()
}

func (r *Router) Forward() {
	r.router.Forward()
	r.notify()
}

// CanGoBack reports whether Back does anything.
func (r *Router) CanGoBack() bool { return r.router.CanGoBack() }

func (r *Router) Query(name string) string { return r.router.Query(name) }

// Subscribe adds a listener called after the path changes. The listener runs
// on the UI thread.
func (r *Router) Subscribe(fn func(path string)) (cancel func()) {
	r.mu.Lock()
	r.nextID++
	id := r.nextID
	r.subs[id] = fn
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		delete(r.subs, id)
		r.mu.Unlock()
	}
}

// notify announces the current path. mygo's Router changes without an event,
// so the shell asks for this each frame via Sync.
func (r *Router) notify() {
	r.Sync()
}

// Sync compares the current path with the last announced one and notifies if
// it moved. Root views call it once per frame.
func (r *Router) Sync() {
	path := r.router.Path()
	r.mu.Lock()
	if path == r.last {
		r.mu.Unlock()
		return
	}
	r.last = path
	subs := make([]func(string), 0, len(r.subs))
	for _, fn := range r.subs {
		subs = append(subs, fn)
	}
	r.mu.Unlock()
	for _, fn := range subs {
		fn(path)
	}
}

// RouteFor returns the contribution key for a path: the page slot matches on
// the exact path, so /threads/<id> pages use themselves when registered.
func RouteFor(path string) string {
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		return "/" + path
	}
	return path
}
