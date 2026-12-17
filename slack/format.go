// Package slack provides a Slack webhook notification client
//
// Design notes:
//
//   - low-level API: only SendData / SendMessage are exposed; high-level text wrapping belongs to the caller
//
//   - automatic chunking: 3000 characters by default; can be turned off with WithChunkSize(0)
//
//   - two Formats: FormatBlocks (default; Block Kit, one section block per chunk) / FormatText (plain top-level text field)
//
//   - error handling: network errors + abnormal business Codes both return a non-nil error (nothing is silently swallowed)
package slack

// Format decides the shape of the Slack webhook request body
type Format int

const (
	// FormatBlocks uses Block Kit (section + mrkdwn); the default
	FormatBlocks Format = iota

	// FormatText uses the top-level text field (plain text)
	FormatText
)

// blockKitPayload is the request body structure for FormatBlocks
type blockKitPayload struct {
	Blocks []block `json:"blocks"`
}

type block struct {
	Type string    `json:"type"`
	Text blockText `json:"text"`
}

type blockText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// textPayload is the request body structure for FormatText
type textPayload struct {
	Text string `json:"text"`
}

// buildPayload builds the payload of one request from Format + the already-split chunks
//
// Behavior:
//   - FormatBlocks: one section block per chunk, forming the blocks array
//   - FormatText: multiple chunks are joined with newlines into a single text field
func buildPayload(format Format, chunks []string) any {
	switch format {
	case FormatText:
		return textPayload{Text: joinChunks(chunks)}
	default:
		blocks := make([]block, len(chunks))
		for i, c := range chunks {
			blocks[i] = block{
				Type: "section",
				Text: blockText{Type: "mrkdwn", Text: c},
			}
		}
		return blockKitPayload{Blocks: blocks}
	}
}

// joinChunks joins chunks with newlines
func joinChunks(chunks []string) string {
	if len(chunks) == 0 {
		return ""
	}
	if len(chunks) == 1 {
		return chunks[0]
	}
	total := len(chunks) - 1
	for _, c := range chunks {
		total += len(c)
	}
	out := make([]byte, 0, total)
	for i, c := range chunks {
		if i > 0 {
			out = append(out, '\n')
		}
		out = append(out, c...)
	}
	return string(out)
}
