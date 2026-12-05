//go:build !darwin

package main

func menuKeyEvent() (byKey, repeated bool) { return false, false }
