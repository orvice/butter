package a2ui

import (
	"strings"
	"unicode/utf8"
)

// Form is the question a form answers.
type Form struct {
	InterruptID string `json:"interruptId"`
	// Token and Revision prove to the server that the answer is for what
	// the user saw.
	Token    string  `json:"token"`
	Revision int     `json:"revision"`
	Title    string  `json:"title"`
	Question string  `json:"question"`
	Fields   []Field `json:"fields"`
}

// The types of a Field.
const (
	FieldText   = "text"
	FieldChoice = "single_choice"
)

// Field is one input of a form.
type Field struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Hint     string `json:"hint"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	// MaxLength is how many characters a text may have.
	MaxLength int      `json:"maxLength"`
	Options   []Option `json:"options"`
}

// Option is one of the answers to a choice.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// CanFill reports whether this client knows every kind of input in f.
func (f *Form) CanFill() bool {
	for _, field := range f.Fields {
		if field.Type != FieldText && field.Type != FieldChoice {
			return false
		}
	}
	return len(f.Fields) > 0 && f.Token != "" && f.InterruptID != ""
}

// Problem is what is wrong with a value.
type Problem int

const (
	// Missing is a required value that is empty.
	Missing Problem = iota + 1
	// TooLong is a text with more characters than MaxLength.
	TooLong
	// NotAnOption is a choice that the field does not offer.
	NotAnOption
)

// Clean is value as the server will take it.
func (f *Field) Clean(value string) string {
	if f.Type == FieldText {
		return strings.TrimSpace(value)
	}
	return value
}

// Check returns what the server would refuse about value, or 0.
func (f *Field) Check(value string) Problem {
	value = f.Clean(value)
	switch {
	case value == "" && f.Required:
		return Missing
	case value == "":
		return 0
	case f.Type == FieldText && f.MaxLength > 0 && utf8.RuneCountInString(value) > f.MaxLength:
		return TooLong
	case f.Type == FieldChoice && f.option(value) == nil:
		return NotAnOption
	}
	return 0
}

func (f *Field) option(value string) *Option {
	for i := range f.Options {
		if f.Options[i].Value == value {
			return &f.Options[i]
		}
	}
	return nil
}

// Readable is an answer as the server shows it in the history.
func (f *Form) Readable(values map[string]string) string {
	lines := []string{f.Title}
	for i := range f.Fields {
		field := &f.Fields[i]
		value := field.Clean(values[field.Name])
		if value == "" {
			value = "—"
		} else if o := field.option(value); field.Type == FieldChoice && o != nil {
			value = o.Label
		}
		lines = append(lines, field.Label+": "+value)
	}
	return strings.Join(lines, "\n")
}
