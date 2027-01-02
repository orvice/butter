//go:build darwin

package app

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/chat"
	"go.orx.me/apps/butter/desktop/internal/live"
)

// draft is what the user has written in one conversation and not sent. It
// outlives the view: App keeps it until the user signs out.
type draft struct {
	text     *ui.Signal[string]
	pictures *ui.Signal[[]*attachment]
	// reading is how many pictures are still being read.
	reading *ui.Signal[int]
	// note is what is wrong, or why a turn is in the composer again.
	note *ui.Signal[string]
	// returned are the turns that came back and are not in the composer.
	returned *ui.Signal[[]*returned]
	// answers are those to questions and forms, by the question's ID.
	answers map[string]*answer
	// questions are those that were open when the conversation was shown last.
	questions []string
	// input is where the text is written while it is shown.
	input *ui.TextAreaElement
	// fresh is set as long as the server has not listed the conversation.
	fresh *fresh
}

// fresh is a conversation that the server does not have, or not yet. It has
// to keep its ID: the server knows a turn that is sent again by it.
type fresh struct {
	thread chat.Thread
	// sent is when its first turn was sent, zero before. From then on it is
	// in the list.
	sent time.Time
	// flying is whether a turn is on its way, and begun whether one was
	// taken.
	flying, begun bool
}

// returned is a turn that did not run, or may not have run. It goes only
// when the user says so, or once it turns out to have arrived.
type returned struct {
	turn chat.Turn
	why  string
}

// unknown reports whether the turn may have arrived.
func (r *returned) unknown() bool { return r.turn.Before != nil }

// inDoubt are the turns that may have arrived.
func (d *draft) inDoubt() []chat.Turn {
	var out []chat.Turn
	for _, r := range d.returned.Get() {
		if r.unknown() {
			out = append(out, r.turn)
		}
	}
	return out
}

// answer is one that is being written.
type answer struct {
	values map[string]*ui.Signal[string]
	errors map[string]*ui.Signal[string]
	note   *ui.Signal[string]
	// inputs are where it is written, by field, as they were shown last.
	inputs map[string]ui.Element
	// words is that of an answer in words.
	words *ui.TextAreaElement
}

func newDraft() *draft {
	return &draft{
		text:     ui.NewSignal(""),
		pictures: ui.NewSignalFunc[[]*attachment](nil, slices.Equal[[]*attachment]),
		reading:  ui.NewSignal(0),
		note:     ui.NewSignal(""),
		returned: ui.NewSignalFunc[[]*returned](nil, slices.Equal[[]*returned]),
		answers:  map[string]*answer{},
	}
}

func (d *draft) answer(question string) *answer {
	w, ok := d.answers[question]
	if !ok {
		w = &answer{values: map[string]*ui.Signal[string]{}, errors: map[string]*ui.Signal[string]{}, note: ui.NewSignal(""), inputs: map[string]ui.Element{}}
		d.answers[question] = w
	}
	return w
}

// restore puts text into an answer in words, in place of what is there.
func (w *answer) restore(text string) {
	if w.words != nil && w.words.Valid() {
		w.words.ReplaceText(0, math.MaxInt, text)
		return
	}
	signalOf(w.values, "").Set(text)
}

// focus gives the focus to the first field that is wrong, or else to the
// first one.
func (w *answer) focus(a *chat.Answer) {
	name := "" // that of an answer in words
	if a.Form != nil {
		for i := len(a.Form.Fields) - 1; i >= 0; i-- {
			if f := a.Form.Fields[i].Name; i == 0 && name == "" || signalOf(w.errors, f).Peek() != "" {
				name = f
			}
		}
	}
	if input := w.inputs[name]; input.Valid() {
		input.Focus()
	}
}

func signalOf(m map[string]*ui.Signal[string], key string) *ui.Signal[string] {
	sig, ok := m[key]
	if !ok {
		sig = ui.NewSignal("")
		m[key] = sig
	}
	return sig
}

// blank reports whether nothing is written. What an input method composes is
// not in the text yet.
func (d *draft) blank() bool {
	return strings.TrimSpace(d.text.Peek()) == "" && len(d.pictures.Peek()) == 0 && !composing(d.input)
}

