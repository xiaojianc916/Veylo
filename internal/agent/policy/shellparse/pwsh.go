package shellparse

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

// DefaultPowerShellTimeout bounds one parse. The resident helper answers in
// milliseconds; a hang means it is broken, and the conservative tokenizer is
// the fallback.
const DefaultPowerShellTimeout = 3 * time.Second

// PowerShellHelper owns one resident PowerShell process that parses scripts
// with PowerShell's own parser (plan 5.11). It starts on first use, reuses the
// process for every later parse, and falls back to nothing: the caller decides
// what to do when ParsePowerShell returns an error.
type PowerShellHelper struct {
	mu    sync.Mutex
	cmd   *exec.Cmd
	stdin io.WriteCloser
	out   *bufio.Reader
	next  uint64
	// failedUntil suppresses repeated spawns after the helper could not start
	// (no pwsh, a broken install), so a shell plan does not pay the startup
	// cost every time.
	failedUntil time.Time
	timeout     time.Duration
}

// NewPowerShellHelper returns an idle helper; the process starts on the first
// ParsePowerShell call.
func NewPowerShellHelper() *PowerShellHelper {
	return &PowerShellHelper{timeout: DefaultPowerShellTimeout}
}

// ParsePowerShell parses script with the helper, starting it when needed.
func (h *PowerShellHelper) ParsePowerShell(ctx context.Context, script string) (PowerShellTree, error) {
	if err := ctx.Err(); err != nil {
		return PowerShellTree{}, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.ensureLocked(); err != nil {
		return PowerShellTree{}, err
	}
	h.next++
	id := strconv.FormatUint(h.next, 10)
	line := id + " " + base64.StdEncoding.EncodeToString([]byte(script)) + "\n"
	if _, err := io.WriteString(h.stdin, line); err != nil {
		h.stopLocked()
		return PowerShellTree{}, fmt.Errorf("powershell helper: write: %w", err)
	}
	deadline := time.Now().Add(h.timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	response, err := readLineBefore(ctx, h.out, deadline)
	if err != nil {
		h.stopLocked()
		return PowerShellTree{}, fmt.Errorf("powershell helper: read: %w", err)
	}
	parts := strings.SplitN(response, " ", 2)
	if len(parts) != 2 || parts[0] != id {
		h.stopLocked()
		return PowerShellTree{}, fmt.Errorf("powershell helper: unexpected answer %q", truncate(response, 80))
	}
	var raw struct {
		Commands json.RawMessage `json:"commands"`
		Errors   json.RawMessage `json:"errors"`
		Error    string          `json:"error"`
	}
	if err := json.Unmarshal([]byte(parts[1]), &raw); err != nil {
		return PowerShellTree{}, fmt.Errorf("powershell helper: decode: %w", err)
	}
	if raw.Error != "" {
		return PowerShellTree{}, errors.New(raw.Error)
	}
	tree := PowerShellTree{}
	if err := json.Unmarshal(raw.Commands, (*psCommands)(&tree.Commands)); err != nil {
		return PowerShellTree{}, fmt.Errorf("powershell helper: commands: %w", err)
	}
	if len(raw.Errors) > 0 {
		_ = json.Unmarshal(raw.Errors, (*stringList)(&tree.Errors))
	}
	return tree, nil
}

// Close stops the helper. It is safe to call more than once.
func (h *PowerShellHelper) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stopLocked()
	return nil
}

func (h *PowerShellHelper) ensureLocked() error {
	if h.cmd != nil {
		return nil
	}
	if time.Now().Before(h.failedUntil) {
		return errors.New("powershell helper: unavailable")
	}
	shell, err := findPowerShell()
	if err != nil {
		h.failedUntil = time.Now().Add(30 * time.Second)
		return err
	}
	// -OutputFormat Text keeps PowerShell 5.1's progress CLIXML on stderr;
	// stdout carries only the greeting and the answers.
	cmd := exec.Command(shell, "-NoLogo", "-NoProfile", "-NonInteractive",
		"-OutputFormat", "Text", "-EncodedCommand", encodeBootstrap(psBootstrap))
	cmd.Env = helperEnv()
	hideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		h.failedUntil = time.Now().Add(30 * time.Second)
		return fmt.Errorf("powershell helper: start: %w", err)
	}
	reader := bufio.NewReaderSize(stdout, 1<<20)
	// PowerShell may write a host notice before the greeting; skip lines until
	// the parser says it is ready.
	readyDeadline := time.Now().Add(10 * time.Second)
	ready := ""
	for i := 0; i < 20 && time.Now().Before(readyDeadline); i++ {
		var line string
		line, err = readLineBefore(context.Background(), reader, readyDeadline)
		if err != nil {
			break
		}
		if strings.TrimSpace(line) == "ready" {
			ready = "ready"
			break
		}
	}
	if err != nil || ready != "ready" {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		h.failedUntil = time.Now().Add(30 * time.Second)
		if err == nil {
			err = errors.New("no ready greeting")
		}
		return fmt.Errorf("powershell helper: %w", err)
	}
	h.cmd, h.stdin, h.out = cmd, stdin, reader
	return nil
}

