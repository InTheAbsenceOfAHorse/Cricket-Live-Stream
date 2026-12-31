//go:build !windows

package ontop

// No box elsewhere yet: the Health bar and the Players tab still say it.
const supported = false

func box(title, text string) {}
