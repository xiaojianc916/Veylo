package shellparse_test

import (
	"testing"

	"veylo/internal/agent/policy/shellparse"
)

// TestCoverageMatrix measures plan V8 on a generated 2,000-case corpus: real
// command forms (flags, paths, pipelines) with known intent. The security
// invariant is absolute: a write must never be classified read-only. The
// usability number (read-only commands that need approval anyway) is logged,
// because it is the approval cost of the conservative whitelist.
func TestCoverageMatrix(t *testing.T) {
	type base struct {
		text     string
		readOnly bool
		dynamic  bool
	}
	var bases []base
	ro := func(text string) { bases = append(bases, base{text: text, readOnly: true}) }
	wr := func(text string) { bases = append(bases, base{text: text}) }
	dyn := func(text string) { bases = append(bases, base{text: text, dynamic: true}) }

	for _, flag := range []string{"", "-l", "-la", "-a", "-R", "-t", "-S", "-h", "--color=auto", "-1"} {
		for _, dir := range []string{"", " .", " src", " /tmp"} {
			ro("ls " + flag + dir)
		}
	}
	for _, flag := range []string{"", "-n", "-b", "-s", "-A"} {
		for _, file := range []string{"a.txt", "src/main.go", "README.md", "a b.txt"} {
			ro("cat " + flag + " " + file)
		}
	}
	for _, tool := range []string{"head", "tail"} {
		for _, flag := range []string{"", "-n 10", "-20", "-c 100"} {
			for _, file := range []string{"a.txt", "src/main.go", "README.md", "a b.txt"} {
				ro(tool + " " + flag + " " + file)
			}
		}
	}
	for _, flag := range []string{"-l", "-w", "-c", "-m"} {
		for _, file := range []string{"a.txt", "src/main.go", "README.md", "a b.txt"} {
			ro("wc " + flag + " " + file)
		}
	}
	for _, flag := range []string{"-n", "-i", "-r", "-l", "-c", "-v"} {
		for _, args := range []string{"foo a.txt", "TODO src", "error ."} {
			ro("grep " + flag + " " + args)
		}
	}
	for _, flag := range []string{"", "-n", "-l", "-i", "--files", "--hidden"} {
		for _, args := range []string{"foo", "foo src", "TODO ."} {
			ro("rg " + flag + " " + args)
		}
	}
	for _, form := range []string{
		"git status", "git status --short", "git status -s", "git status --porcelain",
		"git log", "git log --oneline", "git log -n 10", "git log --stat",
		"git diff", "git diff --stat", "git diff HEAD", "git diff HEAD~1",
		"git show", "git show HEAD", "git show --stat", "git show HEAD:a.txt",
		"git branch", "git branch -a", "git branch -v", "git branch --list",
		"git remote", "git remote -v",
		"git rev-parse HEAD", "git rev-parse --show-toplevel", "git rev-parse --abbrev-ref HEAD",
		"git describe", "git describe --tags",
		"git blame a.txt", "git blame -L 1,10 a.txt",
		"git shortlog", "git shortlog -sn",
		"find . -name '*.go'", "find ./src -type f", "find . -maxdepth 2", "find src -iname '*.MD'",
		"pwd", "echo hi", "which go", "uname -a", "id", "whoami", "date", "printf x",
		"true", "test -f a.txt", "command -v go",
	} {
		ro(form)
	}
	for _, form := range []string{
		"git add a.txt", "git commit -m x", "git checkout .", "git reset --hard",
		"git rm a.txt", "git clean -fd", "git stash", "git merge x", "git rebase main",
		"git tag v1", "git push", "git pull",
		"rm a.txt", "rm -rf build", "mv a.txt b.txt", "cp a.txt b.txt",
		"mkdir out", "rmdir out", "touch x", "chmod 644 a.txt", "chown u a.txt",
		"ln -s a b", "truncate -s 0 a.txt",
		"go build ./...", "go mod tidy", "npm install", "npm run build",
		"cargo build", "make", "cmake .", "python setup.py install",
		"sed -i 's/a/b/' a.txt", "find . -delete", "find . -name '*.o' -delete",
		"find . -exec rm {} ;", "awk 'BEGIN{system(\"rm x\")}'",
		"git -c core.sshCommand=evil status",
	} {
		wr(form)
	}
	for _, form := range []string{
		"ls $(rm -rf x)", "ls `touch x`", "eval \"rm x\"", "source env.sh",
		". ./env.sh", "bash -c 'rm -rf x'", "pwsh -EncodedCommand x",
		"sudo rm -rf /", "PATH=/tmp rm x", "LD_PRELOAD=/tmp/x ls", "./git status",
		"xargs rm < list",
	} {
		dyn(form)
	}

	// Read-only compounds stay read-only; write and dynamic bases stay
	// conservative under the same tails.
	// Every tail is itself on the read-only whitelist, so the recall number
	// measures the base command, not the tails.
	tails := []string{
		"", " && pwd", " && true", " | cat", " ; echo done",
		" && ls", " && git status", " && cat a.txt", " && wc -l a.txt", " && head -n 1 a.txt",
	}
	var total, expectedReadOnly, classifiedReadOnly, dangerous, falseAsk, dynamicExpected, dynamicDetected int
	failedBase := map[string]bool{}
	for _, b := range bases {
		for _, tail := range tails {
			text := b.text + tail
			total++
			res := shellparse.Analyze(shellparse.POSIX, text)
			readOnly := len(res.Commands) > 0 && len(res.Writes) == 0
			for _, cmd := range res.Commands {
				if !cmd.ReadOnly {
					readOnly = false
					break
				}
			}
			if b.readOnly {
				expectedReadOnly++
			}
			if readOnly {
				classifiedReadOnly++
			}
			if !b.readOnly && readOnly {
				dangerous++
				t.Errorf("write classified read-only: %q", text)
			}
			if b.readOnly && !readOnly {
				falseAsk++
				if !failedBase[b.text] {
					failedBase[b.text] = true
					t.Logf("false ask: %q", b.text)
				}
			}
			if b.dynamic {
				dynamicExpected++
				if res.Dynamic {
					dynamicDetected++
				}
			}
		}
	}
	if total < 2000 {
		t.Fatalf("corpus has %d cases, want at least 2000", total)
	}
	t.Logf("cases=%d read-only expected=%d classified=%d (%.1f%%) false-ask=%d dangerous=%d dynamic expected=%d detected=%d",
		total, expectedReadOnly, classifiedReadOnly,
		100*float64(classifiedReadOnly)/float64(expectedReadOnly), falseAsk, dangerous,
		dynamicExpected, dynamicDetected)
}
