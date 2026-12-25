//go:build windows
// +build windows

package basic

import (
	"errors"
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

const (
	ewxLogoff      = 0x0000
	ewxShutdown    = 0x0001
	ewxReboot      = 0x0002
	ewxPoweroff    = 0x0008
	ewxForceIfHung = 0x0010

	tokenAdjustPrivileges = 0x0020
	tokenQuery            = 0x0008
	sePrivilegeEnabled    = 0x00000002

	errorNotAllAssigned uintptr = 1300 // ERROR_NOT_ALL_ASSIGNED
)

var (
	user32   = syscall.NewLazyDLL(`user32.dll`)
	powrprof = syscall.NewLazyDLL(`powrprof.dll`)
	kernel32 = syscall.NewLazyDLL(`kernel32.dll`)
	advapi32 = syscall.NewLazyDLL(`advapi32.dll`)

	procLockWorkStation   = user32.NewProc(`LockWorkStation`)
	procExitWindowsEx     = user32.NewProc(`ExitWindowsEx`)
	procSetSuspendState   = powrprof.NewProc(`SetSuspendState`)
	procGetLastError      = kernel32.NewProc(`GetLastError`)
	procGetCurrentProcess = kernel32.NewProc(`GetCurrentProcess`)
	procCloseHandle       = kernel32.NewProc(`CloseHandle`)
	procOpenProcessToken  = advapi32.NewProc(`OpenProcessToken`)
	procLookupPrivilege   = advapi32.NewProc(`LookupPrivilegeValueW`)
	procAdjustPrivileges  = advapi32.NewProc(`AdjustTokenPrivileges`)
)

var (
	privOnce sync.Once
	privErr  error
)

func init() {
	_ = ensurePrivileges()
}

func getLastError() uintptr {
	r1, _, _ := procGetLastError.Call()
	return r1
}

func lastError() error {
	e := getLastError()
	if e == 0 {
		return errors.New(`windows API call failed`)
	}
	return syscall.Errno(e)
}

func callBool(proc *syscall.Proc, args ...uintptr) error {
	r1, _, _ := proc.Call(args...)
	if r1 != 0 {
		return nil
	}
	return lastError()
}

// EnablePrivilege enables a named privilege for the current process token.
func EnablePrivilege(name string) error {
	currentProcess, _, _ := procGetCurrentProcess.Call()
	var hToken uintptr
	r1, _, _ := procOpenProcessToken.Call(
		currentProcess,
		uintptr(tokenAdjustPrivileges|tokenQuery),
		uintptr(unsafe.Pointer(&hToken)),
	)
	if r1 == 0 {
		return lastError()
	}
	defer procCloseHandle.Call(hToken)

	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}

	type luid struct {
		lowPart  uint32
		highPart int32
	}
	type luidAndAttributes struct {
		luid       luid
		attributes uint32
	}
	type tokenPrivileges struct {
		privilegeCount uint32
		privileges     [1]luidAndAttributes
	}

	var tkp tokenPrivileges
	r1, _, _ = procLookupPrivilege.Call(
		0,
		uintptr(unsafe.Pointer(namePtr)),
		uintptr(unsafe.Pointer(&tkp.privileges[0].luid)),
	)
	if r1 == 0 {
		return lastError()
	}
	tkp.privilegeCount = 1
	tkp.privileges[0].attributes = sePrivilegeEnabled

	r1, _, _ = procAdjustPrivileges.Call(
		hToken,
		0,
		uintptr(unsafe.Pointer(&tkp)),
		0,
		0,
		0,
	)
	if r1 == 0 {
		return lastError()
	}
	if e := getLastError(); e == errorNotAllAssigned {
		return fmt.Errorf(`privilege %s is not held by this process (ERROR_NOT_ALL_ASSIGNED)`, name)
	}
	return nil
}

func ensurePrivileges() error {
	privOnce.Do(func() {
		privErr = EnablePrivilege(`SeShutdownPrivilege`)
	})
	return privErr
}

func Lock() error {
	return callBool(procLockWorkStation)
}

func exitWindows(flags uint32) error {
	return callBool(procExitWindowsEx, uintptr(flags), 0)
}

func Logoff() error {
	_ = ensurePrivileges()
	if err := exitWindows(ewxLogoff | ewxForceIfHung); err == nil {
		return nil
	}
	return exitWindows(ewxLogoff)
}

func Restart() error {
	_ = ensurePrivileges()
	if err := exitWindows(ewxReboot | ewxForceIfHung); err == nil {
		return nil
	}
	return exitWindows(ewxReboot)
}

func Shutdown() error {
	_ = ensurePrivileges()
	if err := exitWindows(ewxPoweroff | ewxForceIfHung); err == nil {
		return nil
	}
	if err := exitWindows(ewxShutdown | ewxForceIfHung); err == nil {
		return nil
	}
	return exitWindows(ewxShutdown)
}

func Hibernate() error {
	_ = ensurePrivileges()
	// SetSuspendState(bHibernate, bForce, bWakeupEventsDisabled)
	return callBool(procSetSuspendState, 1, 0, 0)
}

func Suspend() error {
	_ = ensurePrivileges()
	return callBool(procSetSuspendState, 0, 0, 0)
}