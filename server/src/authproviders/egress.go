package authproviders

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// AllowPrivateNetworksEnv allows custom login providers in private networks (e.g. a Keycloak in the company network).
const AllowPrivateNetworksEnv = "SCRUMLR_AUTH_PROVIDERS_ALLOW_PRIVATE_NETWORKS"

// ErrPrivateAddress is returned when a custom login provider would be reached at an address that is not public.
var ErrPrivateAddress = errors.New("the address is not public")

// EgressPolicy decides which addresses the server may connect to on behalf of custom login providers. The discovery
// url and the endpoints of a custom provider are entered by instance admins; without this policy an admin could make
// the server send requests into its own network (server-side request forgery), e.g. to a cloud metadata service.
//
// The check runs when a connection is opened, after the host name was resolved, so a host name that resolves to an
// internal address is refused as well.
type EgressPolicy struct {
	// AllowPrivateNetworks allows loopback, private, link-local and other non-public addresses. It also uses the proxy
	// configured by HTTP_PROXY/HTTPS_PROXY, whose address the policy cannot check.
	AllowPrivateNetworks bool
}

// blockedPrefixes are non-public ranges that the netip helpers do not cover.
var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "this network"
	netip.MustParsePrefix("100.64.0.0/10"),   // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved, includes broadcast
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64, may lead to internal IPv4 addresses
	netip.MustParsePrefix("64:ff9b:1::/48"),  // local NAT64
	netip.MustParsePrefix("100::/64"),        // discard
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
}

// IsPublicAddress reports whether the address is a public unicast address.
func IsPublicAddress(address netip.Addr) bool {
	address = address.Unmap()
	if !address.IsValid() || !address.IsGlobalUnicast() || address.IsPrivate() {
		return false
	}
	for _, prefix := range blockedPrefixes {
		if prefix.Contains(address) {
			return false
		}
	}
	return true
}

// control is called by the dialer for every connection with the resolved address.
func (p EgressPolicy) control(_, address string, _ syscall.RawConn) error {
	if p.AllowPrivateNetworks {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrPrivateAddress, address)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !IsPublicAddress(ip) {
		return fmt.Errorf("%w: %s (set %s to allow private networks)", ErrPrivateAddress, host, AllowPrivateNetworksEnv)
	}
	return nil
}

// Client returns an http client that only connects to addresses the policy allows. With followRedirects false a
// redirect is returned as response instead of being followed.
func (p EgressPolicy) Client(timeout time.Duration, followRedirects bool) *http.Client {
	dialer := &net.Dialer{Timeout: timeout, Control: p.control}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		MaxIdleConns:          10,
		IdleConnTimeout:       90 * time.Second,
	}
	if p.AllowPrivateNetworks {
		// without the policy the proxy settings of the environment apply as before
		transport.Proxy = http.ProxyFromEnvironment
	}
	client := &http.Client{Timeout: timeout, Transport: transport}
	if !followRedirects {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return client
}
