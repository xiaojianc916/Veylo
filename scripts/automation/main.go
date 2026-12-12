// Command automation builds the app with the MyGo automation plugin linked and
// runs it with a socket, so mygo-automation and other clients can drive the
// window.
//
//	go run ./scripts/automation
//	go run ./scripts/automation -socket /tmp/veylo.sock -data /tmp/veylo-data
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
)

func main() {
	socket := flag.String("socket", filepath.Join(os.TempDir(), "veylo-automation.sock"), "socket the app listens on")
	data := flag.String("data", "", "data directory of the app, default .mygo/automation/data")
	flag.Parse()
	os.Exit(run(*socket, *data))
}

func run(socket, data string) int {
	root, err := repoRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, "automation:", err)
		return 1
	}
	if data == "" {
		data = filepath.Join(root, ".mygo", "automation", "data")
	}
	bin := filepath.Join(root, ".mygo", "automation", "veylo")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "automation:", err)
		return 1
	}
	if err := os.MkdirAll(data, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "automation:", err)
		return 1
	}
	build := exec.Command("go", "build", "-tags", "e2e", "-o", bin, "./cmd/veylo")
	build.Dir = root
	build.Stdout = os.Stdout
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "automation: build e2e app:", err)
		return 1
	}

	// A socket left by an interrupted run would make the new app report a
	// listening peer that no longer exists.
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(os.Stderr, "automation:", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd := exec.CommandContext(ctx, bin)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "VEYLO_DATA_DIR="+data, "MYGO_AUTOMATION="+socket)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	fmt.Fprintf(os.Stderr, "socket %s\ndata %s\nmygo-automation open --socket %s\n", socket, data, socket)

	err = cmd.Run()
	_ = os.Remove(socket)
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "automation:", err)
		return 1
	}
	return 0
}

func repoRoot() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", errors.New("cannot locate the source file")
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(file))), nil
}
