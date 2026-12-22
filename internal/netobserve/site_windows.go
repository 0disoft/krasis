package netobserve

import (
	"encoding/binary"
	"net"
	"net/netip"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getIPNetTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetIpNetTable")

func gatewayNeighbors() []gatewayNeighbor {
	var size uint32
	if windows.GetAdaptersInfo(nil, &size) != windows.ERROR_BUFFER_OVERFLOW || size == 0 || size > 1<<20 {
		return nil
	}
	data := make([]byte, size)
	first := (*windows.IpAdapterInfo)(unsafe.Pointer(&data[0]))
	if windows.GetAdaptersInfo(first, &size) != nil {
		return nil
	}
	var gateways []gatewayNeighbor
	for a := first; a != nil; a = a.Next {
		for gw := &a.GatewayList; gw != nil; gw = gw.Next {
			ip, err := netip.ParseAddr(windows.ByteSliceToString(gw.IpAddress.String[:]))
			if err != nil || !ip.Is4() || ip.IsUnspecified() {
				continue
			}
			nic, err := net.InterfaceByIndex(int(a.Index))
			if err != nil || nic.Flags&net.FlagUp == 0 {
				continue
			}
			gateways = append(gateways, gatewayNeighbor{nic.Name, ip, cachedGatewayMAC(a.Index, ip)})
		}
	}
	return gateways
}

// Read the existing IPv4 neighbor cache without sending probes.
func cachedGatewayMAC(index uint32, ip netip.Addr) net.HardwareAddr {
	var size uint32
	status, _, _ := getIPNetTable.Call(0, uintptr(unsafe.Pointer(&size)), 0)
	if status != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) || size < 4 || size > 1<<20 {
		return nil
	}
	buf := make([]byte, size)
	status, _, _ = getIPNetTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0)
	if status != 0 {
		return nil
	}
	// MIB_IPNETTABLE starts with a DWORD count followed by MIB_IPNETROWs.
	u32 := binary.LittleEndian.Uint32
	count := u32(buf)
	for rows := buf[4:]; count > 0 && len(rows) >= 24; rows = rows[24:] {
		count--
		if u32(rows) == index && u32(rows[4:]) == 6 && netip.AddrFrom4([4]byte(rows[16:20])) == ip && (u32(rows[20:]) == 3 || u32(rows[20:]) == 4) {
			return net.HardwareAddr(rows[8:14])
		}
	}
	return nil
}
