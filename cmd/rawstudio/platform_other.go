//go:build !windows

package main

func systemDark() bool { return false }

func chooseMultiple() ([]string, error) { return nil, nil }