func composing(input *ui.TextAreaElement) bool {
	return input != nil && input.Valid() && input.Composing()
}

// hidden lets go of where v showed the draft, which holds on to all of v:
// its pictures too. App keeps the draft.
func (d *draft) hidden(v *conversation) {
	if d.input != v.composer {
		return // another one shows it by now
	}
	d.input = nil
	for _, w := range d.answers {
		w.words = nil
		clear(w.inputs)
	}
}

// empty reports whether there is nothing at all to lose.
func (d *draft) empty() bool {
	return d.blank() && len(d.returned.Peek()) == 0 && d.reading.Peek() == 0
}

// answering reports whether something is written for a question that is
// open. What was for another has no place any more.
func (d *draft) answering() bool {
	for _, id := range d.questions {
		w := d.answers[id]
		if w == nil {
			continue
		}
		if composing(w.words) {
			return true
		}
		for _, value := range w.values {
			if strings.TrimSpace(value.Peek()) != "" {
				return true
			}
		}
	}
	return false
}

// takeBack takes back a turn that did not run.
func (d *draft) takeBack(a *App, turn chat.Turn, why error) {
	r := &returned{turn: turn, why: sendMessage(why)}
	if r.unknown() {
		d.keep(r)
		return
	}
	if turn.Answer == nil {
		if d.blank() {
			d.restore(a, turn)
			d.note.Set(r.why)
			return
		}
		d.keep(r)
		return
	}
	var e *chat.SendError
	_ = errors.As(why, &e)
	w := d.answer(turn.Answer.QuestionID)
	if e != nil && (e.Code == "form_answered" || e.Code == "form_unknown") {
		d.note.Set(sendMessage(why)) // the form is not there any more
	} else {
		w.note.Set(sendMessage(why))
	}
	if turn.Answer.Form == nil {
		if signalOf(w.values, "").Peek() != "" || composing(w.words) {
			w.note.Set("") // the reason goes with the text
			d.keep(r)
			return
		}
		w.restore(turn.Text)
	} else if e != nil {
		for name, text := range e.Fields {
			signalOf(w.errors, name).Set(fieldMessage(text))
		}
	}
}

// keep adds r, in place of an earlier one of the same turn.
func (d *draft) keep(r *returned) {
	d.drop(r.turn.RunID)
	d.returned.Set(append(slices.Clone(d.returned.Peek()), r))
}

func (d *draft) drop(runID string) {
	d.returned.Set(slices.DeleteFunc(slices.Clone(d.returned.Peek()), func(r *returned) bool { return r.turn.RunID == runID }))
}

// restore puts turn into the composer, in place of what is there.
func (d *draft) restore(a *App, turn chat.Turn) {
	if d.input != nil && d.input.Valid() {
		d.input.ReplaceText(0, math.MaxInt, turn.Text) // the caret goes to its end
	} else {
		d.text.Set(turn.Text)
	}
	var pics []*attachment
	for i, img := range turn.Images {
		pics = append(pics, a.attach(fmt.Sprintf("图片 %d", i+1), img))
	}
	d.pictures.Set(pics)
}

// --- Pictures -----------------------------------------------------------------

// attachment is a picture in the composer.
type attachment struct {
	id    string
	name  string
	image chat.Image
	// thumb is nil until it is decoded.
	thumb *ui.Signal[ui.ImageSource]
}

// thumbSide is the longer side of a decoded thumbnail, which is shown at
// half of it or less.
const thumbSide = 192

// attach makes an attachment of img and decodes its thumbnail.
func (a *App) attach(name string, img chat.Image) *attachment {
	at := &attachment{id: uuid.New().String(), name: name, image: img, thumb: ui.NewSignal[ui.ImageSource](nil)}
	go func() {
		if thumb, err := decode(img.Data, thumbSide); err == nil {
			a.update(func() { at.thumb.Set(thumb) })
		}
	}()
	return at
}

// source is a picture that the user wants to add.
type source struct {
	name string
	read func() ([]byte, error)
}

