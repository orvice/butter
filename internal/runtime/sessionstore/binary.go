package sessionstore

import (
	"maps"
	"slices"
	"strings"

	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// InlineLimit is the largest binary part, such as an image, that is kept in its event
// like text. Larger ones count for the storage of the workspace.
const InlineLimit = 16 << 10

// notSaved stands in for an image that the storage had no room for.
const notSaved = "[image not saved: the storage of this workspace is full]"

// BinaryPart is the data of a part of an event that is larger than InlineLimit.
type BinaryPart struct {
	// Part is the index of the content part.
	Part int
	// ResponsePart is the index within that part's function response, or nil for
	// the data of the part itself.
	ResponsePart *int
	MIMEType     string
	Data         []byte
}

// Detach returns evt without the data of its large binary parts, and those parts. It
// does not change evt.
func Detach(evt *session.Event) (*session.Event, []BinaryPart) {
	if evt.Content == nil {
		return evt, nil
	}
	var large []BinaryPart
	parts := slices.Clone(evt.Content.Parts)
	for i, part := range parts {
		if part == nil {
			continue
		}
		if d := part.InlineData; d != nil && len(d.Data) > InlineLimit {
			large = append(large, BinaryPart{Part: i, MIMEType: d.MIMEType, Data: d.Data})
			p, bare := *part, *d
			bare.Data = nil
			p.InlineData = &bare
			parts[i], part = &p, &p
		}
		if part.FunctionResponse == nil {
			continue
		}
		var response []*genai.FunctionResponsePart
		for j, rp := range part.FunctionResponse.Parts {
			if rp == nil || rp.InlineData == nil || len(rp.InlineData.Data) <= InlineLimit {
				continue
			}
			if response == nil {
				response = slices.Clone(part.FunctionResponse.Parts)
			}
			large = append(large, BinaryPart{Part: i, ResponsePart: &j, MIMEType: rp.InlineData.MIMEType, Data: rp.InlineData.Data})
			p, bare := *rp, *rp.InlineData
			bare.Data = nil
			p.InlineData = &bare
			response[j] = &p
		}
		if response != nil {
			p, r := *part, *part.FunctionResponse
			r.Parts = response
			p.FunctionResponse = &r
			parts[i] = &p
		}
	}
	if len(large) == 0 {
		return evt, nil
	}
	stored, content := *evt, *evt.Content
	content.Parts = parts
	stored.Content = &content
	return &stored, large
}

// Generated reports whether the images of evt are from a model or a tool. They are not
// stored when the storage is full, since otherwise messages without any would go on
// filling it. Those of a user were checked before the run, and are always stored.
func Generated(evt *session.Event) bool { return evt.Author != "user" }

// NotSaved replaces large, which Detach took out of evt, by a note. evt is what Detach
// returned.
func NotSaved(evt *session.Event, large []BinaryPart) {
	parts := evt.Content.Parts
	// ADK takes the output of a workflow's node from the text of such an event when a
	// paused workflow goes on. The note is no part of that.
	if node := evt.NodeInfo; node != nil && node.MessageAsOutput && evt.Output == nil && evt.Content.Role == genai.RoleModel {
		var output strings.Builder
		for _, part := range parts {
			if part != nil && !part.Thought {
				output.WriteString(part.Text)
			}
		}
		evt.Output = output.String()
	}
	for _, b := range large {
		if b.ResponsePart == nil {
			parts[b.Part] = &genai.Part{Text: notSaved, Thought: parts[b.Part].Thought}
			continue
		}
		response := parts[b.Part].FunctionResponse
		response.Parts[*b.ResponsePart] = nil
		if response.Response = maps.Clone(response.Response); response.Response == nil {
			response.Response = map[string]any{}
		}
		response.Response["image_not_saved"] = notSaved
	}
	for _, b := range large {
		if b.ResponsePart != nil {
			response := parts[b.Part].FunctionResponse
			response.Parts = slices.DeleteFunc(response.Parts, func(p *genai.FunctionResponsePart) bool { return p == nil })
		}
	}
}
