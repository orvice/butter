package workstation

import (
	"context"
	"encoding/base64"
	"encoding/json"
	v1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"slices"
	"strings"
)

// Filter options use the same source choice and retention as List/Get. They
// never call discovery or expose a principal from a hidden observation.
func (s *Service) FilterPage(ctx context.Context, w string, q Query, dimension, search, page string, limit int) ([]*v1.WorkStationFilterOption, string, error) {
	if !slices.Contains([]string{"provider", "scope", "project", "status", "assignee"}, dimension) || len(search) > 256 {
		return nil, "", ErrInvalid
	}
	if q.Kind == "" {
		q.Kind = "ISSUE"
	}
	if !slices.Contains([]string{"ISSUE", "PULL_REQUEST", "MERGE_REQUEST", "ALL"}, q.Kind) {
		return nil, "", ErrInvalid
	}
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > 100 {
		return nil, "", ErrInvalid
	}
	q.Status = "all"
	q.Limit = limit
	fp := fingerprint(w, q) + "/" + dimension + "/" + search
	if q.Kind == "ALL" {
		q.Kind = ""
	}
	after := ""
	if page != "" {
		if len(page) > 4096 {
			return nil, "", ErrInvalid
		}
		b, e := base64.RawURLEncoding.DecodeString(page)
		var c struct{ Fingerprint, ID string }
		if e != nil || json.Unmarshal(b, &c) != nil || c.Fingerprint != fp {
			return nil, "", ErrInvalid
		}
		after = c.ID
	}
	var err error
	q.Now, err = s.Repo.Now(ctx)
	if err != nil {
		return nil, "", err
	}
	if err = s.allowedSources(ctx, w, &q); err != nil {
		return nil, "", err
	}
	options, err := s.Repo.Facets(ctx, w, q, dimension, search, after, limit+1)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(options) > limit {
		options = options[:limit]
		b, _ := json.Marshal(struct{ Fingerprint, ID string }{fp, options[len(options)-1].Id})
		next = base64.RawURLEncoding.EncodeToString(b)
	}
	return options, next, nil
}

// ProjectOptions is the reference for the filter options of every backend.
func ProjectOptions(items []*v1.WorkStationItem, dimension, search, after string, limit int) []*v1.WorkStationFilterOption {
	var options []*v1.WorkStationFilterOption
	add := func(id, name string) {
		options = append(options, &v1.WorkStationFilterOption{Id: id, Name: name})
	}
	for _, item := range items {
		switch dimension {
		case "provider":
			add(item.Provider, item.Provider)
		case "scope":
			add(item.ScopeId, item.ScopeName)
		case "project":
			add(item.ProjectId, item.ProjectName)
		case "status":
			add(item.Status, item.Status)
		case "assignee":
			for _, a := range item.Assignees {
				add(a, a)
			}
		}
	}
	return SelectOptions(options, search, after, limit)
}

// SelectOptions returns the options after an ID that match search, one per ID,
// in the order of their IDs. Of several names the first in order counts.
func SelectOptions(options []*v1.WorkStationFilterOption, search, after string, limit int) []*v1.WorkStationFilterOption {
	search = strings.ToLower(search)
	values := map[string]string{}
	for _, o := range options {
		if o.Id == "" || o.Id <= after || !strings.Contains(strings.ToLower(o.Id+" "+o.Name), search) {
			continue
		}
		if old, ok := values[o.Id]; !ok || o.Name < old {
			values[o.Id] = o.Name
		}
	}
	out := []*v1.WorkStationFilterOption{}
	for id, name := range values {
		out = append(out, &v1.WorkStationFilterOption{Id: id, Name: name})
	}
	slices.SortFunc(out, func(a, b *v1.WorkStationFilterOption) int { return strings.Compare(a.Id, b.Id) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
