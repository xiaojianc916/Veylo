package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"veylo/internal/agent/llm"
	"veylo/internal/base/secret"
	"veylo/internal/contract"
	"veylo/internal/features/preferences"
	"veylo/internal/ui/uitest"
)

// TestHomeModeSelectionUpdatesThePickerAndPersists checks the two failures the
// composer's mode menu had: the chip kept the old posture because nothing set
// the view signal, and the chosen posture was lost on restart because the
// setting key was never registered.
func TestHomeModeSelectionUpdatesThePickerAndPersists(t *testing.T) {
	dataDir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	open := func() *App {
		a, err := New(Options{
			DataDir: dataDir, Version: "test", Logger: logger,
			Keychain: secret.NewMemoryBackend(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}

	first := open()
	if first.homeMode != contract.ModeAsk {
		t.Fatalf("initial home mode = %q", first.homeMode)
	}
	first.setChatMode(contract.ModeAutoEdit)
	if first.homeMode != contract.ModeAutoEdit {
		t.Fatalf("home mode after select = %q", first.homeMode)
	}
	if got := first.chat.View.Mode.Peek(); got != contract.ModeAutoEdit {
		t.Fatalf("picker signal = %q, want %q", got, contract.ModeAutoEdit)
	}
	if first.chat.Err != "" {
		t.Fatalf("setting write failed: %s", first.chat.Err)
	}

	// A thread's posture switches through the same menu and is stored on the
	// thread, which is what the next turn reads.
	ctx := context.Background()
	first.chatProviderOverride = func() (llm.Provider, llm.ModelInfo, error) {
		return &failingProvider{err: errors.New("not called")},
			llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048}, nil
	}
	id, err := first.conv.StartThread(ctx, contract.StartSpec{
		Workspace: "ws", Origin: contract.OriginUser, Title: "mode", Mode: contract.ModeAsk,
	})
	if err != nil {
		t.Fatal(err)
	}
	sess, err := first.conv.Session(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	first.chatSession = sess
	first.chat.Thread = string(id)
	first.setChatMode(contract.ModePlan)
	if got := first.chat.View.Mode.Peek(); got != contract.ModePlan {
		t.Fatalf("thread picker signal = %q", got)
	}
	thread, err := first.conv.Thread(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if thread.Mode != string(contract.ModePlan) {
		t.Fatalf("stored thread mode = %q", thread.Mode)
	}
	if got := sess.Snapshot().Mode; got != string(contract.ModePlan) {
		t.Fatalf("actor mode = %q, want %q", got, contract.ModePlan)
	}
	first.chat.Thread = ""
	first.chatSession = nil
	first.Close()

	second := open()
	defer second.Close()
	if second.homeMode != contract.ModeAutoEdit {
		t.Fatalf("home mode after restart = %q, want %q", second.homeMode, contract.ModeAutoEdit)
	}
	// The default is a registered setting, so the General page can render it
	// and a write is not rejected.
	if _, ok := second.settingsReg.Lookup(preferences.KeyDefaultMode); !ok {
		t.Fatal("default mode setting is not registered")
	}
}

func TestModeMenuSwitchesTheHomePosture(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/chat")
	tt := uitest.New(t, a.View(), 1200, 800)
	tt.Frame()
	if !tt.HasText("请求批准") {
		t.Fatalf("home texts = %q", tt.Texts())
	}
	if err := tt.Click("请求批准"); err != nil {
		t.Fatalf("open mode menu: %v", err)
	}
	tt.Frame()
	if err := tt.Click("完全访问"); err != nil {
		t.Fatalf("choose mode: %v", err)
	}
	tt.Frame()
	if a.homeMode != contract.ModeAuto {
		t.Fatalf("home mode = %q", a.homeMode)
	}
	if a.chat.View.Mode.Peek() != contract.ModeAuto {
		t.Fatalf("picker = %q", a.chat.View.Mode.Peek())
	}
	if !tt.HasText("完全访问") {
		t.Fatalf("chip did not change: %q", tt.Texts())
	}
}

func TestReopenedThreadRestoresItsMode(t *testing.T) {
	dataDir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	override := func(a *App) {
		a.chatProviderOverride = func() (llm.Provider, llm.ModelInfo, error) {
			return &failingProvider{err: errors.New("not called")},
				llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048}, nil
		}
	}
	first, err := New(Options{DataDir: dataDir, Version: "test", Logger: logger, Keychain: secret.NewMemoryBackend()})
	if err != nil {
		t.Fatal(err)
	}
	override(first)
	id, err := first.conv.StartThread(context.Background(), contract.StartSpec{
		Workspace: "ws", Origin: contract.OriginUser, Title: "mode", Mode: contract.ModeAuto,
	})
	if err != nil {
		t.Fatal(err)
	}
	first.Close()

	second, err := New(Options{DataDir: dataDir, Version: "test", Logger: logger, Keychain: secret.NewMemoryBackend()})
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	override(second)
	sess, err := second.conv.Session(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got := sess.Snapshot().Mode; got != string(contract.ModeAuto) {
		t.Fatalf("reopened actor mode = %q, want %q", got, contract.ModeAuto)
	}
}
