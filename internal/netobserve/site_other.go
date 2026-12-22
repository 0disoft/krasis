//go:build !linux && !windows

package netobserve

func gatewayNeighbors() []gatewayNeighbor { return nil }
