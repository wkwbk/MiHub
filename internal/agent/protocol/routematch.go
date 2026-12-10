package protocol

import (
	"net"
	"strconv"
	"strings"
)

// MatchDomainSuffix reports whether lowercase host equals suffix or is a subdomain of suffix.
func MatchDomainSuffix(host, suffix string) bool {
	s := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(suffix), "."))
	if s == "" {
		return false
	}
	return host == s || strings.HasSuffix(host, "."+s)
}

// MatchPortExpr matches a comma-separated port expression (e.g. "80,443,1000-2000" or "1000:2000").
func MatchPortExpr(expr string, port int) bool {
	for _, part := range strings.Split(expr, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		sep := ""
		if strings.Contains(p, "-") {
			sep = "-"
		} else if strings.Contains(p, ":") {
			sep = ":"
		}
		if sep != "" {
			bounds := strings.SplitN(p, sep, 2)
			s, err1 := strconv.Atoi(strings.TrimSpace(bounds[0]))
			e, err2 := strconv.Atoi(strings.TrimSpace(bounds[1]))
			if err1 == nil && err2 == nil && port >= s && port <= e {
				return true
			}
		} else if single, err := strconv.Atoi(p); err == nil && port == single {
			return true
		}
	}
	return false
}

// MatchPortListAndRanges matches a port against explicit single ports and "start:end" / "start-end" range expressions.
func MatchPortListAndRanges(singlePorts []int, portRanges []string, port int) bool {
	for _, p := range singlePorts {
		if port == p {
			return true
		}
	}
	for _, pr := range portRanges {
		if MatchPortExpr(pr, port) {
			return true
		}
	}
	return false
}

// MatchCIDROrIP reports whether ip matches an exact IP literal or CIDR prefix.
func MatchCIDROrIP(pat string, ip net.IP) bool {
	trimmed := strings.TrimSpace(pat)
	if trimmed == "" || ip == nil {
		return false
	}
	if _, cidr, err := net.ParseCIDR(trimmed); err == nil {
		return cidr.Contains(ip)
	}
	if targetIP := net.ParseIP(trimmed); targetIP != nil {
		return targetIP.Equal(ip)
	}
	return false
}
