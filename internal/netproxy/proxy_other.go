//go:build (!darwin || ios) && !windows && (!linux || android)

package netproxy

func readSystemProxies() systemProxies { return systemProxies{} }