func (h *PowerShellHelper) stopLocked() {
	if h.cmd == nil {
		return
	}
	_ = h.stdin.Close()
	_ = h.cmd.Process.Kill()
	_, _ = h.cmd.Process.Wait()
	h.cmd, h.stdin, h.out = nil, nil, nil
}

// findPowerShell prefers PowerShell 7 (pwsh), which understands && and || and
// is the dialect the plan names; Windows PowerShell 5.1 is the fallback.
func findPowerShell() (string, error) {
	if path, err := exec.LookPath("pwsh"); err == nil {
		return path, nil
	}
	if path, err := exec.LookPath("powershell"); err == nil {
		return path, nil
	}
	return "", errors.New("powershell helper: neither pwsh nor powershell is installed")
}

// helperEnv is the minimal environment the parser needs. It deliberately drops
// the app's own credentials.
func helperEnv() []string {
	keep := map[string]bool{
		"PATH": true, "PATHEXT": true, "SYSTEMROOT": true, "SYSTEMDRIVE": true,
		"WINDIR": true, "TEMP": true, "TMP": true, "TMPDIR": true,
		"PSMODULEPATH": true, "HOME": true, "USERPROFILE": true,
		"LANG": true, "LC_ALL": true, "LC_CTYPE": true,
	}
	var out []string
	for _, entry := range os.Environ() {
		name := entry
		if i := strings.IndexByte(entry, '='); i >= 0 {
			name = entry[:i]
		}
		if keep[strings.ToUpper(name)] {
			out = append(out, entry)
		}
	}
	return out
}

