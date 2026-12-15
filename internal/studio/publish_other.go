//go:build !windows

package studio

import "os"

func publish(from, to string, replace bool) error {
	if replace {
		return os.Rename(from, to)
	}
	return os.Link(from, to)
}
