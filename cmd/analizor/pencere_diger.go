//go:build !windows

package main

// pencereAc, Windows dışında desteklenmez; çağıran tarayıcıya düşer.
func pencereAc(string) bool { return false }