// encodeBootstrap wraps the script for -EncodedCommand, which expects base64 of
// UTF-16LE text.
func encodeBootstrap(script string) string {
	units := utf16.Encode([]rune(script))
	buf := make([]byte, len(units)*2)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(buf[i*2:], unit)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

// readLineBefore reads one line, killing the caller's wait at deadline. A
// timed-out read is abandoned; the helper's caller stops the process, which
// unblocks it.
func readLineBefore(ctx context.Context, r *bufio.Reader, deadline time.Time) (string, error) {
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := r.ReadString('\n')
		ch <- result{line: strings.TrimRight(line, "\r\n"), err: err}
	}()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case res := <-ch:
		return res.line, res.err
	case <-ctx.Done():
		return "", ctx.Err()
	case <-timer.C:
		return "", errors.New("timeout")
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// psCommands decodes PowerShell's JSON, which collapses a one-element array to
// an object. Both forms mean the same list.
type psCommands []PowerShellCommand

func (p *psCommands) UnmarshalJSON(data []byte) error {
	data = trimSpace(data)
	if len(data) == 0 || string(data) == "null" {
		*p = nil
		return nil
	}
	if data[0] == '[' {
		var list []PowerShellCommand
		if err := json.Unmarshal(data, &list); err != nil {
			return err
		}
		*p = list
		return nil
	}
	var one PowerShellCommand
	if err := json.Unmarshal(data, &one); err != nil {
		return err
	}
	*p = []PowerShellCommand{one}
	return nil
}

// stringList is the same for a single string versus an array.
type stringList []string

func (s *stringList) UnmarshalJSON(data []byte) error {
	data = trimSpace(data)
	if len(data) == 0 || string(data) == "null" {
		*s = nil
		return nil
	}
	if data[0] == '[' {
		var list []string
		if err := json.Unmarshal(data, &list); err != nil {
			return err
		}
		*s = list
		return nil
	}
	var one string
	if err := json.Unmarshal(data, &one); err != nil {
		return err
	}
	*s = []string{one}
	return nil
}

func trimSpace(data []byte) []byte {
	for len(data) > 0 && (data[0] == ' ' || data[0] == '\n' || data[0] == '\r' || data[0] == '\t') {
		data = data[1:]
	}
	return data
}

// psBootstrap is the resident parser. It reads one request per line (an id, a
// space, and the script in base64), parses with PowerShell's own grammar, and
// answers with one JSON line. It never runs the script.
const psBootstrap = `$ErrorActionPreference = 'Stop'
[Console]::InputEncoding = New-Object System.Text.UTF8Encoding($false)
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
[Console]::Out.WriteLine('ready')
[Console]::Out.Flush()
$reader = [Console]::In
while ($null -ne ($line = $reader.ReadLine())) {
  try {
    $sep = $line.IndexOf(' ')
    if ($sep -lt 0) { continue }
    $id = $line.Substring(0, $sep)
    $b64 = $line.Substring($sep + 1)
    $script = [System.Text.Encoding]::UTF8.GetString([System.Convert]::FromBase64String($b64))
    $tokens = $null
    $errors = $null
    $ast = [System.Management.Automation.Language.Parser]::ParseInput($script, [ref]$tokens, [ref]$errors)
    $commands = @()
    $found = $ast.FindAll({ param($node) $node -is [System.Management.Automation.Language.CommandAst] }, $true)
    foreach ($c in $found) {
      $argv = @()
      $writes = @()
      $dynamic = $false
      $reason = ''
      $name = $c.GetCommandName()
      $first = 1
      if ([string]::IsNullOrEmpty($name)) {
        $dynamic = $true
        $reason = 'command name is not a literal'
        $first = 0
      } else {
        $argv += $name
        $lower = $name.ToLowerInvariant()
        if ($lower -eq 'iex' -or $lower -eq 'invoke-expression' -or $lower -eq 'invoke-command' -or $lower -eq 'start-process') {
          $dynamic = $true
          $reason = 'runs code from a string'
        }
      }
      $elements = @($c.CommandElements)
      for ($i = $first; $i -lt $elements.Count; $i++) {
        $e = $elements[$i]
        if ($e -is [System.Management.Automation.Language.ScriptBlockExpressionAst]) {
          $argv += '{}'
          continue
        }
        if ($e -is [System.Management.Automation.Language.VariableExpressionAst]) {
          $dynamic = $true
          $reason = 'argument is a variable'
          continue
        }
        if ($e -is [System.Management.Automation.Language.ExpandableStringExpressionAst]) {
          if (@($e.NestedExpressions).Count -gt 0) {
            $dynamic = $true
            $reason = 'argument expands an expression'
          } else {
            $argv += $e.Value
          }
          continue
        }
        if ($e -is [System.Management.Automation.Language.StringConstantExpressionAst]) {
          $argv += $e.Value
          continue
        }
        $sub = @($e.FindAll({ param($node) $node -is [System.Management.Automation.Language.SubExpressionAst] }, $true))
        if ($sub.Count -gt 0) {
          $dynamic = $true
          $reason = 'argument contains a subexpression'
          continue
        }
        $argv += $e.Extent.Text
      }
      if ($c.InvocationOperator -eq [System.Management.Automation.Language.TokenKind]::Dot) {
        $dynamic = $true
        $reason = 'dot-sourcing runs in the current scope'
      }
      foreach ($r in @($c.Redirections)) {
        if ($r -is [System.Management.Automation.Language.FileRedirectionAst]) {
          $loc = $r.Location
          if ($loc -is [System.Management.Automation.Language.StringConstantExpressionAst]) {
            $writes += $loc.Value
          } else {
            $dynamic = $true
            $reason = 'redirection target is not a literal'
          }
        }
      }
      $commands += @{ argv = @($argv); writes = @($writes); dynamic = $dynamic; reason = $reason }
    }
    $errs = @()
    foreach ($e in @($errors)) { $errs += $e.Message }
    $json = @{ commands = @($commands); errors = @($errs) } | ConvertTo-Json -Compress -Depth 8
    [Console]::Out.WriteLine(($id + ' ' + $json))
    [Console]::Out.Flush()
  } catch {
    [Console]::Out.WriteLine(($id + ' {"error":"parse failed"}'))
    [Console]::Out.Flush()
  }
}
`
