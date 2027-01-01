package projectconfig

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// ParseCodexMCPTOML extracts [mcp_servers.<name>] declarations (including
// [mcp_servers.<name>.env] and [mcp_servers.<name>.headers] / http_headers
// sub-tables) from a Codex config.toml payload without external dependencies.
func ParseCodexMCPTOML(data []byte) map[string]Server {
	p := &tomlScanner{src: string(data)}
	servers := map[string]Server{}

	var currentServer string
	var currentSub string // "", "env", "headers", or "ignore"

	for {
		p.skipWSAndComments()
		if p.eof() {
			break
		}
		ch := p.peek()
		if ch == '[' {
			if p.peekAt(1) == '[' {
				// Array-of-tables [[...]]; skip line and leave any mcp_servers section.
				p.skipLine()
				currentServer = ""
				currentSub = ""
				continue
			}
			p.pos++ // consume '['
			keys := p.parseKeyPath(']')
			p.skipLine()

			currentServer = ""
			currentSub = ""
			if len(keys) >= 2 && keys[0] == "mcp_servers" && keys[1] != "" {
				currentServer = keys[1]
				if len(keys) == 2 {
					currentSub = ""
				} else if len(keys) == 3 {
					switch keys[2] {
					case "env":
						currentSub = "env"
					case "headers", "http_headers":
						currentSub = "headers"
					default:
						currentSub = "ignore"
					}
				} else {
					currentSub = "ignore"
				}
			}
			continue
		}

		// Parse key = value statement.
		keys := p.parseKeyPath('=')
		p.skipInlineWS()
		if p.eof() || p.peek() != '=' {
			p.skipLine()
			continue
		}
		p.pos++ // consume '='
		p.skipInlineWS()

		if currentServer == "" || currentSub == "ignore" || len(keys) == 0 {
			p.skipValue()
			continue
		}

		srv := servers[currentServer]
		switch currentSub {
		case "":
			if len(keys) == 1 {
				switch keys[0] {
				case "command":
					if v, ok := p.parseString(); ok {
						srv.Command = v
					} else {
						p.skipValue()
					}
				case "url":
					if v, ok := p.parseString(); ok {
						srv.URL = v
					} else {
						p.skipValue()
					}
				case "type":
					if v, ok := p.parseString(); ok {
						srv.Type = v
					} else {
						p.skipValue()
					}
				case "args":
					if arr, ok := p.parseStringArray(); ok {
						srv.Args = arr
					} else {
						p.skipValue()
					}
				case "env":
					if m, ok := p.parseInlineStringMap(); ok {
						if srv.Env == nil {
							srv.Env = map[string]string{}
						}
						for k, v := range m {
							srv.Env[k] = v
						}
					} else {
						p.skipValue()
					}
				case "headers", "http_headers":
					if m, ok := p.parseInlineStringMap(); ok {
						if srv.Headers == nil {
							srv.Headers = map[string]string{}
						}
						for k, v := range m {
							srv.Headers[k] = v
						}
					} else {
						p.skipValue()
					}
				default:
					p.skipValue()
				}
			} else if len(keys) == 2 && keys[0] == "env" {
				if v, ok := p.parseString(); ok {
					if srv.Env == nil {
						srv.Env = map[string]string{}
					}
					srv.Env[keys[1]] = v
				} else {
					p.skipValue()
				}
			} else if len(keys) == 2 && (keys[0] == "headers" || keys[0] == "http_headers") {
				if v, ok := p.parseString(); ok {
					if srv.Headers == nil {
						srv.Headers = map[string]string{}
					}
					srv.Headers[keys[1]] = v
				} else {
					p.skipValue()
				}
			} else {
				p.skipValue()
			}
		case "env":
			if len(keys) == 1 {
				if v, ok := p.parseString(); ok {
					if srv.Env == nil {
						srv.Env = map[string]string{}
					}
					srv.Env[keys[0]] = v
				} else {
					p.skipValue()
				}
			} else {
				p.skipValue()
			}
		case "headers":
			if len(keys) == 1 {
				if v, ok := p.parseString(); ok {
					if srv.Headers == nil {
						srv.Headers = map[string]string{}
					}
					srv.Headers[keys[0]] = v
				} else {
					p.skipValue()
				}
			} else {
				p.skipValue()
			}
		}
		servers[currentServer] = srv
		p.skipToEndOfLine()
	}

	return servers
}

type tomlScanner struct {
	src string
	pos int
}

func (s *tomlScanner) eof() bool {
	return s.pos >= len(s.src)
}

