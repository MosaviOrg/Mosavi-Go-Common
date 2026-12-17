package slack

// splitMessage splits s into pieces of n runes
//
// Behavior:
//   - s is empty: returns an empty slice (the caller should check and skip sending)
//   - n <= 0: returns [s] (no splitting, sent as a whole)
//   - len(rune(s)) <= n: returns [s]
//   - otherwise: splits every n runes (so that multi-byte characters are never cut in the middle)
//
// Splitting works on runes rather than bytes so that Chinese text / emoji in mrkdwn are not cut apart;
// Slack's per-block limit is counted in characters (runes)
func splitMessage(s string, n int) []string {
	if s == "" {
		return []string{}
	}
	if n <= 0 {
		return []string{s}
	}
	runes := []rune(s)
	if len(runes) <= n {
		return []string{s}
	}
	chunks := make([]string, 0, (len(runes)+n-1)/n)
	for i := 0; i < len(runes); i += n {
		end := i + n
		if end > len(runes) {
			end = len(runes)
		}
		chunks = append(chunks, string(runes[i:end]))
	}
	return chunks
}
