package playback

/*
#include <ifaddrs.h>
#include <sys/socket.h>
*/
import "C"

import (
	"net"
	"unsafe"
)

// interfaceAddrs reads the interfaces' addresses through bionic's getifaddrs:
// Go's own netlink read is refused to apps targeting Android 11 and later.
func interfaceAddrs() ([]net.Addr, error) {
	var head *C.struct_ifaddrs
	if rc, err := C.getifaddrs(&head); rc != 0 {
		return nil, err
	}
	defer C.freeifaddrs(head)
	var out []net.Addr
	for a := head; a != nil; a = a.ifa_next {
		ip, mask := sockaddrIP(a.ifa_addr), sockaddrIP(a.ifa_netmask)
		if ip != nil && mask != nil && len(ip) == len(mask) {
			out = append(out, &net.IPNet{IP: ip, Mask: net.IPMask(mask)})
		}
	}
	return out, nil
}

func sockaddrIP(sa *C.struct_sockaddr) net.IP {
	if sa == nil {
		return nil
	}
	switch sa.sa_family {
	case C.AF_INET:
		b := (*[16]byte)(unsafe.Pointer(sa))
		return net.IP(append([]byte(nil), b[4:8]...))
	case C.AF_INET6:
		b := (*[28]byte)(unsafe.Pointer(sa))
		return net.IP(append([]byte(nil), b[8:24]...))
	}
	return nil
}
