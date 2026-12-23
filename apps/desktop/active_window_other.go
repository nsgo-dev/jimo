//go:build !darwin || ios

package main

func watchActiveWindow(func(window uintptr)) (stop func()) { return func() {} }
