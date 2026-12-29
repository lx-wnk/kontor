package httputil

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPublicAddress(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "::1", "10.1.2.3", "192.168.1.1", "169.254.169.254", "fe80::1", "fc00::1", "100.64.0.1", "0.0.0.0", "224.0.0.1", "::ffff:127.0.0.1", "::ffff:100.64.0.1", "not an address",
		"0.1.2.3", "192.0.0.8", "192.0.2.1", "198.18.0.1", "198.51.100.1", "203.0.113.1", "240.0.0.1", "255.255.255.255",
		"64:ff9b::a00:1", "64:ff9b:1::1", "2002:a00:1::1", "2002:5db8:d822::1", "2001::1", "2001:db8::1", "100::1", "::127.0.0.1", "ff02::1", "fec0::1"} {
		assert.Error(t, PublicAddress(net.ParseIP(ip)), ip)
	}
	for _, ip := range []string{"93.184.216.34", "2606:2800:220:1::1", "2001:4860:4860::8888", "64:ff9b::5db8:d822", "::ffff:93.184.216.34"} {
		assert.NoError(t, PublicAddress(net.ParseIP(ip)), ip)
	}
}
