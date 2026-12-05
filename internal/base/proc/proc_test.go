package proc_test

import (
	"context"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"poietica/internal/base/proc"
	"poietica/internal/kit/errs"
)

// shell returns the platform's command interpreter and its argument form.
func shell(script string) (string, []string) {
	if runtime.GOOS == "windows" {
		return "cmd", []string{"/c", script}
	}
	return "sh", []string{"-c", script}
}

func TestRunCapturesOutput(t *testing.T) {
	path, args := shell("echo hello")
	res, err := proc.Run(context.Background(), proc.Spec{Path: path, Args: args})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(res.Stdout, "hello") {
		t.Fatalf("stdout = %q", res.Stdout)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d", res.ExitCode)
	}
}

func TestRunReportsNonZeroExitWithoutError(t *testing.T) {
	path, args := shell("exit 3")
	res, err := proc.Run(context.Background(), proc.Spec{Path: path, Args: args})
	if err != nil {
		t.Fatalf("Run returned an error for a non-zero exit: %v", err)
	}
	if res.ExitCode != 3 {
		t.Fatalf("exit = %d, want 3", res.ExitCode)
	}
}

func TestRunTimesOut(t *testing.T) {
	var path string
	var args []string
	if runtime.GOOS == "windows" {
		path, args = "powershell", []string{"-NoProfile", "-Command", "Start-Sleep -Seconds 10"}
	} else {
		path, args = "sh", []string{"-c", "sleep 10"}
	}
	start := time.Now()
	_, err := proc.Run(context.Background(), proc.Spec{Path: path, Args: args, Timeout: 300 * time.Millisecond})
	if !errs.Is(err, errs.ErrExpired) {
		t.Fatalf("error = %v, want ErrExpired", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timeout took %s", elapsed)
	}
}

func TestStripsAppEnvAndRequestedNames(t *testing.T) {
	os.Setenv("POIETICA_TEST_SECRET", "must-not-leak")
	os.Setenv("EXTRA_SECRET_FOR_TEST", "also-hidden")
	defer os.Unsetenv("POIETICA_TEST_SECRET")
	defer os.Unsetenv("EXTRA_SECRET_FOR_TEST")

	var path string
	var args []string
	if runtime.GOOS == "windows" {
		path, args = "cmd", []string{"/c", "echo [%POIETICA_TEST_SECRET%][%EXTRA_SECRET_FOR_TEST%][%KEPT%]"}
	} else {
		path, args = "sh", []string{"-c", `echo "[$POIETICA_TEST_SECRET][$EXTRA_SECRET_FOR_TEST][$KEPT]"`}
	}
	res, err := proc.Run(context.Background(), proc.Spec{
		Path: path, Args: args,
		Env:      map[string]string{"KEPT": "kept-value"},
		StripEnv: []string{"EXTRA_SECRET_FOR_TEST"},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	out := res.Stdout
	if strings.Contains(out, "must-not-leak") || strings.Contains(out, "also-hidden") {
		t.Fatalf("child saw stripped variables: %q", out)
	}
	if !strings.Contains(out, "kept-value") {
		t.Fatalf("child did not see the explicit variable: %q", out)
	}
}

func TestOutputIsCapped(t *testing.T) {
	path, args := shell("echo 012345678901234567890123456789")
	res, err := proc.Run(context.Background(), proc.Spec{Path: path, Args: args, MaxOutput: 8})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.Truncated {
		t.Fatal("Truncated is false")
	}
	if len(res.Stdout) > 8 {
		t.Fatalf("kept %d bytes, want at most 8", len(res.Stdout))
	}
}

func TestCancelKillsProcess(t *testing.T) {
	var path string
	var args []string
	if runtime.GOOS == "windows" {
		path, args = "powershell", []string{"-NoProfile", "-Command", "Start-Sleep -Seconds 10"}
	} else {
		path, args = "sh", []string{"-c", "sleep 10"}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := proc.Run(ctx, proc.Spec{Path: path, Args: args})
		done <- err
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled Run returned nil error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled Run did not return")
	}
}
