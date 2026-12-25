//go:build !android

package playback

import "net"

func interfaceAddrs() ([]net.Addr, error) { return net.InterfaceAddrs() }