func (s *tomlScanner) peek() byte {
	if s.pos >= len(s.src) {
		return 0
	}
	return s.src[s.pos]
}

func (s *tomlScanner) peekAt(offset int) byte {
	idx := s.pos + offset
	if idx < 0 || idx >= len(s.src) {
		return 0
	}
	return s.src[idx]
}

func (s *tomlScanner) skipInlineWS() {
	for !s.eof() {
		ch := s.src[s.pos]
		if ch == ' ' || ch == '\t' {
			s.pos++
			continue
		}
		break
	}
}

func (s *tomlScanner) skipLine() {
	for !s.eof() {
		ch := s.src[s.pos]
		s.pos++
		if ch == '\n' {
			return
		}
	}
}

func (s *tomlScanner) skipToEndOfLine() {
	s.skipInlineWS()
	if !s.eof() && s.peek() == '#' {
		s.skipLine()
		return
	}
	if !s.eof() && s.peek() == '\r' {
		s.pos++
	}
	if !s.eof() && s.peek() == '\n' {
		s.pos++
	}
}

func (s *tomlScanner) skipWSAndComments() {
	for !s.eof() {
		ch := s.src[s.pos]
		switch ch {
		case ' ', '\t', '\r', '\n':
			s.pos++
		case '#':
			s.skipLine()
		default:
			return
		}
	}
}

func (s *tomlScanner) parseKeyPath(stop byte) []string {
	var keys []string
	for !s.eof() {
		s.skipInlineWS()
		if s.eof() || s.peek() == stop || s.peek() == '\n' || s.peek() == '\r' || s.peek() == '#' {
			break
		}
		key, ok := s.parseKeyPart()
		if !ok {
			break
		}
		keys = append(keys, key)
		s.skipInlineWS()
		if !s.eof() && s.peek() == '.' {
			s.pos++
			continue
		}
		break
	}
	return keys
}

func (s *tomlScanner) parseKeyPart() (string, bool) {
	if s.eof() {
		return "", false
	}
	ch := s.peek()
	if ch == '"' || ch == '\'' {
		return s.parseString()
	}
	start := s.pos
	for !s.eof() {
		c := s.src[s.pos]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			s.pos++
			continue
		}
		break
	}
	if s.pos == start {
		return "", false
	}
	return s.src[start:s.pos], true
}

func (s *tomlScanner) parseString() (string, bool) {
	if s.eof() {
		return "", false
	}
	ch := s.peek()
	if ch == '"' {
		if s.peekAt(1) == '"' && s.peekAt(2) == '"' {
			return s.parseMultilineBasicString()
		}
		return s.parseBasicString()
	}
	if ch == '\'' {
		if s.peekAt(1) == '\'' && s.peekAt(2) == '\'' {
			return s.parseMultilineLiteralString()
		}
		return s.parseLiteralString()
	}
	return "", false
}

func (s *tomlScanner) parseBasicString() (string, bool) {
	if s.eof() || s.peek() != '"' {
		return "", false
	}
	s.pos++ // opening '"'
	var b strings.Builder
	for !s.eof() {
		ch := s.src[s.pos]
		s.pos++
		if ch == '"' {
			return b.String(), true
		}
		if ch == '\n' || ch == '\r' {
			return "", false
		}
		if ch == '\\' {
			if s.eof() {
				return "", false
			}
			esc := s.src[s.pos]
			s.pos++
			switch esc {
			case '"', '\\':
				b.WriteByte(esc)
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'u':
				if r, ok := s.parseHexRune(4); ok {
					b.WriteRune(r)
				}
			case 'U':
				if r, ok := s.parseHexRune(8); ok {
					b.WriteRune(r)
				}
			default:
				b.WriteByte(esc)
			}
			continue
		}
		b.WriteByte(ch)
	}
	return "", false
}

func (s *tomlScanner) parseMultilineBasicString() (string, bool) {
	s.pos += 3 // opening """
	if !s.eof() && s.peek() == '\r' {
		s.pos++
	}
	if !s.eof() && s.peek() == '\n' {
		s.pos++
	}
	var b strings.Builder
	for !s.eof() {
		if s.peek() == '"' && s.peekAt(1) == '"' && s.peekAt(2) == '"' {
			s.pos += 3
			return b.String(), true
		}
		ch := s.src[s.pos]
		s.pos++
		if ch == '\\' && !s.eof() {
			esc := s.src[s.pos]
			s.pos++
			switch esc {
			case '"', '\\':
				b.WriteByte(esc)
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte(esc)
			}
			continue
		}
		b.WriteByte(ch)
	}
	return "", false
}

