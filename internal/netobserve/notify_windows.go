package netobserve

import (
	"context"
	"sync"

	"golang.org/x/sys/windows"
)

// Windows callback trampolines have process lifetime. Share one and keep
// callbacks nonblocking; cancellation runs only on the owner goroutine.
var pathSubscribers sync.Map
var pathCallback = windows.NewCallback(func(_, _, _ uintptr) uintptr {
	pathSubscribers.Range(func(_, value any) bool { value.(func())(); return true })
	return 0
})

func watchPath(ctx context.Context, notify func()) {
	pathSubscribers.Store(ctx, notify)
	defer pathSubscribers.Delete(ctx)
	var routes, interfaces, addresses windows.Handle
	if windows.NotifyUnicastIpAddressChange(windows.AF_UNSPEC, pathCallback, nil, false, &addresses) == nil {
		defer windows.CancelMibChangeNotify2(addresses)
	}
	if windows.NotifyRouteChange2(windows.AF_UNSPEC, pathCallback, nil, false, &routes) == nil {
		defer windows.CancelMibChangeNotify2(routes)
	}
	if windows.NotifyIpInterfaceChange(windows.AF_UNSPEC, pathCallback, nil, false, &interfaces) == nil {
		defer windows.CancelMibChangeNotify2(interfaces)
	}
	<-ctx.Done()
}
