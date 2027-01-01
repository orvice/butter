package mcpgateway

// scanner finds out from a JSON-RPC response how a call ended while the response
// passes by. It holds only a few bytes of it, however long it is, and does not
// validate: what it cannot read counts as no answer.
type scanner struct {
	depth    int
	inArray  [3]bool // whether the containers at depth 1 and 2 are arrays
	keyNext  bool    // at depth 1 and 2: the next string is a name
	inString bool
	escaped  bool
	isKey    bool

	token []byte    // the string or literal being read, cut at maxToken
	keys  [3]string // the current names at depth 1 and 2

	hasResult, hasError, isError, needsInput bool
	complete                                 bool // the top-level value has ended
}

const maxToken = 32

// outcome is what a response says about its call.
type outcome int

const (
	outcomeNone outcome = iota // no response
	outcomeSuccess
	outcomeToolError
	outcomeNeedsInput
)

func (s *scanner) outcome() outcome {
	switch {
	case !s.complete || !s.hasResult && !s.hasError:
		return outcomeNone
	case s.hasError || s.isError:
		return outcomeToolError
	case s.needsInput:
		return outcomeNeedsInput
	default:
		return outcomeSuccess
	}
}

func (s *scanner) write(data []byte) {
	for _, c := range data {
		s.next(c)
	}
}

func (s *scanner) keep(c byte) {
	if len(s.token) < maxToken {
		s.token = append(s.token, c)
	}
}

func (s *scanner) next(c byte) {
	if s.complete {
		return
	}
	if s.inString {
		switch {
		case s.escaped:
			s.escaped = false
		case c == '\\':
			s.escaped = true
		case c == '"':
			s.inString = false
			if s.isKey {
				s.keys[s.depth] = string(s.token)
			} else {
				s.value('"')
			}
			s.token = s.token[:0]
			return
		}
		s.keep(c)
		return
	}
	shallow := s.depth == 1 || s.depth == 2
	switch c {
	case '"':
		s.inString = true
		s.token = s.token[:0]
		s.isKey = shallow && !s.inArray[s.depth] && s.keyNext
	case '{', '[':
		s.value(c)
		s.depth++
		if s.depth <= 2 {
			s.inArray[s.depth] = c == '['
			s.keys[s.depth] = ""
			s.keyNext = true
		}
	case '}', ']':
		s.literal()
		s.depth--
		s.keyNext = false
		s.complete = s.depth <= 0
	case ',':
		s.literal()
		if shallow {
			s.keyNext = true
		}
	case ':':
		if shallow {
			s.keyNext = false
		}
	case ' ', '\t', '\r', '\n':
		s.literal()
	default:
		s.keep(c)
	}
}

// literal ends a number, true, false or null.
func (s *scanner) literal() {
	if len(s.token) > 0 {
		s.value(s.token[0])
		s.token = s.token[:0]
	}
}

// value is called where a value begins that is a container, and where any other
// has ended. kind is its first byte.
func (s *scanner) value(kind byte) {
	switch {
	case s.depth == 1 && !s.inArray[1]:
		switch s.keys[1] {
		case "result":
			s.hasResult = true
		case "error":
			s.hasError = s.hasError || kind != 'n'
		}
	case s.depth == 2 && !s.inArray[2] && s.keys[1] == "result":
		switch s.keys[2] {
		case "isError":
			s.isError = kind == 't'
		case "resultType":
			s.needsInput = kind == '"' && string(s.token) == "input_required"
		}
	}
}