func fileSource(path string) source {
	return source{filepath.Base(path), func() ([]byte, error) { return readPicture(path) }}
}

var (
	errTooLarge   = errors.New("超过 10 MB，没有添加")
	errNotPicture = errors.New("不是支持的图片；可以添加 PNG、JPEG、GIF 和 WebP")
	errNotRead    = errors.New("无法读取")
)

// readPicture reads no more of a file than a picture may have.
func readPicture(path string) ([]byte, error) {
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return nil, errNotRead
	case !info.Mode().IsRegular():
		return nil, errNotPicture
	case info.Size() > chat.MaxImageBytes:
		return nil, errTooLarge
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errNotRead
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, chat.MaxImageBytes+1))
	if err != nil {
		return nil, errNotRead
	}
	return data, nil
}

// checkPicture says what data is. Its bytes count, not its name.
func checkPicture(data []byte) (chat.Image, error) {
	if len(data) > chat.MaxImageBytes {
		return chat.Image{}, errTooLarge
	}
	switch t := http.DetectContentType(data); t {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return chat.Image{MIMEType: t, Data: data}, nil
	}
	return chat.Image{}, errNotPicture
}

// add reads the pictures and puts those that can be sent into the draft.
func (d *draft) add(a *App, sources ...source) {
	// More cannot be sent, and a folder can have thousands.
	dropped := 0
	if limit := 2 * chat.MaxImages; len(sources) > limit {
		dropped = len(sources) - limit
		sources = sources[:limit]
	}
	d.reading.Update(func(n int) int { return n + 1 })
	go func() {
		type result struct {
			name string
			img  chat.Image
			err  error
		}
		var got []result
		for _, src := range sources {
			r := result{name: src.name}
			var data []byte
			if data, r.err = src.read(); r.err == nil {
				r.img, r.err = checkPicture(data)
			}
			got = append(got, r)
		}
		a.update(func() {
			d.reading.Update(func(n int) int { return n - 1 })
			pics := slices.Clone(d.pictures.Peek())
			total := 0
			for _, p := range pics {
				total += len(p.image.Data)
			}
			var problems []string
			for _, r := range got {
				switch {
				case r.err != nil:
					problems = append(problems, r.name+"："+r.err.Error())
				case len(pics) >= chat.MaxImages:
					dropped++
				case total+len(r.img.Data) > chat.MaxTurnBytes:
					problems = append(problems, r.name+"：图片合计超过 20 MB，没有添加")
				default:
					pics = append(pics, a.attach(r.name, r.img))
					total += len(r.img.Data)
				}
			}
			if dropped > 0 {
				problems = append(problems, fmt.Sprintf("一条消息最多 %d 张图片，其余 %d 张没有添加", chat.MaxImages, dropped))
			}
			d.pictures.Set(pics)
			d.note.Set(strings.Join(problems, "\n"))
		})
	}()
}

func (d *draft) remove(at *attachment) {
	d.pictures.Set(slices.DeleteFunc(slices.Clone(d.pictures.Peek()), func(p *attachment) bool { return p == at }))
}

// pickPictures asks for files. It waits for the answer.
func (a *App) pickPictures() ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: a.win, Multiple: true, Title: "选择图片",
		Filters: []mygo.FileFilter{{Name: "图片", Extensions: []string{"png", "jpg", "jpeg", "gif", "webp"}}},
	})
}

// maxLine is how long a line may be that is pasted, in bytes. MyGo lays a
// line out in a time that grows with the square of its length, at every key:
// this much takes half a second, and twice as much two.
const maxLine = 50_000

// refuseLongLine reports whether text has such a line, and says so in note.
func refuseLongLine(text string, note *ui.Signal[string]) bool {
	for line := range strings.Lines(text) {
		if len(line) > maxLine {
			note.Set("没有粘贴：其中有一行太长，会让窗口停住。请先把它分成几行。")
			return true
		}
	}
	return false
}

