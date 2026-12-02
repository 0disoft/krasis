// Package x11desktop implements the unprivileged X11 desktop backend. It never
// grants a peer authority; the existing authenticated lease owns every call.
package x11desktop

import (
	"fmt"
	"strings"
)

// Physical XKB names, rather than keysyms or a fixed evdev offset, keep the
// existing Windows set-1 wire codes independent of the user's keyboard layout.
var physicalKeys = map[string]uint32{
	"ESC": 1, "BKSP": 14, "TAB": 15, "RTRN": 28, "LCTL": 29,
	"LFSH": 42, "BKSL": 43, "RTSH": 54, "KPMU": 55, "LALT": 56,
	"SPCE": 57, "CAPS": 58, "NMLK": 69, "SCLK": 70, "KPSU": 74,
	"KPAD": 78, "LSGT": 86, "KPEN": 0x1001c, "RCTL": 0x1001d,
	"KPDV": 0x10035, "PRSC": 0x10037, "RALT": 0x10038,
	"HOME": 0x10047, "UP": 0x10048, "PGUP": 0x10049,
	"LEFT": 0x1004b, "RGHT": 0x1004d, "END": 0x1004f,
	"DOWN": 0x10050, "PGDN": 0x10051, "INS": 0x10052, "DELE": 0x10053,
	"LWIN": 0x1005b, "RWIN": 0x1005c, "MENU": 0x1005d,
	"TLDE": 41, "AB11": 0x73, "HENK": 0x79, "MUHE": 0x7b,
	"HKTG": 0x70, "HIRA": 0x77, "KATA": 0x78, "AE13": 0x7d,
	"HNGL": 0xf2, "HJCV": 0xf1,
	"KP7": 71, "KP8": 72, "KP9": 73, "KP4": 75, "KP5": 76,
	"KP6": 77, "KP1": 79, "KP2": 80, "KP3": 81, "KP0": 82, "KPDL": 83,
}

func scanForName(name string) (uint32, bool) {
	name = strings.TrimRight(name, "\x00 ")
	if code, ok := physicalKeys[name]; ok {
		return code, true
	}
	if len(name) != 4 || name[2] < '0' || name[2] > '9' || name[3] < '0' || name[3] > '9' {
		return 0, false
	}
	n := uint32(name[2]-'0')*10 + uint32(name[3]-'0')
	if n == 0 {
		return 0, false
	}
	switch name[:2] {
	case "AE":
		if n <= 12 {
			return 1 + n, true
		}
	case "AD":
		if n <= 12 {
			return 15 + n, true
		}
	case "AC":
		if n <= 11 {
			return 29 + n, true
		}
	case "AB":
		if n <= 10 {
			return 43 + n, true
		}
	case "FK":
		if n <= 10 {
			return 58 + n, true
		}
		if n <= 12 {
			return 76 + n, true
		}
	}
	return 0, false
}

func keyMaps(first int, names, aliases []byte) (map[byte]uint32, map[uint32]byte, error) {
	if first < 8 || len(aliases)%8 != 0 || len(names)%4 != 0 || first+len(names)/4 > 256 {
		return nil, nil, fmt.Errorf("invalid XKB key-name bounds")
	}
	forward, reverse := make(map[byte]uint32), make(map[uint32]byte)
	for i := 0; i < len(names)/4; i++ {
		code, ok := scanForName(string(names[i*4 : i*4+4]))
		if !ok {
			continue
		}
		if _, duplicate := reverse[code]; duplicate {
			return nil, nil, fmt.Errorf("ambiguous XKB physical key")
		}
		forward[byte(first+i)], reverse[code] = code, byte(first+i)
	}
	// evdev names the physical Menu key COMP and advertises MENU as its
	// alias. Prefer an explicit MENU key when a custom keymap has one.
	menu := physicalKeys["MENU"]
	if _, mapped := reverse[menu]; !mapped {
		for i := 0; i < len(aliases); i += 8 {
			if string(aliases[i+4:i+8]) != "MENU" {
				continue
			}
			realName := string(aliases[i : i+4])
			for j := 0; j < len(names); j += 4 {
				key := byte(first + j/4)
				if string(names[j:j+4]) == realName && forward[key] == 0 {
					forward[key], reverse[menu] = menu, key
					break
				}
			}
			break
		}
	}
	if _, ok := reverse[1]; !ok {
		return nil, nil, fmt.Errorf("XKB keyboard has no Escape key")
	}
	return forward, reverse, nil
}
