package netobserve

import (
	"context"
	"os"

	"golang.org/x/sys/unix"
)

// Only kernel multicast messages can prompt a fresh sample. Never use the
// payload as an address or as evidence that the peer can be reached.
func watchPath(ctx context.Context, notify func()) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, unix.NETLINK_ROUTE)
	if err != nil {
		return
	}
	f := os.NewFile(uintptr(fd), "route-notifications")
	defer f.Close()
	groups := unix.RTMGRP_LINK | unix.RTMGRP_IPV4_IFADDR | unix.RTMGRP_IPV6_IFADDR | unix.RTMGRP_IPV4_ROUTE | unix.RTMGRP_IPV6_ROUTE
	if unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK, Groups: uint32(groups)}) != nil {
		return
	}
	raw, err := f.SyscallConn()
	if err != nil {
		return
	}
	stop := context.AfterFunc(ctx, func() { _ = f.Close() })
	defer stop()
	var buf [4096]byte
	for ctx.Err() == nil {
		var from unix.Sockaddr
		var readErr error
		err = raw.Read(func(fd uintptr) bool {
			_, from, readErr = unix.Recvfrom(int(fd), buf[:], unix.MSG_DONTWAIT)
			return readErr != unix.EAGAIN
		})
		if err != nil {
			return
		}
		if readErr == unix.EINTR || readErr == unix.ENOBUFS {
			continue
		}
		if readErr != nil {
			return
		}
		if sender, ok := from.(*unix.SockaddrNetlink); ok && sender.Pid == 0 {
			notify()
		}
	}
}
