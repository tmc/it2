//go:build darwin

package main

import "golang.org/x/sys/unix"

// bootSessionID returns the kernel's per-boot session UUID, or an empty string
// if it cannot be read.
func bootSessionID() string {
	v, err := unix.Sysctl("kern.bootsessionuuid")
	if err != nil {
		return ""
	}
	return v
}
