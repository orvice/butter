package redact

import (
	"bytes"
	"encoding/json/jsontext"
	"regexp"
	"strings"
	"unicode/utf8"
)

// secretNames are parts of the names of fields that hold secrets, in lower case
// and without separators.
var secretNames = []string{
	"password", "passwd", "passphrase", "passcode", "pwd", "secret", "token", "apikey", "accesskey", "privatekey",
	"signingkey", "encryptionkey", "credential", "authorization", "bearer", "cookie", "sessionid",
}

// maxNested is how deep JSON inside strings is looked into.
const maxNested = 2

// slack is how much of a string beyond the limit is searched for secrets, in case
// so many are found that later text moves up.
const slack = 64 << 10

// openKey is a private key that was cut off.
var openKey = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*$`)

// JSON returns the JSON value raw as compact text without its secrets, cut to at
// most limit bytes, and reports whether it was cut. The value of a field whose
// name says that it is secret goes as a whole. What Text finds goes from every
// other string. Raw that is not JSON leaves nothing but a note.
func JSON(raw []byte, limit int) (text string, truncated bool) {
	w := &writer{limit: limit}
	dec := jsontext.NewDecoder(bytes.NewReader(raw), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	if err := w.value(dec, 0); err != nil && !w.full() {
		return "[NOT JSON]", false
	}
	return w.text(), w.full()
}

// writer collects a little more than limit bytes and then stops the work.
type writer struct {
	buf   bytes.Buffer
	limit int
}

func (w *writer) full() bool { return w.buf.Len() > w.limit }

func (w *writer) text() string {
	out := w.buf.Bytes()
	if len(out) <= w.limit {
		return string(out)
	}
	cut := w.limit
	for cut > 0 && !utf8.RuneStart(out[cut]) {
		cut--
	}
	return string(out[:cut])
}

func (w *writer) string(s string) {
	quoted, _ := jsontext.AppendQuote(nil, strings.ToValidUTF8(s, "\uFFFD"))
	w.buf.Write(quoted)
}

func (w *writer) value(dec *jsontext.Decoder, nested int) error {
	tok, err := dec.ReadToken()
	if err != nil {
		return err
	}
	switch tok.Kind() {
	case '{', '[':
		open := tok.Kind()
		closing := jsontext.Kind('}')
		if open == '[' {
			closing = ']'
		}
		w.buf.WriteByte(byte(open))
		for i := 0; dec.PeekKind() != closing; i++ {
			if w.full() {
				return nil
			}
			if i > 0 {
				w.buf.WriteByte(',')
			}
			if open == '{' {
				name, err := dec.ReadToken()
				if err != nil {
					return err
				}
				field := name.String()
				w.string(field)
				w.buf.WriteByte(':')
				if isSecret(field, dec.PeekKind()) {
					if err := dec.SkipValue(); err != nil {
						return err
					}
					w.string(redacted)
					continue
				}
			}
			if err := w.value(dec, nested); err != nil {
				return err
			}
		}
		if w.full() {
			return nil
		}
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		w.buf.WriteByte(byte(closing))
	case '"':
		w.string(w.clean(tok.String(), nested))
	default:
		w.buf.WriteString(tok.String())
	}
	return nil
}

// clean removes secrets from a string, which may itself be JSON.
func (w *writer) clean(s string, nested int) string {
	if trimmed := strings.TrimSpace(s); nested < maxNested && (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) {
		inner := &writer{limit: w.limit + slack}
		dec := jsontext.NewDecoder(strings.NewReader(trimmed), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
		if err := inner.value(dec, nested+1); err == nil && (inner.full() || strings.TrimSpace(trimmed[dec.InputOffset():]) == "") {
			return inner.text()
		}
	}
	window := w.limit + slack
	if len(s) <= window {
		return Text(s)
	}
	// Only the beginning is kept, and searching all of it would take seconds. The
	// last word may be half a secret, which has no known shape.
	s = s[:window]
	if i := strings.LastIndexAny(s, " \t\r\n\"',;"); i > w.limit {
		s = s[:i]
	}
	return Text(openKey.ReplaceAllString(Text(s), redacted))
}

// isSecret reports whether a field of this name holds a secret. A number named
// after tokens counts them, as in max_tokens.
func isSecret(name string, kind jsontext.Kind) bool {
	plain := strings.Map(func(r rune) rune {
		if strings.ContainsRune("-_. ", r) {
			return -1
		}
		return r
	}, strings.ToLower(name))
	if plain == "pass" {
		return true
	}
	for _, part := range secretNames {
		if strings.Contains(plain, part) {
			return part != "token" || kind != '0'
		}
	}
	return false
}
