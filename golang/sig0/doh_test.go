package sig0

import (
	"testing"

	"github.com/miekg/dns"
	"github.com/stretchr/testify/require"
)

func TestFindDOHEndpoint(t *testing.T) {
	endpoint, err := FindDOHEndpoint("zenr.io")
	require.NoError(t, err)

	want := "https://doh.zenr.io/dns-query"
	require.Equal(t, want, endpoint.String())
}

func TestEndpointFromSVCBPortHandling(t *testing.T) {
	tests := []struct {
		name string
		port *dns.SVCBPort
		want string
	}{
		{"without port", nil, "https://doh.example.org/dns-query"},
		{"custom port", &dns.SVCBPort{Port: 8443}, "https://doh.example.org:8443/dns-query"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values := []dns.SVCBKeyValue{
				&dns.SVCBAlpn{Alpn: []string{"h2"}},
				&dns.SVCBDoHPath{Template: "/dns-query{?dns}"},
			}
			if tt.port != nil {
				values = append(values, tt.port)
			}

			endpoint, err := endpointFromSVCB(&dns.SVCB{Target: "doh.example.org.", Value: values})
			require.NoError(t, err)
			require.Equal(t, tt.want, endpoint.String())
		})
	}
}
