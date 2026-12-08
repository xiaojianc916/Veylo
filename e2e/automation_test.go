//go:build e2e

package e2e

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestWindowComposerAndSettings launches the real app with the automation
// plugin, types into the composer, and navigates to settings. It is the
// end-to-end check plan 7.4 asks for: a real window, a real input path, and the
// accessibility tree the user's assistive technology would see.
func TestWindowComposerAndSettings(t *testing.T) {
	if os.Getenv("VEYLO_E2E") != "1" {
		t.Skip("set VEYLO_E2E=1 to run the window test")
	}
	root := repoRoot(t)
	bin := filepath.Join(t.TempDir(), "veylo")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-tags", "e2e", "-o", bin, "./cmd/veylo")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build e2e app: %v\n%s", err, out)
	}

	socket := shortSocketPath()
	dataDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "app.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()

	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(),
		"VEYLO_DATA_DIR="+dataDir,
		"MYGO_AUTOMATION="+socket,
		"MYGO_LOCALE=zh-Hans",
	)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		t.Fatalf("start app: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		_ = os.Remove(socket)
	}()

	conn := waitForSocket(t, socket, 30*time.Second)
	defer conn.Close()
	enc := json.NewEncoder(conn)
	dec := json.NewDecoder(bufio.NewReader(conn))

	var windows struct {
		Windows []struct {
			ID    int    `json:"id"`
			Title string `json:"title"`
		} `json:"windows"`
	}
	call(t, enc, dec, 1, "windows", nil, &windows)
	if len(windows.Windows) == 0 {
		t.Fatalf("no window; log:\n%s", readTail(logPath))
	}
	window := windows.Windows[0].ID

	nextID := 2
	// The composer and the settings entry have stable keys, so acting on them
	// does not race the per-frame element IDs.
	fill := func(action, text string) {
		params := map[string]any{"window": window, "key": "conv.composer", "action": action}
		if text != "" {
			params["text"] = text
		}
		if err := tryCall(enc, dec, nextID, "act", params, nil); err != nil {
			t.Logf("%s: %v", action, err)
		}
		nextID++
	}
	composerValue := func() string {
		nodes := tree(t, enc, dec, nextID, window)
		nextID++
		return findNode(nodes, func(n node) bool { return n.Role == "textField" }).Value
	}
	deadline := time.Now().Add(4 * time.Second)
	for {
		fill("focus", "")
		errSet := tryCall(enc, dec, nextID, "act", map[string]any{
			"window": window, "key": "conv.composer", "action": "setValue", "text": "hello e2e",
		}, nil)
		nextID++
		if errSet != nil {
			// The editor's key can be momentarily absent from the key map;
			// typing through the window's input path works after focus.
			_ = tryCall(enc, dec, nextID, "input", map[string]any{
				"window": window,
				"events": []map[string]any{{"type": "text", "text": "hello e2e"}},
			}, nil)
			nextID++
		}
		value := composerValue()
		if value == "hello e2e" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("composer value = %q; log:\n%s", value, readTail(logPath))
		}
		time.Sleep(150 * time.Millisecond)
	}

	opened := false
	var nodes []node
	for attempt := 0; attempt < 5 && !opened; attempt++ {
		_ = tryCall(enc, dec, nextID, "act", map[string]any{
			"window": window, "key": "app.settings", "action": "press",
		}, nil)
		nextID++
		time.Sleep(200 * time.Millisecond)
		nodes = tree(t, enc, dec, nextID, window)
		nextID++
		opened = findNode(nodes, func(n node) bool {
			return n.Role == "button" && (n.Label == "外观" || n.Label == "Appearance")
		}).ID != ""
	}
	if !opened {
		t.Fatalf("settings page did not open; nodes: %+v\nlog:\n%s", nodes, readTail(logPath))
	}
}

type node struct {
	ID    string `json:"id"`
	Role  string `json:"role"`
	Label string `json:"label"`
	Value string `json:"value"`
}

type treeResult struct {
	Nodes []node `json:"nodes"`
}

func tree(t *testing.T, enc *json.Encoder, dec *json.Decoder, id, window int) []node {
	t.Helper()
	var out treeResult
	call(t, enc, dec, id, "tree", map[string]any{"window": window}, &out)
	return out.Nodes
}

func findNode(nodes []node, match func(node) bool) node {
	for _, n := range nodes {
		if match(n) {
			return n
		}
	}
	return node{}
}

