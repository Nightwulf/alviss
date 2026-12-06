package transport

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// environmentProxy returns the proxy function for the environment variables
// HTTP_PROXY, HTTPS_PROXY and NO_PROXY, in upper or lower case, read through
// getenv at every request (HTTP-015). Requests to localhost and loopback
// addresses never use a proxy. NO_PROXY lists hosts, domains (matching their
// subdomains, with or without leading dot), IP addresses and CIDR ranges,
// each optionally with port; "*" disables the proxy.
func environmentProxy(getenv func(string) string) func(*http.Request) (*url.URL, error) {
	lookup := func(name string) string {
		if value := getenv(name); value != "" {
			return value
		}
		return getenv(strings.ToLower(name))
	}
	return func(request *http.Request) (*url.URL, error) {
		name := "HTTP_PROXY"
		if request.URL.Scheme == "https" {
			name = "HTTPS_PROXY"
		}
		address := strings.TrimSpace(lookup(name))
		host := strings.ToLower(request.URL.Hostname())
		if address == "" || host == "localhost" || isLoopback(host) || excluded(lookup("NO_PROXY"), host, request.URL.Port()) {
			return nil, nil
		}
		if !strings.Contains(address, "://") {
			address = "http://" + address
		}
		return url.Parse(address)
	}
}

func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// excluded reports whether the list of NO_PROXY excludes host with port.
func excluded(list, host, port string) bool {
	ip := net.ParseIP(host)
	for _, entry := range strings.Split(strings.ToLower(list), ",") {
		entry = strings.TrimSpace(entry)
		if entry == "*" {
			return true
		}
		if _, network, err := net.ParseCIDR(entry); err == nil {
			if ip != nil && network.Contains(ip) {
				return true
			}
			continue
		}
		if entryHost, entryPort, err := net.SplitHostPort(entry); err == nil {
			if entryPort != port {
				continue
			}
			entry = entryHost
		}
		entry = strings.TrimPrefix(entry, ".")
		if entry != "" && (host == entry || strings.HasSuffix(host, "."+entry)) {
			return true
		}
	}
	return false
}
