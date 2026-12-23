//go:build !windows && (!unix || solaris || aix)

package store

import "os"

func lockFile(string) (*os.File, error) { return nil, nil }
