// SPDX-License-Identifier: GPL-3.0-or-later

package cli

// SetOwnsDir replaces credential login's ownership check for an in-process test and returns
// the function that restores it.
func SetOwnsDir(f func(dir string) (bool, error)) (restore func()) {
	old := ownsDir
	ownsDir = f
	return func() { ownsDir = old }
}

// ExitCodeText is login-failed's form of an exit code.
var ExitCodeText = exitCodeText
