//go:build android

package core

import (
	"regexp"
	"strings"
)

const redactedToken = "[…]"

// quotedLogValue matches values that were logged with %q.
var quotedLogValue = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// allowedLogTokens matches the words that are kept when redacting. Everything
// else is redacted, so that unexpected kinds of user data are too.
var allowedLogTokens = []*regexp.Regexp{
	// Words: "failed", "connection,".
	regexp.MustCompile(`^[A-Za-z]{1,24}[,.;:!?)]*$`),
	// Words in parentheses: "(timeout".
	regexp.MustCompile(`^[(\[][A-Za-z]{1,24}[,.;:!?)\]]*$`),
	// Module prefixes and setting keys: "intel/filterlists:", "filter/blockOnMobile:".
	regexp.MustCompile(`^[a-z][A-Za-z]{0,23}(/[a-z][A-Za-z]{0,31}){0,3}:?$`),
	// Small numbers and decimals.
	regexp.MustCompile(`^\d{1,6}[,.;:)]*$`),
	regexp.MustCompile(`^\d{1,6}\.\d{1,6}$`),
	// Versions, but not IPv4 addresses: "v1.2.3-beta".
	regexp.MustCompile(`^v?\d{1,4}\.\d{1,4}(\.\d{1,6})?(-[A-Za-z]{1,12}(\.\d{1,4})?)?$`),
	// Times and dates.
	regexp.MustCompile(`^\d{2}:\d{2}:\d{2}(\.\d{1,6})?$`),
	regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`),
	// Durations.
	regexp.MustCompile(`^\d{1,6}(\.\d{1,6})?(ns|µs|us|ms|s|m|h)(\d{1,6}(\.\d{1,6})?(ns|µs|us|ms|s|m|h))*[,.]?$`),
	// Punctuation.
	regexp.MustCompile(`^[\p{P}\p{S}]{1,4}$`),
	regexp.MustCompile(`^` + regexp.QuoteMeta(redactedToken) + `[,.;:)]*$`),
}

func allowedLogToken(token string) bool {
	for _, re := range allowedLogTokens {
		if re.MatchString(token) {
			return true
		}
	}
	return false
}

// RedactLogLine redacts everything in a log line that could be user data.
func RedactLogLine(line string) string {
	return redactForReport(line)
}

// redactForReport only keeps allowed words of a log line and collapses
// consecutive redacted ones.
func redactForReport(line string) string {
	fields := strings.Fields(quotedLogValue.ReplaceAllString(line, redactedToken))
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		token := field
		if !allowedLogToken(token) {
			token = redactedToken
		}
		if token == redactedToken && len(out) > 0 && out[len(out)-1] == redactedToken {
			continue
		}
		out = append(out, token)
	}
	return strings.Join(out, " ")
}
