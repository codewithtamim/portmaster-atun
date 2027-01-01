//go:build android

package filterlists

import (
	"regexp"
	"sort"
)

var securityWords = regexp.MustCompile(`(?i)\b(malware|malicious|phishing)\b`)

// mixedWords matches list sources that also block ads or trackers. These contain
// popular domains, so the unbreak list must still be able to override them.
var mixedWords = regexp.MustCompile(`(?i)\b(ads?|adverts?|advertis\w*|trackers?|tracking|analytics|telemetry|anti-adblock)\b`)

// ResolveSecurityListIDs returns the source IDs of categoryIDs and of all
// sources that only block malware or phishing.
func ResolveSecurityListIDs(categoryIDs []string) ([]string, error) {
	ids, err := ResolveListIDs(categoryIDs)
	if err != nil {
		return nil, err
	}
	index, err := getListIndexFromCache()
	if err != nil {
		return nil, err
	}
	return appendSecuritySources(ids, index), nil
}

func appendSecuritySources(ids []string, index *ListIndexFile) []string {
	index.RLock()
	defer index.RUnlock()

	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		set[id] = struct{}{}
	}
	for _, source := range index.Sources {
		text := source.Name + " " + source.Description
		if securityWords.MatchString(text) && !mixedWords.MatchString(text) {
			set[source.ID] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
