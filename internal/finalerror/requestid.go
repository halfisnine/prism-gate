package finalerror

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/jsonfield"
)

// WithRequestID decorates only the final client-facing error, after classification
// and rule resolution. Passthrough still describes the rule decision; the source
// evidence is unchanged. Unknown fields and numeric lexemes remain byte-for-byte.
func WithRequestID(p domain.Protocol, body, id string) string {
	if id == "" || !NativeError(p, body) {
		return body
	}
	raw := []byte(body)
	node, offset := raw, 0
	if start, end, ok := jsonfield.FieldSpan(node, "error"); ok {
		node, offset = node[start:end], start
	} else if start, end, ok := jsonfield.FieldSpan(node, "response"); ok {
		if childStart, childEnd, ok := jsonfield.FieldSpan(node[start:end], "error"); ok {
			node, offset = node[start+childStart:start+childEnd], start+childStart
		}
	}
	_, end, ok := jsonfield.FieldSpan(node, "message")
	if !ok {
		return body
	}
	type edit struct {
		start, end int
		value      string
	}
	suffix, _ := json.Marshal("（请求编号：" + id + "）")
	edits := []edit{{offset + end - 1, offset + end - 1, string(suffix[1 : len(suffix)-1])}}
	encodedID, _ := json.Marshal(id)
	// Update every occurrence, including escaped keys, so a provider's request_id
	// can never be mistaken for our log ID by either first- or last-key readers.
	i, found := jsonfield.Skip(raw, 0)+1, false
	for {
		i = jsonfield.Skip(raw, i)
		if raw[i] == '}' {
			break
		}
		keyEnd := jsonfield.EndString(raw, i)
		var key string
		_ = json.Unmarshal(raw[i:keyEnd], &key)
		i = jsonfield.Skip(raw, jsonfield.Skip(raw, keyEnd)+1)
		valueEnd := jsonfield.EndValue(raw, i)
		if key == "request_id" {
			edits = append(edits, edit{i, valueEnd, string(encodedID)})
			found = true
		}
		i = jsonfield.Skip(raw, valueEnd)
		if raw[i] == '}' {
			break
		}
		i++
	}
	if !found {
		edits = append(edits, edit{i, i, `,"request_id":` + string(encodedID)})
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var out strings.Builder
	out.Grow(len(body) + len(suffix) + len(encodedID) + 32)
	written := 0
	for _, e := range edits {
		out.WriteString(body[written:e.start])
		out.WriteString(e.value)
		written = e.end
	}
	out.WriteString(body[written:])
	return out.String()
}
