//go:build !linux && !windows && !darwin

package isolate

func newFirewall() firewall { return nil }

func refusedHere(error) bool { return false }

func noRouteHere(error) bool { return false }
