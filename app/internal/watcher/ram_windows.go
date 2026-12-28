//go:build windows

// This file reads total physical memory through the Windows system API.
package watcher

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	// These lazy system procedures avoid loading kernel32 until RAM is queried.
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	globalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
)

// memoryStatusEx mirrors the Windows MEMORYSTATUSEX structure layout.
type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

// totalRAMBytes returns Windows-reported physical memory, or zero if the API call fails.
func totalRAMBytes() uint64 {
	status := memoryStatusEx{Length: uint32(unsafe.Sizeof(memoryStatusEx{}))}
	result, _, _ := globalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&status)))
	if result == 0 {
		return 0
	}
	return status.TotalPhys
}
