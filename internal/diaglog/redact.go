package diaglog

import (
	"net/url"
	"regexp"
)

const redacted = "[REDACTED]"

// The rules run in order: credentials inside URLs go before the query is
// dropped, and the query before the named parameters, which then catch
// those outside URLs, such as a cookie's.
var redactions = []struct {
	pattern *regexp.Regexp
	replace string
}{
	{regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^\s/@"'<>]+@`), "${1}" + redacted + "@"},
	{regexp.MustCompile(`(https?://[^\s?#"'<>]+)[?#][^\s"'<>]*`), "${1}"},
	{regexp.MustCompile(`(?i)\b(cookie|set-cookie|authorization|proxy-authorization|x-app-token|x-app-device|x-api-key)(\s*[:=]\s*)[^\r\n]*`), "${1}${2}" + redacted},
	{regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]+`), "Bearer " + redacted},
	{regexp.MustCompile(`(?i)"(token|refresh_?token|access_?token|sessid|uid|username|password|api_?key|cookie|authorization)"(\s*:\s*)"[^"]*"`), `"${1}"${2}"` + redacted + `"`},
	{regexp.MustCompile(`(?i)\b(token|refresh_?token|access_?token|sessid|uid|username|password|passwd|api_?key|auth_key|sign)=[^&\s"';,]*`), "${1}=" + redacted},
	{regexp.MustCompile(`\bphc_[A-Za-z0-9_-]+`), "phc_" + redacted},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{8,}`), "sk-" + redacted},
}

// Redact removes credentials and URL queries from s. Callers keep secrets
// and private text out of their messages in the first place; Redact also
// runs again over everything that is exported or sent.
func Redact(s string) string {
	for _, r := range redactions {
		s = r.pattern.ReplaceAllString(s, r.replace)
	}
	return s
}

// URL is raw reduced to its scheme, host and path, as log lines name a
// request.
func URL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return Redact(raw)
	}
	return URLOf(u)
}

func URLOf(u *url.URL) string {
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String()
}
