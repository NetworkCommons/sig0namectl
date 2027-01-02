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

func TestEndpointFromSVCBRecordsHonorsHigherPriorityNonDefaultPort(t *testing.T) {
	preferred := &dns.SVCB{
		Hdr:      dns.RR_Header{Name: "_dns.example.org.", Rrtype: dns.TypeSVCB, Class: dns.ClassINET},
		Priority: 1,
		Target:   "doh.example.org.",
		Value: []dns.SVCBKeyValue{
			&dns.SVCBAlpn{Alpn: []string{"h2"}},
			&dns.SVCBPort{Port: 8443},
			&dns.SVCBDoHPath{Template: "/dns-query{?dns}"},
		},
	}
	supported := &dns.SVCB{
		Hdr:      dns.RR_Header{Name: "_dns.example.org.", Rrtype: dns.TypeSVCB, Class: dns.ClassINET},
		Priority: 2,
		Target:   "doh.example.net.",
		Value: []dns.SVCBKeyValue{
			&dns.SVCBAlpn{Alpn: []string{"h2"}},
			&dns.SVCBDoHPath{Template: "/dns-query{?dns}"},
			&dns.SVCBPort{Port: 443},
		},
	}

	endpoint, err := endpointFromSVCBRecords("_dns.example.org.", []dns.RR{preferred, supported})
	require.NoError(t, err)
	require.Equal(t, "https://doh.example.org:8443/dns-query", endpoint.String())
}

func TestEndpointFromSVCBRecordsSkipsNonSVCBRecord(t *testing.T) {
	alias := &dns.CNAME{
		Hdr:    dns.RR_Header{Name: "_dns.example.org.", Rrtype: dns.TypeCNAME, Class: dns.ClassINET},
		Target: "_dns.doh.example.org.",
	}
	unrelated := &dns.SVCB{
		Hdr:      dns.RR_Header{Name: "_dns.unrelated.example.", Rrtype: dns.TypeSVCB, Class: dns.ClassINET},
		Priority: 1,
		Target:   "wrong.example.",
		Value:    []dns.SVCBKeyValue{&dns.SVCBAlpn{Alpn: []string{"h2"}}, &dns.SVCBDoHPath{Template: "/wrong{?dns}"}},
	}
	service := &dns.SVCB{
		Hdr:      dns.RR_Header{Name: "_dns.doh.example.org.", Rrtype: dns.TypeSVCB, Class: dns.ClassINET},
		Priority: 2,
		Target:   "doh.example.org.",
		Value: []dns.SVCBKeyValue{
			&dns.SVCBAlpn{Alpn: []string{"h2"}},
			&dns.SVCBDoHPath{Template: "/dns-query{?dns}"},
		},
	}

	endpoint, err := endpointFromSVCBRecords("_dns.example.org.", []dns.RR{unrelated, alias, service})
	require.NoError(t, err)
	require.Equal(t, "https://doh.example.org/dns-query", endpoint.String())
}

func TestEndpointFromSVCBRecordsSkipsInvalidRecord(t *testing.T) {
	invalid := &dns.SVCB{Hdr: dns.RR_Header{Name: "_dns.example.org.", Rrtype: dns.TypeSVCB, Class: dns.ClassINET}, Priority: 1, Target: "a.."}
	valid := &dns.SVCB{
		Hdr:      dns.RR_Header{Name: "_dns.example.org.", Rrtype: dns.TypeSVCB, Class: dns.ClassINET},
		Priority: 2,
		Target:   "doh.example.org.",
		Value: []dns.SVCBKeyValue{
			&dns.SVCBAlpn{Alpn: []string{"h2"}},
			&dns.SVCBDoHPath{Template: "/dns-query{?dns}"},
		},
	}

	endpoint, err := endpointFromSVCBRecords("_dns.example.org.", []dns.RR{invalid, valid})
	require.NoError(t, err)
	require.Equal(t, "https://doh.example.org/dns-query", endpoint.String())
}

