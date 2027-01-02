package sig0

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"os"

	"github.com/davecgh/go-spew/spew"
	"github.com/miekg/dns"
	"github.com/shynome/doh-client"
)

func SendDOHQuery(server string, m *dns.Msg) (*dns.Msg, error) {
	co := &dns.Conn{Conn: doh.NewConn(nil, nil, server)}

	err := co.WriteMsg(m)
	if err != nil {
		return nil, err
	}

	answer, err := co.ReadMsg()
	if err != nil {
		return nil, err
	}

	return answer, nil
}

func SendUDPQuery(server string, m *dns.Msg) (*dns.Msg, error) {
	co, err := dns.Dial("udp4", server+":53")
	if err != nil {
		return nil, err
	}

	err = co.WriteMsg(m)
	if err != nil {
		return nil, err
	}

	answer, err := co.ReadMsg()
	if err != nil {
		return nil, err
	}

	return answer, nil
}

func validSVCBName(name string) bool {
	if !dns.IsFqdn(name) {
		return false
	}
	if _, ok := dns.IsDomainName(name); !ok {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		if label == "" {
			return false
		}
	}
	return true
}

func endpointFromSVCB(svcb *dns.SVCB, owner string) (*url.URL, error) {
	target := svcb.Target
	if target == "." {
		target = owner
	}
	if !validSVCBName(target) {
		return nil, fmt.Errorf("findDOHEndpoint: invalid SVCB target %q", target)
	}
	host := strings.TrimSuffix(target, ".")
	parsedHost, err := url.Parse("//" + host)
	if net.ParseIP(host) != nil || err != nil || parsedHost.Host != host || parsedHost.Hostname() != host || parsedHost.Port() != "" || parsedHost.User != nil {
		return nil, fmt.Errorf("findDOHEndpoint: invalid SVCB target %q", target)
	}

	var alpn *dns.SVCBAlpn
	var dohPath *dns.SVCBDoHPath
	port := uint16(443)

	for _, v := range svcb.Value {
		switch tv := v.(type) {
		case *dns.SVCBAlpn:
			alpn = tv
		case *dns.SVCBDoHPath:
			dohPath = tv
		case *dns.SVCBPort:
			port = tv.Port
		default:
			fmt.Fprintf(os.Stderr, "findDOHEndpoint: unexpected keyValue pair type: %T\n", tv)
		}
	}

	if alpn == nil {
		return nil, fmt.Errorf("findDOHEndpoint: expected alpn in svcb.Value")
	}
	if dohPath == nil {
		return nil, fmt.Errorf("findDOHEndpoint: expected dohPath in svcb.Value")
	}
	if dohPath.Template == "" {
		return nil, fmt.Errorf("findDOHEndpoint: expected dohPath Template value")
	}

	// TODO: write this more genericly but striclty speaky we should check for IN HTTPS to check if we can use https
	var hasHttp = false
	for _, a := range alpn.Alpn {
		if strings.Contains(a, "h1") || strings.Contains(a, "h2") {
			hasHttp = true
		}
	}
	if !hasHttp {
		fmt.Printf("alpn: %#v\n", alpn.Alpn[0])
		return nil, fmt.Errorf("findDOHEndpoint: expected http alpn in svcb.Value")
	}

	const placeholder = "{?dns}"
	if !strings.Contains(dohPath.Template, placeholder) {
		return nil, fmt.Errorf("findDOHEndpoint: dohPath does not contain {?dns}: %s", dohPath.Template)
	}

	var u url.URL
	u.Scheme = "https"
	u.Host = host
	if port != 443 {
		u.Host = net.JoinHostPort(host, strconv.Itoa(int(port)))
	}
	u.Path = strings.Replace(dohPath.Template, placeholder, "", -1)
	return &u, nil
}

func endpointFromSVCBRecords(owner string, records []dns.RR) (*url.URL, error) {
	seen := make(map[string]struct{})
	for hop := 0; hop <= len(records); hop++ {
		key := strings.ToLower(owner)
		if _, ok := seen[key]; ok {
			return nil, fmt.Errorf("findDOHEndpoint: CNAME loop at %s", owner)
		}
		seen[key] = struct{}{}

		alias := ""
		for _, record := range records {
			cname, ok := record.(*dns.CNAME)
			if ok && strings.EqualFold(dns.Fqdn(cname.Hdr.Name), owner) {
				alias = dns.Fqdn(cname.Target)
				break
			}
		}
		if alias != "" {
			if !validSVCBName(alias) {
				return nil, fmt.Errorf("findDOHEndpoint: invalid CNAME target %q", alias)
			}
			owner = alias
			continue
		}

		var best *url.URL
		var bestPriority uint16
		var lastErr error
		for _, record := range records {
			svcb, ok := record.(*dns.SVCB)
			if !ok || !strings.EqualFold(dns.Fqdn(svcb.Hdr.Name), owner) {
				continue
			}
			endpoint, err := endpointFromSVCB(svcb, owner)
			if err != nil {
				lastErr = err
				continue
			}
			if best == nil || svcb.Priority < bestPriority {
				best = endpoint
				bestPriority = svcb.Priority
			}
		}
		if best != nil {
			return best, nil
		}
		if lastErr != nil {
			return nil, fmt.Errorf("findDOHEndpoint: no supported SVCB record for %s: %w", owner, lastErr)
		}
		return nil, fmt.Errorf("findDOHEndpoint: no supported SVCB records for %s", owner)
	}
	return nil, fmt.Errorf("findDOHEndpoint: CNAME chain is too long")
}

func FindDOHEndpoint(name string) (*url.URL, error) {
	lookup := dns.Fqdn("_dns." + name)

	svcbQry, err := QueryWithType(lookup, dns.TypeSVCB)
	if err != nil {
		return nil, fmt.Errorf("findDOHEndpoint: failed to construct query for %s: %w", lookup, err)
	}

	answer, err := SendDOHQuery(DefaultDOHResolver, svcbQry)
	if err != nil {
		return nil, fmt.Errorf("findDOHEndpoint: no answer for svcb query for %s: %w", lookup, err)
	}
	if len(answer.Answer) < 1 {
		spew.Dump(answer)
		return nil, fmt.Errorf("findDOHEndpoint: no answer section for %s", lookup)
	}

	return endpointFromSVCBRecords(lookup, answer.Answer)
}
