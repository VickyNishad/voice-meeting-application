//go:build windows

package main

import "syscall"

// procCPUSeconds returns user+kernel CPU time consumed by this process.
func procCPUSeconds() float64 {
	var c, e, k, u syscall.Filetime
	if err := syscall.GetProcessTimes(syscall.Handle(^uintptr(0)), &c, &e, &k, &u); err != nil { // -1 = current process
		return 0
	}
	ft := func(f syscall.Filetime) float64 {
		return float64(uint64(f.HighDateTime)<<32|uint64(f.LowDateTime)) / 1e7
	}
	return ft(k) + ft(u)
}