// paste adds the pictures of the clipboard, and reports false if there are
// none, so that its text is pasted.
func (d *draft) paste(a *App, cb ui.Clipboard, text string) bool {
	if refuseLongLine(text, d.note) {
		return true
	}
	formats := cb.Formats()
	// Files first: the Finder adds their names as text.
	if slices.Contains(formats, transfer.FileList) {
		if paths, err := cb.Data(transfer.FileList).Files(); err == nil && len(paths) > 0 {
			d.add(a, fileSources(paths)...)
			return true
		}
	}
	// Text goes before a picture of it, which office programs add.
	if text == "" && slices.Contains(formats, transfer.PNG) {
		data, err := cb.Data(transfer.PNG).Read(transfer.PNG)
		if err == nil && len(data) > 0 {
			d.add(a, source{"粘贴的图片", func() ([]byte, error) { return data, nil }})
			return true
		}
	}
	return false
}

func fileSources(paths []string) []source {
	var out []source
	for _, p := range paths {
		out = append(out, fileSource(p))
	}
	return out
}

// --- What went wrong ----------------------------------------------------------

var (
	limitAtOnce  = regexp.MustCompile(`at most (\d+) agent runs at the same time`)
	limitPerDay  = regexp.MustCompile(`at most (\d+) agent runs in 24 hours`)
	limitStorage = regexp.MustCompile(`at most (\S+ \S+) of storage.*; (\S+ \S+) are in use`)
)

// sendMessage is why a turn did not run.
func sendMessage(why error) string {
	var limit *live.Limit
	if errors.As(why, &limit) {
		const ask = "需要更多时请联系管理员。"
		if m := limitAtOnce.FindStringSubmatch(limit.Text); m != nil {
			return "没有开始：同时运行的 Agent 已达上限（" + m[1] + " 个）。等其中一个结束后再发送，" + ask
		}
		if m := limitPerDay.FindStringSubmatch(limit.Text); m != nil {
			return "没有开始：24 小时内的运行次数已达上限（" + m[1] + " 次）。" + ask
		}
		if m := limitStorage.FindStringSubmatch(limit.Text); m != nil {
			return "没有开始：工作区的存储空间不够（上限 " + m[1] + "，已用 " + m[2] + "）。删除一些文件或带图片的对话后再试，" + ask
		}
		return "没有开始：已达到使用上限。" + ask
	}
	var e *chat.SendError
	if !errors.As(why, &e) {
		return "没有发送：" + message(why)
	}
	switch {
	case e.Unknown:
		return "服务器没有确认这条消息，它可能已经送达，也可能没有。点“再发一次”不会让 Agent 重复执行。"
	case e.Busy():
		return "没有发送：这个对话正在进行另一次回复，等它结束后再发送。"
	case e.Code == "thread_unbound":
		return "没有发送：这个对话太旧，不能在这里继续。请开始一个新对话。"
	case e.Code == "form_invalid":
		return "有些内容需要修改。"
	case e.Code == "form_answered":
		return "这个表单已经提交过了。"
	case e.Code == "form_stale", e.Code == "form_unknown":
		return "这个表单已经变了或失效了，请核对后重新提交。"
	case e.Status == http.StatusForbidden:
		return "没有发送：你不能在这个对话里发送消息。请开始一个新对话。"
	case e.Status == http.StatusNotFound:
		return "没有发送：这个 Agent 已删除或暂时不可用。"
	case e.Status == http.StatusRequestEntityTooLarge:
		return "没有发送：消息太大，请减少图片或文字。"
	case e.Status == http.StatusBadRequest:
		return "没有发送：服务器没有接受这条消息，请检查文字和图片。"
	}
	if authapi.Is(why, authapi.KindUnknown) {
		return "没有发送，请重试。"
	}
	return "没有发送：" + message(why)
}

var fieldTooLong = regexp.MustCompile(`at most (\d+) characters`)

// fieldMessage is what the server found wrong with a field.
func fieldMessage(text string) string {
	switch {
	case text == "required":
		return "必填"
	case text == "not one of the options":
		return "请选择其中一项"
	}
	if m := fieldTooLong.FindStringSubmatch(text); m != nil {
		return "最多 " + m[1] + " 个字符"
	}
	return "这项内容没有被接受"
}