func TestEndpointFromSVCBRecordsSelectsLowerPriority(t *testing.T) {
	first := &dns.SVCB{
		Hdr:      dns.RR_Header{Name: "_dns.example.org.", Rrtype: dns.TypeSVCB, Class: dns.ClassINET},
		Priority: 2,
		Target:   "second.example.org.",
		Value:    []dns.SVCBKeyValue{&dns.SVCBAlpn{Alpn: []string{"h2"}}, &dns.SVCBDoHPath{Template: "/dns-query{?dns}"}},
	}
	preferred := &dns.SVCB{
		Hdr:      dns.RR_Header{Name: "_dns.example.org.", Rrtype: dns.TypeSVCB, Class: dns.ClassINET},
		Priority: 1,
		Target:   "first.example.org.",
		Value:    []dns.SVCBKeyValue{&dns.SVCBAlpn{Alpn: []string{"h2"}}, &dns.SVCBDoHPath{Template: "/dns-query{?dns}"}},
	}

	endpoint, err := endpointFromSVCBRecords("_dns.example.org.", []dns.RR{first, preferred})
	require.NoError(t, err)
	require.Equal(t, "https://first.example.org/dns-query", endpoint.String())
}

func TestEndpointFromSVCBRejectsLiteralIPTarget(t *testing.T) {
	svcb := &dns.SVCB{
		Priority: 1,
		Target:   "127.0.0.1.",
		Value: []dns.SVCBKeyValue{
			&dns.SVCBAlpn{Alpn: []string{"h2"}},
			&dns.SVCBDoHPath{Template: "/dns-query{?dns}"},
		},
	}

	_, err := endpointFromSVCB(svcb, "_dns.example.org.")
	require.EqualError(t, err, `findDOHEndpoint: invalid SVCB target "127.0.0.1."`)
}

func TestEndpointFromSVCBRejectsPortInTarget(t *testing.T) {
	svcb := &dns.SVCB{
		Priority: 1,
		Target:   "127.0.0.1:8080.",
		Value: []dns.SVCBKeyValue{
			&dns.SVCBAlpn{Alpn: []string{"h2"}},
			&dns.SVCBDoHPath{Template: "/dns-query{?dns}"},
		},
	}

	_, err := endpointFromSVCB(svcb, "_dns.example.org.")
	require.EqualError(t, err, `findDOHEndpoint: invalid SVCB target "127.0.0.1:8080."`)
}

func TestEndpointFromSVCBRejectsUserInfoTarget(t *testing.T) {
	svcb := &dns.SVCB{
		Priority: 1,
		Target:   "doh.example@127.0.0.1.",
		Value: []dns.SVCBKeyValue{
			&dns.SVCBAlpn{Alpn: []string{"h2"}},
			&dns.SVCBDoHPath{Template: "/dns-query{?dns}"},
		},
	}

	_, err := endpointFromSVCB(svcb, "_dns.example.org.")
	require.EqualError(t, err, `findDOHEndpoint: invalid SVCB target "doh.example@127.0.0.1."`)
}

func TestEndpointFromSVCBDotTargetUsesOwner(t *testing.T) {
	svcb := &dns.SVCB{
		Priority: 1,
		Target:   ".",
		Value: []dns.SVCBKeyValue{
			&dns.SVCBAlpn{Alpn: []string{"h2"}},
			&dns.SVCBDoHPath{Template: "/dns-query{?dns}"},
		},
	}

	endpoint, err := endpointFromSVCB(svcb, "_dns.example.org.")
	require.NoError(t, err)
	require.Equal(t, "https://_dns.example.org/dns-query", endpoint.String())
}

func TestEndpointFromSVCBPortHandling(t *testing.T) {
	tests := []struct {
		name    string
		port    *dns.SVCBPort
		want    string
		wantErr string
	}{
		{"without port", nil, "https://doh.example.org/dns-query", ""},
		{"443", &dns.SVCBPort{Port: 443}, "https://doh.example.org/dns-query", ""},
		{"non-default port", &dns.SVCBPort{Port: 8443}, "https://doh.example.org:8443/dns-query", ""},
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

			svcb := &dns.SVCB{Priority: 1, Target: "doh.example.org.", Value: values}
			endpoint, err := endpointFromSVCB(svcb, "_dns.example.org.")
			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)
				return
			}

			require.NoError(t, err)
			require.Equal(t, tt.want, endpoint.String())
		})
	}
}
