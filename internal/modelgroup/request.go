package modelgroup

import (
	"maps"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

// CloneRequestForMember deep-copies req for a member attempt.
// The caller's req is never mutated; CacheConfig is cleared per contract.
func CloneRequestForMember(src *model.LLMRequest, modelName string) *model.LLMRequest {
	if src == nil {
		return nil
	}
	dst := &model.LLMRequest{
		Model:                    modelName,
		Contents:                 cloneContents(src.Contents),
		Config:                   cloneGenerateConfig(src.Config),
		Tools:                    maps.Clone(src.Tools),
		PreviousPromptTokenCount: src.PreviousPromptTokenCount,
		CacheMetadata:            cloneCacheMetadata(src.CacheMetadata),
	}
	return dst
}

func cloneContents(in []*genai.Content) []*genai.Content {
	if in == nil {
		return nil
	}
	out := make([]*genai.Content, len(in))
	for i, c := range in {
		out[i] = cloneContent(c)
	}
	return out
}

func cloneContent(c *genai.Content) *genai.Content {
	if c == nil {
		return nil
	}
	parts := make([]*genai.Part, len(c.Parts))
	for i, p := range c.Parts {
		if p == nil {
			continue
		}
		cp := *p
		if p.InlineData != nil {
			blob := *p.InlineData
			if p.InlineData.Data != nil {
				blob.Data = append([]byte(nil), p.InlineData.Data...)
			}
			cp.InlineData = &blob
		}
		if p.FunctionCall != nil {
			fc := *p.FunctionCall
			cp.FunctionCall = &fc
		}
		if p.FunctionResponse != nil {
			fr := *p.FunctionResponse
			cp.FunctionResponse = &fr
		}
		if p.FileData != nil {
			fd := *p.FileData
			cp.FileData = &fd
		}
		parts[i] = &cp
	}
	return &genai.Content{Role: c.Role, Parts: parts}
}

func cloneGenerateConfig(cfg *genai.GenerateContentConfig) *genai.GenerateContentConfig {
	if cfg == nil {
		return nil
	}
	cp := *cfg
	if cfg.Tools != nil {
		cp.Tools = append([]*genai.Tool(nil), cfg.Tools...)
	}
	if cfg.SafetySettings != nil {
		cp.SafetySettings = append([]*genai.SafetySetting(nil), cfg.SafetySettings...)
	}
	if cfg.Labels != nil {
		cp.Labels = maps.Clone(cfg.Labels)
	}
	return &cp
}

func cloneCacheMetadata(m *model.CacheMetadata) *model.CacheMetadata {
	if m == nil {
		return nil
	}
	cp := *m
	return &cp
}
