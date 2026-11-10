//go:build noui

package web

import "io/fs"

// FS returns nil: the frontend is not embedded in noui builds.
func FS() fs.FS { return nil }