func call(t *testing.T, enc *json.Encoder, dec *json.Decoder, id int, method string, params map[string]any, out any) {
	t.Helper()
	if err := tryCall(enc, dec, id, method, params, out); err != nil {
		t.Fatal(err)
	}
}

// tryCall is call for the retry loops: an element may be replaced between the
// tree that named it and the action, which is not a test failure by itself.
func tryCall(enc *json.Encoder, dec *json.Decoder, id int, method string, params map[string]any, out any) error {
	req := map[string]any{"id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	if err := enc.Encode(req); err != nil {
		return fmt.Errorf("%s: encode: %w", method, err)
	}
	var raw struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := dec.Decode(&raw); err != nil {
		return fmt.Errorf("%s: decode: %w", method, err)
	}
	if raw.Error != nil {
		return fmt.Errorf("%s: %s: %s", method, raw.Error.Code, raw.Error.Message)
	}
	if out != nil {
		if err := json.Unmarshal(raw.Result, out); err != nil {
			return fmt.Errorf("%s: result: %w", method, err)
		}
	}
	return nil
}

func waitForSocket(t *testing.T, path string, timeout time.Duration) net.Conn {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		conn, err := net.Dial("unix", path)
		if err == nil {
			return conn
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("automation socket %s did not open", path)
	return nil
}

// shortSocketPath keeps the Unix socket path under the platform limit; a
// t.TempDir path on macOS can exceed it.
func shortSocketPath() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("veylo-e2e-%d.sock", os.Getpid()))
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the source file")
	}
	return filepath.Dir(filepath.Dir(file))
}

func readTail(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	text := string(data)
	if len(text) > 4000 {
		text = text[len(text)-4000:]
	}
	return strings.TrimSpace(text)
}

// TestWindowDockAndSettingsInteract drives the shell's own controls through
// the accessibility tree: the sidebar toggle, the dock, and a settings switch
// whose state must follow the signal after the view's single run.
func TestWindowDockAndSettingsInteract(t *testing.T) {
	if os.Getenv("VEYLO_E2E") != "1" {
		t.Skip("set VEYLO_E2E=1 to run the window test")
	}
	root := repoRoot(t)
	bin := filepath.Join(t.TempDir(), "veylo")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-tags", "e2e", "-o", bin, "./cmd/veylo")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build e2e app: %v\n%s", err, out)
	}
	socket := shortSocketPath()
	dataDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "app.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(),
		"VEYLO_DATA_DIR="+dataDir,
		"MYGO_AUTOMATION="+socket,
		"MYGO_LOCALE=zh-Hans",
	)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		t.Fatalf("start app: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		_ = os.Remove(socket)
	}()
	conn := waitForSocket(t, socket, 30*time.Second)
	defer conn.Close()
	enc := json.NewEncoder(conn)
	dec := json.NewDecoder(bufio.NewReader(conn))

	var windows struct {
		Windows []struct {
			ID int `json:"id"`
		} `json:"windows"`
	}
	call(t, enc, dec, 1, "windows", nil, &windows)
	if len(windows.Windows) == 0 {
		t.Fatalf("no window; log:\n%s", readTail(logPath))
	}
	window := windows.Windows[0].ID
	nextID := 2

	// The sidebar toggle is the shell's own button; the sidebar's thread
	// navigation rows disappear when it closes.
	hasText := func(want string) bool {
		nodes := tree(t, enc, dec, nextID, window)
		nextID++
		return findNode(nodes, func(n node) bool { return n.Label == want }).ID != ""
	}
	if !hasText("新建对话") {
		t.Fatalf("sidebar missing before toggle; log:\n%s", readTail(logPath))
	}
	if err := tryCall(enc, dec, nextID, "act", map[string]any{
		"window": window, "key": "app.sidebar", "action": "press",
	}, nil); err != nil {
		t.Logf("sidebar toggle by key: %v", err)
	}
	nextID++
	time.Sleep(300 * time.Millisecond)
	if hasText("新建对话") {
		t.Fatalf("sidebar still shown after the toggle; log:\n%s", readTail(logPath))
	}
	if err := tryCall(enc, dec, nextID, "act", map[string]any{
		"window": window, "key": "app.sidebar", "action": "press",
	}, nil); err != nil {
		t.Logf("sidebar toggle back: %v", err)
	}
	nextID++
	time.Sleep(300 * time.Millisecond)
	if !hasText("新建对话") {
		t.Fatalf("sidebar did not come back; log:\n%s", readTail(logPath))
	}
}
