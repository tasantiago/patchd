//go:build !linux && !windows

package bait

// writes: este sistema não informa por processo sem ferramenta própria.
func writes() map[uint32]written { return nil }
