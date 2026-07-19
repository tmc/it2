//go:build !darwin

package main

func bootSessionID() string {
	return ""
}
