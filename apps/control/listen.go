package control

import (
	"errors"
	"net/netip"

	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
)

// metricsAddressReason is why control refuses a metrics_address that is not
// a loopback IP address and port.
const metricsAddressReason = "it must be a loopback IP address and port, such as 127.0.0.1:9091, since anyone who reaches it reads control's metrics without signing in"

// checkMetricsAddress refuses a metrics_address that is not a loopback IP
// address and port, as Servers does before anything listens.
func checkMetricsAddress(address string) *startcheck.ListenError {
	if a, e := netip.ParseAddrPort(address); e == nil && a.Addr().IsLoopback() {
		return nil
	}
	return &startcheck.ListenError{Setting: "metrics_address", Address: address, Reason: metricsAddressReason, Err: errors.New("metrics_address must be a loopback IP address and port")}
}

// listeningAddresses are the addresses Run opens, in the order it opens them.
func listeningAddresses(public, agent, metrics string) []startcheck.Address {
	return []startcheck.Address{{Setting: "public_address", Address: public}, {Setting: "agent_address", Address: agent}, {Setting: "metrics_address", Address: metrics}}
}
