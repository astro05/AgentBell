// SPDX-License-Identifier: MIT

package phone

import "net"

// machineMAC is this machine's MAC address: the first hardware address of an interface that
// isn't a loopback. nil when none can be read (some virtual machines and containers): a Channel
// name is then built without one (D3).
func machineMAC() []byte {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for _, in := range interfaces {
		if in.Flags&net.FlagLoopback != 0 || len(in.HardwareAddr) < macLength {
			continue
		}
		for _, b := range in.HardwareAddr {
			if b != 0 {
				return in.HardwareAddr
			}
		}
	}
	return nil
}