func (s *tomlScanner) parseLiteralString() (string, bool) {
	if s.eof() || s.peek() != '\'' {
		return "", false
	}
	s.pos++ // opening '\''
	start := s.pos
	for !s.eof() {
		ch := s.src[s.pos]
		if ch == '\'' {
			val := s.src[start:s.pos]
			s.pos++
			return val, true
		}
		if ch == '\n' || ch == '\r' {
			return "", false
		}
		s.pos++
	}
	return "", false
}

func (s *tomlScanner) parseMultilineLiteralString() (string, bool) {
	s.pos += 3 // opening '''
	if !s.eof() && s.peek() == '\r' {
		s.pos++
	}
	if !s.eof() && s.peek() == '\n' {
		s.pos++
	}
	start := s.pos
	for !s.eof() {
		if s.peek() == '\'' && s.peekAt(1) == '\'' && s.peekAt(2) == '\'' {
			val := s.src[start:s.pos]
			s.pos += 3
			return val, true
		}
		s.pos++
	}
	return "", false
}

func (s *tomlScanner) parseHexRune(digits int) (rune, bool) {
	if s.pos+digits > len(s.src) {
		return 0, false
	}
	v, err := strconv.ParseUint(s.src[s.pos:s.pos+digits], 16, 32)
	if err != nil {
		return 0, false
	}
	s.pos += digits
	r := rune(v)
	if !utf8.ValidRune(r) {
		return utf8.RuneError, true
	}
	return r, true
}

func (s *tomlScanner) parseStringArray() ([]string, bool) {
	if s.eof() || s.peek() != '[' {
		return nil, false
	}
	s.pos++ // consume '['
	out := []string{}
	for {
		s.skipWSAndComments()
		if s.eof() {
			return out, true
		}
		if s.peek() == ']' {
			s.pos++
			return out, true
		}
		if str, ok := s.parseString(); ok {
			out = append(out, str)
		} else {
			s.skipValueInContainer(']')
		}
		s.skipWSAndComments()
		if !s.eof() && s.peek() == ',' {
			s.pos++
		}
	}
}

func (s *tomlScanner) parseInlineStringMap() (map[string]string, bool) {
	if s.eof() || s.peek() != '{' {
		return nil, false
	}
	s.pos++ // consume '{'
	out := map[string]string{}
	for {
		s.skipInlineWS()
		if s.eof() {
			return out, true
		}
		if s.peek() == '}' {
			s.pos++
			return out, true
		}
		if s.peek() == '\n' || s.peek() == '\r' {
			return out, true
		}
		key, ok := s.parseKeyPart()
		if !ok {
			s.skipValueInContainer('}')
			if !s.eof() && s.peek() == ',' {
				s.pos++
			}
			continue
		}
		s.skipInlineWS()
		if !s.eof() && s.peek() == '=' {
			s.pos++
		}
		s.skipInlineWS()
		if val, ok := s.parseString(); ok {
			out[key] = val
		} else {
			s.skipValueInContainer('}')
		}
		s.skipInlineWS()
		if !s.eof() && s.peek() == ',' {
			s.pos++
		}
	}
}

func (s *tomlScanner) skipValue() {
	if s.eof() {
		return
	}
	switch s.peek() {
	case '"', '\'':
		_, _ = s.parseString()
		s.skipToEndOfLine()
	case '[':
		s.skipBracketed('[', ']')
		s.skipToEndOfLine()
	case '{':
		s.skipBracketed('{', '}')
		s.skipToEndOfLine()
	default:
		s.skipLine()
	}
}

func (s *tomlScanner) skipValueInContainer(closing byte) {
	for !s.eof() {
		ch := s.peek()
		if ch == ',' || ch == closing {
			return
		}
		if ch == '"' || ch == '\'' {
			_, _ = s.parseString()
			continue
		}
		if ch == '[' {
			s.skipBracketed('[', ']')
			continue
		}
		if ch == '{' {
			s.skipBracketed('{', '}')
			continue
		}
		s.pos++
	}
}

func (s *tomlScanner) skipBracketed(open, close byte) {
	if s.eof() || s.peek() != open {
		return
	}
	depth := 0
	for !s.eof() {
		ch := s.peek()
		if ch == '"' || ch == '\'' {
			_, _ = s.parseString()
			continue
		}
		if ch == '#' {
			s.skipLine()
			continue
		}
		s.pos++
		if ch == open {
			depth++
		} else if ch == close {
			depth--
			if depth == 0 {
				return
			}
		}
	}
}
