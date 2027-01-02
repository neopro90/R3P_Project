//go:build !linux

package main

func osStatFS(path string) (totalBytes, freeBytes, availBytes uint64, ok bool) {
	return 0, 0, 0, false
}
