package live

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"

	"app/internal/diaglog"
)

// loggedQuery lists the query parameters a log line keeps: those that say
// which list, page or sort a request asked for. IDs of posts and users and
// what the user typed stay out.
var loggedQuery = []string{"page", "type", "sort", "listType", "feedType", "pageType", "fromFeedAuthor"}

// logResponse records each API request: failures at the default level,
// every request at the debug level, and its time in the performance log.
func logResponse(r coolapk.ResponseInfo) {
	if errors.Is(r.Err, context.Canceled) {
		diaglog.Debugf("api: %s %s canceled after %dms", r.Method, r.Path, r.Duration.Milliseconds())
		return
	}
	failed := r.Err != nil
	diaglog.ObserveNamed("api", r.Path, r.Duration, !failed)
	if !failed && !diaglog.Default().DebugEnabled() {
		return
	}
	line := fmt.Sprintf("api: %s %s%s HTTP %d", r.Method, r.Path, queryOf(r.Query), r.StatusCode)
	if r.Status != 0 || r.Error != 0 || r.Message != "" {
		line += fmt.Sprintf(" status=%d error=%d message=%q", r.Status, r.Error, r.Message)
	}
	line += fmt.Sprintf(" in %dms", r.Duration.Milliseconds())
	if failed {
		diaglog.Warnf("%s: %v", line, r.Err)
		return
	}
	diaglog.Debugf("%s", line)
}

func queryOf(q url.Values) string {
	var parts []string
	if route := diaglog.PageRoute(q.Get("url")); route != "" {
		parts = append(parts, "route="+route)
	}
	for _, key := range loggedQuery {
		if v := q.Get(key); v != "" {
			parts = append(parts, key+"="+v)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return " {" + strings.Join(parts, " ") + "}"
}
