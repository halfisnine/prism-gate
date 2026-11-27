// Package jsonfield indexes selected JSON fields without retaining unknown values.
package jsonfield

import (
	"bytes"
	"encoding/json"
)

func Space(b byte) bool { return b == ' ' || b == '\n' || b == '\r' || b == '\t' }
func Skip(raw []byte, i int) int {
	for i < len(raw) && Space(raw[i]) {
		i++
	}
	return i
}
func EndString(raw []byte, start int) int {
	for i := start + 1; i < len(raw); i++ {
		if raw[i] == '\\' {
			i++
			continue
		}
		if raw[i] == '"' {
			return i + 1
		}
	}
	return len(raw)
}
func EndValue(raw []byte, start int) int {
	if raw[start] == '"' {
		return EndString(raw, start)
	}
	if raw[start] == '{' || raw[start] == '[' {
		depth := 1
		for i := start + 1; i < len(raw); i++ {
			switch raw[i] {
			case '"':
				i = EndString(raw, i) - 1
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return i + 1
				}
			}
		}
		return len(raw)
	}
	i := start
	for i < len(raw) && raw[i] != ',' && raw[i] != '}' && raw[i] != ']' && !Space(raw[i]) {
		i++
	}
	return i
}

// Field requires complete json.Valid input. Duplicate selected fields are rejected.
func Field(raw []byte, name string) ([]byte, bool) {
	i := Skip(raw, 0)
	if i >= len(raw) || raw[i] != '{' {
		return nil, false
	}
	i++
	var found []byte
	for {
		i = Skip(raw, i)
		if raw[i] == '}' {
			break
		}
		end := EndString(raw, i)
		key := raw[i:end]
		match := len(key) == len(name)+2 && bytes.Equal(key[1:len(key)-1], []byte(name))
		if !match && len(key) <= len(name)*6+2 && bytes.IndexByte(key, '\\') >= 0 {
			var decoded string
			_ = json.Unmarshal(key, &decoded)
			match = decoded == name
		}
		i = Skip(raw, end)
		i = Skip(raw, i+1)
		end = EndValue(raw, i)
		if match {
			if found != nil {
				return nil, false
			}
			found = raw[i:end]
		}
		i = Skip(raw, end)
		if raw[i] == '}' {
			break
		}
		i++
	}
	return found, found != nil
}
