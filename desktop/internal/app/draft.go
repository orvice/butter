//go:build darwin

package app

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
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
	note    *ui.Signal[*note]
	// answers are those to questions and forms, by the question's ID.
	answers map[string]*answer
}

// note says what became of something that was not sent, above the composer.
type note struct {
	text string
	// turn is offered to be put back, or to be sent again if it may have
	// arrived.
	turn    *chat.Turn
	unknown bool
}

// answer is one that is being written.
type answer struct {
	values map[string]*ui.Signal[string]
	errors map[string]*ui.Signal[string]
	note   *ui.Signal[string]
}

func newDraft() *draft {
	return &draft{
		text:     ui.NewSignal(""),
		pictures: ui.NewSignalFunc[[]*attachment](nil, slices.Equal[[]*attachment]),
		reading:  ui.NewSignal(0),
		note:     ui.NewSignal[*note](nil),
		answers:  map[string]*answer{},
	}
}

// draft returns what is written under key.
func (a *App) draft(key string) *draft {
	d, ok := a.drafts[key]
	if !ok {
		d = newDraft()
		a.drafts[key] = d
	}
	return d
}

func (d *draft) answer(question string) *answer {
	w, ok := d.answers[question]
	if !ok {
		w = &answer{values: map[string]*ui.Signal[string]{}, errors: map[string]*ui.Signal[string]{}, note: ui.NewSignal("")}
		d.answers[question] = w
	}
	return w
}

func signalOf(m map[string]*ui.Signal[string], key string) *ui.Signal[string] {
	sig, ok := m[key]
	if !ok {
		sig = ui.NewSignal("")
		m[key] = sig
	}
	return sig
}

func (d *draft) blank() bool {
	return strings.TrimSpace(d.text.Peek()) == "" && len(d.pictures.Peek()) == 0
}

// returned takes back a turn that did not run.
func (d *draft) returned(a *App, turn chat.Turn, why error) {
	var e *chat.SendError
	unknown := errors.As(why, &e) && e.Unknown
	if turn.Answer != nil {
		w := d.answer(turn.Answer.QuestionID)
		w.note.Set(sendMessage(why))
		if turn.Answer.Form == nil {
			if text := signalOf(w.values, ""); text.Peek() == "" {
				text.Set(turn.Text)
			}
		} else if e != nil {
			for name, text := range e.Fields {
				signalOf(w.errors, name).Set(fieldMessage(text))
			}
		}
		if unknown {
			// Only what has the same name is safe to be sent again.
			d.note.Set(&note{text: sendMessage(why), turn: &turn, unknown: true})
			w.note.Set("")
		}
		return
	}
	n := &note{text: sendMessage(why), turn: &turn, unknown: unknown}
	if !unknown && d.blank() {
		d.restore(a, turn)
		n.turn = nil
	}
	d.note.Set(n)
}

// restore puts turn into the composer, in place of what is there.
func (d *draft) restore(a *App, turn chat.Turn) {
	d.text.Set(turn.Text)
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
			at  *attachment
			err error
		}
		var got []result
		for _, src := range sources {
			data, err := src.read()
			var img chat.Image
			if err == nil {
				img, err = checkPicture(data)
			}
			if err != nil {
				got = append(got, result{err: fmt.Errorf("%s：%w", src.name, err)})
				continue
			}
			got = append(got, result{at: a.attach(src.name, img)})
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
					problems = append(problems, r.err.Error())
				case len(pics) >= chat.MaxImages:
					dropped++
				case total+len(r.at.image.Data) > chat.MaxTurnBytes:
					problems = append(problems, r.at.name+"：图片合计超过 20 MB，没有添加")
				default:
					pics = append(pics, r.at)
					total += len(r.at.image.Data)
				}
			}
			if dropped > 0 {
				problems = append(problems, fmt.Sprintf("一条消息最多 %d 张图片，其余 %d 张没有添加", chat.MaxImages, dropped))
			}
			d.pictures.Set(pics)
			if len(problems) > 0 {
				d.note.Set(&note{text: strings.Join(problems, "\n")})
			} else if n := d.note.Peek(); n != nil && n.turn == nil {
				d.note.Set(nil)
			}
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

// paste adds the pictures of the clipboard, and reports false if there are
// none, so that its text is pasted.
func (d *draft) paste(a *App, cb ui.Clipboard, text string) bool {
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
		return "服务器没有确认这条消息，它可能已经送达，也可能没有。“再发一次”不会让 Agent 重复执行。"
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
