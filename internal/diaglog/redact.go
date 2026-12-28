package diaglog

import (
	"net/url"
	"regexp"
	"strings"
)

const redacted = "[REDACTED]"

// The rules run in order: credentials inside URLs go before the query is
// dropped, and the query before the named parameters, which then catch
// those outside URLs, such as a cookie's.
var redactions = []struct {
	contains string // Literal required for a match, to skip scans of large logs.
	pattern  *regexp.Regexp
	replace  string
}{
	{"@", regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^\s/@"'<>]+@`), "${1}" + redacted + "@"},
	{"http", regexp.MustCompile(`(https?://[^\s?#"'<>]+)[?#][^\s"'<>]*`), "${1}"},
	{"", regexp.MustCompile(`(?i)\b(cookie|set-cookie|authorization|proxy-authorization|x-app-token|x-app-device|x-api-key)(\s*[:=]\s*)[^\r\n]*`), "${1}${2}" + redacted},
	{"", regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]+`), "Bearer " + redacted},
	{`"`, regexp.MustCompile(`(?im)"(token|refresh_?token|access_?token|sessid|uid|username|password|api_?key|cookie|authorization)"(\s*:\s*)"(?:[^"\\\r\n]|\\[^\r\n])*(?:"|\\?\r?$)`), `"${1}"${2}"` + redacted + `"`},
	{"=", regexp.MustCompile(`(?i)\b(token|refresh_?token|access_?token|sessid|uid|username|password|passwd|api_?key|auth_key|sign)=[^&\s"';,]*`), "${1}=" + redacted},
	{"phc_", regexp.MustCompile(`\bphc_[A-Za-z0-9_-]+`), "phc_" + redacted},
	{"sk-", regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{8,}`), "sk-" + redacted},
}

// Older logs can still be present when an updated app exports a report.
const logField = `(?:[^\n]|\n    )*`

var oldPageQuery = regexp.MustCompile(`(api: (?:GET|POST) \S+) \{(?:url|title)=` + logField)
var oldList = regexp.MustCompile(`(?m)(^|(?:INFO |DEBUG|WARN |ERROR) )list ` + logField)
var oldSlowLists = regexp.MustCompile(`(list\[n=[0-9]+ [^\]\n]*?) slowest=` + logField)
var followTarget = regexp.MustCompile(`(local follows: (?:topic|user|product)) ` + logField + `( \(follow=)`)
var transferAddress = regexp.MustCompile(`((?:draft transfer: |http: (?:TLS handshake error from|panic serving) )[^\r\n]*?)(?:(?:[0-9]+\.){3}[0-9]+|\[[^\]\r\n]+\]):[0-9]+[^\r\n]*`)
var importFailure = regexp.MustCompile(`(notice: 导入失败：)` + logField)

// Redact removes credentials and URL queries from s. Callers keep secrets
// and private text out of their messages in the first place; Redact also
// runs again over everything that is exported or sent.
func Redact(s string) string {
	if strings.Contains(s, " {url=") || strings.Contains(s, " {title=") {
		s = oldPageQuery.ReplaceAllString(s, "${1} "+redacted)
	}
	if strings.Contains(s, "list ") {
		s = oldList.ReplaceAllString(s, "${1}list "+redacted)
	}
	if strings.Contains(s, "list[n=") {
		s = oldSlowLists.ReplaceAllString(s, "${1}]")
	}
	if strings.Contains(s, "notice: 导入失败：") {
		s = importFailure.ReplaceAllString(s, "${1}"+redacted)
	}
	if strings.Contains(s, "local follows:") {
		s = followTarget.ReplaceAllString(s, "${1}${2}")
	}
	if strings.Contains(s, "draft transfer:") || strings.Contains(s, "TLS handshake error from") || strings.Contains(s, "panic serving") {
		s = transferAddress.ReplaceAllString(s, "${1}"+redacted)
	}
	for _, r := range redactions {
		if strings.Contains(s, r.contains) && r.pattern.MatchString(s) {
			s = r.pattern.ReplaceAllString(s, r.replace)
		}
	}
	return s
}

var pageCode = regexp.MustCompile(`^(?:V[0-9]+|IOS)_[A-Z0-9_]+$`)
var listPath = regexp.MustCompile(`^/[a-zA-Z0-9_]+/[a-zA-Z0-9_]+List$`)

// PageRoute identifies a server list without its title, search terms or filters.
func PageRoute(raw string) string {
	path, query, _ := strings.Cut(strings.TrimPrefix(raw, "#"), "?")
	if path == "/page" {
		values, _ := url.ParseQuery(query)
		path, _, _ = strings.Cut(strings.TrimPrefix(values.Get("url"), "#"), "?")
	}
	if pageCode.MatchString(path) || listPath.MatchString(path) {
		return path
	}
	return ""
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
