//go:build !darwin && !windows && (!linux || android)

package main

func renameExclusive(from, to string) error { return renameChecked(from, to) }
