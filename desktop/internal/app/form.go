//go:build darwin

package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go.orx.me/apps/butter/desktop/internal/a2ui"
	"go.orx.me/apps/butter/desktop/internal/chat"
	"go.orx.me/apps/butter/desktop/internal/live"
	"go.orx.me/apps/butter/desktop/internal/transcript"
)

// What is written in a form or an answer is in the draft and not in its
// row, which is made anew each time it scrolls into view.

func (v *conversation) busy() bool { return v.phase.Get() != live.Idle }

// viewQuestion asks for a text.
func (v *conversation) viewQuestion(r transcript.Row) {
	v.viewAsk("Agent 在等待回答", r.Text, r.ID)
}

// viewAsk shows question and takes a text as the answer to it.
func (v *conversation) viewAsk(title, question, id string) {
	w := v.draft.answer(id)
	text := signalOf(w.values, "")
	answer := func() {
		if v.phase.Peek() != live.Idle {
			return
		}
		if strings.TrimSpace(text.Peek()) == "" {
			w.note.Set("请先写下回答")
			return
		}
		w.note.Set("")
		if v.start(chat.Turn{RunID: uuid.New().String(), Text: text.Peek(), Answer: &chat.Answer{QuestionID: id}}) {
			text.Set("")
			v.focusComposer() // this field goes
		}
	}
	ui.Column().Style(box, s.Gap(8)).Children(func() {
		ui.Text(title).Style(s.FontWeight(s.Semibold))
		ui.Text(question)
		w.words = ui.TextArea(text).Lines(1, 6).Placeholder("写下回答").OnTextKey(sendKey(answer)).ReadOnly(v.busy).
			OnPaste(func(text string) bool { return refuseLongLine(text, w.note) })
		w.inputs[""] = w.words.Label("回答："+clip(question, 80)).Style(s.MinHeight(0), s.Width(s.Fill))
		v.viewAnswerNote(w)
		ui.Row().Children(func() {
			ui.Button("回答").Label("提交回答：" + clip(question, 80)).Disabled(v.busy).OnClick(answer)
		})
	})
}

func (v *conversation) viewAnswerNote(w *answer) {
	ui.Show(func() bool { return w.note.Get() != "" }, func() {
		ui.Text(w.note).Style(s.FontSize(12), s.TextColor(s.Palette.Danger)).Role(ui.RoleAlert)
	})
}

// viewForm shows an open form. It is made of what the server says about its
// fields, and not of the surface's components, which say the same.
func (v *conversation) viewForm(sf *a2ui.Surface) {
	f := sf.Form
	if sf.Err != nil || !f.CanFill() {
		// The server takes a text instead, and the fallback says what of.
		question := sf.Fallback
		if question == "" {
			question = f.Question
		}
		v.viewAsk("这个表单无法显示，可以用文字回答", question, f.InterruptID)
		return
	}
	w := v.draft.answer(f.InterruptID)
	submit := func() {
		if v.phase.Peek() == live.Idle {
			v.submit(sf, w)
		}
	}
	title := f.Title
	if title == "" {
		title = "表单"
	}
	form := ui.Column().Style(box, s.Gap(12)).Children(func() {
		ui.Text(title).Style(s.FontWeight(s.Semibold))
		if f.Question != "" && f.Question != f.Title {
			ui.Text(f.Question)
		}
		for i := range f.Fields {
			w.inputs[f.Fields[i].Name] = v.viewField(&f.Fields[i], w, submit)
		}
		v.viewAnswerNote(w)
		ui.Row().Children(func() {
			ui.PrimaryButton("提交").Label("提交" + title).OnClick(submit)
		})
	})
	form.Disabled(v.busy).Role(ui.RoleForm).Label(title)
}

func (v *conversation) viewField(f *a2ui.Field, w *answer, submit func()) (input ui.Element) {
	value, problem := signalOf(w.values, f.Name), signalOf(w.errors, f.Name)
	// What is corrected is not wrong any more.
	onChange(value.Get, func(string) { problem.Set("") })
	label := f.Label
	if f.Required {
		label += "（必填）"
	}
	field := ui.Field(label, func() {
		switch {
		case f.Type == a2ui.FieldChoice && len(f.Options) <= 6:
			input = ui.RadioGroup(func() {
				for _, o := range f.Options {
					ui.Radio(value, o.Value, o.Label)
				}
				if !f.Required {
					ui.Radio(value, "", "不选")
				}
			})
		case f.Type == a2ui.FieldChoice:
			var values []string
			if !f.Required {
				values = append(values, "")
			}
			for _, o := range f.Options {
				values = append(values, o.Value)
			}
			input = ui.SelectNamed(value, values, func(v string) string {
				if i := slices.IndexFunc(f.Options, func(o a2ui.Option) bool { return o.Value == v }); i >= 0 {
					return f.Options[i].Label
				}
				return "请选择"
			})
		case f.MaxLength > 0 && f.MaxLength <= 200:
			input = ui.TextInput(value).OnSubmit(submit).Element
		default:
			input = ui.TextArea(value).Lines(2, 8).
				OnPaste(func(text string) bool { return refuseLongLine(text, problem) }).Style(s.MinHeight(0))
		}
	})
	field.Description(f.Hint)
	field.Error(func() string {
		if p := problem.Get(); p != "" {
			return p
		}
		// Said while writing: how many are too many is hard to see.
		if f.Check(value.Get()) == a2ui.TooLong {
			return fieldProblem(f, a2ui.TooLong, value.Get())
		}
		return ""
	})
	return input
}

func fieldProblem(f *a2ui.Field, p a2ui.Problem, value string) string {
	switch p {
	case a2ui.Missing:
		if f.Type == a2ui.FieldChoice {
			return "请选择一项"
		}
		return "必填"
	case a2ui.TooLong:
		return fmt.Sprintf("最多 %d 个字符，现在有 %d 个", f.MaxLength, utf8.RuneCountInString(f.Clean(value)))
	case a2ui.NotAnOption:
		return "请选择其中一项"
	}
	return ""
}

// submit checks the form as the server will, and sends it.
func (v *conversation) submit(sf *a2ui.Surface, w *answer) {
	f := sf.Form
	values := map[string]string{}
	wrong := false
	for i := range f.Fields {
		field := &f.Fields[i]
		value := signalOf(w.values, field.Name).Peek()
		values[field.Name] = value
		problem := field.Check(value)
		signalOf(w.errors, field.Name).Set(fieldProblem(field, problem, value))
		wrong = wrong || problem != 0
	}
	if wrong {
		w.note.Set("请先修改标出的内容")
		w.focus(&chat.Answer{Form: f})
		return
	}
	w.note.Set("")
	if v.start(chat.Turn{RunID: uuid.New().String(), Answer: &chat.Answer{
		QuestionID: f.InterruptID, SurfaceID: sf.ID, Form: f, Values: values,
	}}) {
		v.focusComposer() // the form goes
	}
}
