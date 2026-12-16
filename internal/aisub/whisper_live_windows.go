package aisub

import (
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

func whisperLiveLocalDrive(root string) bool {
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return false
	}
	switch windows.GetDriveType(p) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_RAMDISK:
		return true
	}
	return false
}

// The venv launcher may spawn a second python.exe. Assign the suspended
// launcher before it can create children, and close the entire private job
// on cancellation or app exit. Never terminate a PID taken from HTTP.
type whisperJob struct {
	job, process windows.Handle
}

func launchWhisperLive(dir string, s whisperService) (whisperProcess, error) {
	python := filepath.Join(dir, ".venv", "Scripts", "python.exe")
	args := []string{
		python, "-I", "-B", "-X", "utf8", "-u", filepath.Join(dir, "server.py"),
	}
	if s == whisperFull {
		args = append(args, "--model", s.model)
	}
	return launchSubtitleJob(dir, args, nil)
}

func launchSubtitleJob(dir string, args, env []string) (whisperProcess, error) {
	exe, err := windows.UTF16PtrFromString(args[0])
	if err != nil {
		return nil, err
	}
	cwd, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return nil, err
	}
	cmd, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	if err != nil {
		return nil, err
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	var block *uint16
	flags := uint32(windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW)
	if env != nil {
		block = &utf16.Encode([]rune(strings.Join(env, "\x00") + "\x00\x00"))[0]
		flags |= windows.CREATE_UNICODE_ENVIRONMENT
	}
	if err = windows.CreateProcess(exe, cmd, nil, nil, false, flags, block, cwd, &si, &pi); err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	defer windows.CloseHandle(pi.Thread)
	p := &whisperJob{job, pi.Process}
	if err := windows.AssignProcessToJobObject(job, pi.Process); err != nil {
		windows.TerminateProcess(pi.Process, 1)
		p.close()
		return nil, err
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		p.close()
		return nil, err
	}
	return p, nil
}

func (p *whisperJob) alive() bool {
	result, err := windows.WaitForSingleObject(p.process, 0)
	return err == nil && result == uint32(windows.WAIT_TIMEOUT)
}

func (p *whisperJob) owns(pid int) bool {
	var list struct {
		assigned, count uint32
		pids            [64]uintptr
	}
	err := windows.QueryInformationJobObject(p.job, windows.JobObjectBasicProcessIdList,
		uintptr(unsafe.Pointer(&list)), uint32(unsafe.Sizeof(list)), nil)
	if err == nil && list.count <= uint32(len(list.pids)) {
		for _, id := range list.pids[:list.count] {
			if id == uintptr(pid) {
				return true
			}
		}
	}
	return false
}

func (p *whisperJob) close() {
	windows.CloseHandle(p.job)
	windows.WaitForSingleObject(p.process, 2000)
	windows.CloseHandle(p.process)
}
