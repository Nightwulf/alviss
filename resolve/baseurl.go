package resolve

import (
	"net/netip"
	"net/url"
	"regexp"
	"strings"

	"nightwulf.org/alviss/i18n"
)

// schemePrefix matches a scheme followed by an authority, such as
// "https://". A value like "localhost:8080" thus has no scheme.
var schemePrefix = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*)://`)

// localSuffixes are the endings of host names that are local hosts
// (glossary: local host).
var localSuffixes = []string{".localhost", ".local", ".lan", ".home.arpa"}

// IsLocalHost reports whether host normally serves without TLS (glossary:
// local host). host may carry an IPv6 address in brackets with a zone
// encoded as %25.
func IsLocalHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if unescaped, err := url.PathUnescape(host); err == nil {
		host = unescaped
	}
	if address, err := netip.ParseAddr(host); err == nil {
		address = address.Unmap()
		// The glossary counts only IPv6 link-local addresses as local.
		return address.IsLoopback() || address.IsPrivate() || address.Is6() && address.IsLinkLocalUnicast()
	}
	if host == "localhost" {
		return true
	}
	for _, suffix := range localSuffixes {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

// CompleteBaseURL prefixes a base URL without scheme with http:// for a local
// host and with https:// otherwise (ENV-015). Values that are empty, have a
// scheme, start with a template expression or name no valid host are
// returned unchanged.
func CompleteBaseURL(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.HasPrefix(trimmed, "{{") || schemePrefix.MatchString(trimmed) {
		return text
	}
	host := hostOf(trimmed)
	switch {
	case !validHost(host):
		return text
	case IsLocalHost(host):
		return "http://" + trimmed
	default:
		return "https://" + trimmed
	}
}

// BaseURLProblem describes why the base URL text is invalid, or returns ""
// if it is valid or starts with a template expression, which is checked
// only after resolution (ENV-016, ENV-017).
func BaseURLProblem(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.HasPrefix(trimmed, "{{") {
		return ""
	}
	match := schemePrefix.FindStringSubmatch(trimmed)
	switch {
	case match != nil && isHTTPScheme(match[1]):
		return ""
	case match == nil && !validHost(hostOf(trimmed)):
		return i18n.Tr("The base URL needs a host such as api.example.org, localhost or an IP address.")
	}
	return i18n.Tr("The base URL must start with http:// or https://.")
}

// validHost reports whether host is an IP address in brackets or not, or a
// host name of at least two non-empty labels such as example.org, or
// localhost. A single name such as "foo" is no valid host.
func validHost(host string) bool {
	host = strings.TrimSuffix(host, ".")
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
		if unescaped, err := url.PathUnescape(host); err == nil {
			host = unescaped
		}
		_, err := netip.ParseAddr(host)
		return err == nil
	}
	if _, err := netip.ParseAddr(host); err == nil || strings.EqualFold(host, "localhost") {
		return true
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" {
			return false
		}
	}
	return true
}

// IsHTTPURL reports whether address is an absolute http or https URL
// (HTTP-024).
func IsHTTPURL(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && isHTTPScheme(parsed.Scheme) && parsed.Host != ""
}

func isHTTPScheme(scheme string) bool {
	scheme = strings.ToLower(scheme)
	return scheme == "http" || scheme == "https"
}

// hostOf returns the host of a URL without scheme: the text before the path,
// query or fragment, without user information and port. An IPv6 address
// keeps its brackets.
func hostOf(text string) string {
	if end := strings.IndexAny(text, "/?#"); end >= 0 {
		text = text[:end]
	}
	if at := strings.LastIndex(text, "@"); at >= 0 {
		text = text[at+1:]
	}
	if strings.HasPrefix(text, "[") {
		if end := strings.Index(text, "]"); end >= 0 {
			return text[:end+1]
		}
		return text
	}
	if colon := strings.LastIndex(text, ":"); colon >= 0 {
		text = text[:colon]
	}
	return text
}
