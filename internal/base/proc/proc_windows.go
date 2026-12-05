//go:build windows

package proc

import (
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// prepare creates a Job Object for the child. Assigning the child to the job
// means TerminateJobObject kills every process it spawned, including
// grandchildren that detached from the console; KILL_ON_JOB_CLOSE also covers
// the case where this app crashes while the tool is still running.
func prepare(cmd *exec.Cmd) (kill func(pid int) error, afterStart func(pid int) (func(), error), err error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP,
	}
	job, jerr := windows.CreateJobObject(nil, nil)
	if jerr != nil {
		// Without a job object only the root can be killed. That is the
		// documented fallback, not a silent success.
		return func(pid int) error {
			if pid <= 0 {
				return nil
			}
			h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
			if err != nil {
				return err
			}
			defer windows.CloseHandle(h)
			return windows.TerminateProcess(h, 1)
		}, nil, nil
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		windows.CloseHandle(job)
		return func(pid int) error {
			if pid <= 0 {
				return nil
			}
			h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
			if err != nil {
				return err
			}
			defer windows.CloseHandle(h)
			return windows.TerminateProcess(h, 1)
		}, nil, nil
	}

	kill = func(pid int) error {
		if err := windows.TerminateJobObject(job, 1); err == nil {
			return nil
		}
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
		if err != nil {
			return err
		}
		defer windows.CloseHandle(h)
		return windows.TerminateProcess(h, 1)
	}
	var once sync.Once
	afterStart = func(pid int) (func(), error) {
		h, err := windows.OpenProcess(
			windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_INFORMATION,
			false, uint32(pid))
		if err != nil {
			return nil, err
		}
		defer windows.CloseHandle(h)
		if err := windows.AssignProcessToJobObject(job, h); err != nil {
			return func() { once.Do(func() { windows.CloseHandle(job) }) }, err
		}
		return func() { once.Do(func() { windows.CloseHandle(job) }) }, nil
	}
	return kill, afterStart, nil
}

// decodeOutput decodes child output as UTF-8, falling back to the active
// Windows code page when the bytes are not valid UTF-8. Legacy tools still
// write in the OEM/ANSI code page; without the fallback their output would be
// unreadable in the transcript.
func decodeOutput(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if validUTF8(b) {
		return string(b)
	}
	acp := windows.GetACP()
	n, err := windows.MultiByteToWideChar(acp, 0, &b[0], int32(len(b)), nil, 0)
	if err != nil || n <= 0 {
		return string([]rune(string(b))) // lossy, but never empty
	}
	buf := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(acp, 0, &b[0], int32(len(b)), &buf[0], n); err != nil {
		return string([]rune(string(b)))
	}
	return windows.UTF16ToString(buf)
}

func validUTF8(b []byte) bool {
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c < 0x80:
			i++
		case c < 0xC2:
			return false
		case c < 0xE0:
			if i+1 >= len(b) || b[i+1]&0xC0 != 0x80 {
				return false
			}
			i += 2
		case c < 0xF0:
			if i+2 >= len(b) || b[i+1]&0xC0 != 0x80 || b[i+2]&0xC0 != 0x80 {
				return false
			}
			i += 3
		default:
			if i+3 >= len(b) || b[i+1]&0xC0 != 0x80 || b[i+2]&0xC0 != 0x80 || b[i+3]&0xC0 != 0x80 {
				return false
			}
			i += 4
		}
	}
	return true
}
