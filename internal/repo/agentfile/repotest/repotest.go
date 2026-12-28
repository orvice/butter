// Package repotest is a conformance suite for agentfile.Repository
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/repo/agentfile"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const defaultType = "text/plain; charset=utf-8"

// Run executes the conformance suite; factory returns a fresh, empty repository.
func Run(t *testing.T, factory func(t *testing.T) agentfile.Repository) {
	space := func(t *testing.T, r agentfile.Repository, ws, id, name string) *agentsv1.AgentFileSpace {
		t.Helper()
		s, err := r.CreateSpace(t.Context(), ws, &agentsv1.AgentFileSpace{Id: id, Name: name, Metadata: map[string]string{"k": "v"}})
		if err != nil {
			t.Fatalf("CreateSpace %s/%s: %v", ws, id, err)
		}
		return s
	}
	write := func(t *testing.T, r agentfile.Repository, ws, id, path, content string) *agentsv1.AgentFile {
		t.Helper()
		f, err := r.WriteFile(t.Context(), ws, id, path, content, "", nil)
		if err != nil {
			t.Fatalf("WriteFile %s/%s%s: %v", ws, id, path, err)
		}
		return f
	}
	read := func(t *testing.T, r agentfile.Repository, ws, id, path string, version int64, want string) *agentsv1.AgentFile {
		t.Helper()
		f, content, err := r.ReadFile(t.Context(), ws, id, path, version)
		if err != nil || content != want {
			t.Errorf("ReadFile %s/%s%s version %d = %q, %v, want %q", ws, id, path, version, content, err, want)
		}
		return f
	}
	notFound := func(t *testing.T, what string, err error) {
		t.Helper()
		if !errors.Is(err, agentfile.ErrNotFound) {
			t.Errorf("%s: %v, want ErrNotFound", what, err)
		}
	}
	paths := func(files []*agentsv1.AgentFile) []string {
		out := []string{}
		for _, f := range files {
			out = append(out, f.GetPath())
		}
		return out
	}

	t.Run("SpacesRoundTrip", func(t *testing.T) {
		r := factory(t)
		created := space(t, r, "ws", "", "Notes")
		if created.GetId() == "" || created.GetWorkspaceId() != "ws" || created.GetCreatedAt() == nil || created.GetUpdatedAt() == nil {
			t.Errorf("CreateSpace = %v", created)
		}
		if got, err := r.GetSpace(t.Context(), "ws", created.GetId()); err != nil || !proto.Equal(got, created) {
			t.Errorf("GetSpace = %v, %v, want %v", got, err, created)
		}
		change := &agentsv1.AgentFileSpace{Id: created.GetId(), Name: "Renamed", Description: "about"}
		updated, err := r.UpdateSpace(t.Context(), "ws", change)
		if err != nil {
			t.Fatalf("UpdateSpace: %v", err)
		}
		if updated.GetName() != "Renamed" || updated.GetDescription() != "about" || len(updated.GetMetadata()) != 0 ||
			!proto.Equal(updated.GetCreatedAt(), created.GetCreatedAt()) || updated.GetUpdatedAt() == nil {
			t.Errorf("UpdateSpace = %v", updated)
		}
		if got, err := r.GetSpace(t.Context(), "ws", created.GetId()); err != nil || !proto.Equal(got, updated) {
			t.Errorf("GetSpace = %v, %v, want %v", got, err, updated)
		}
	})

	t.Run("SpacesAreListedByName", func(t *testing.T) {
		r := factory(t)
		for _, name := range []string{"b", "a", "B"} {
			space(t, r, "ws", "", name)
		}
		space(t, r, "ws-2", "", "other")
		spaces, err := r.ListSpaces(t.Context(), "ws")
		if err != nil {
			t.Fatalf("ListSpaces: %v", err)
		}
		var names []string
		for _, s := range spaces {
			names = append(names, s.GetName())
		}
		if !slices.Equal(names, []string{"B", "a", "b"}) {
			t.Errorf("ListSpaces = %q", names)
		}
	})

	t.Run("AnIDIsUniqueInItsWorkspace", func(t *testing.T) {
		r := factory(t)
		space(t, r, "ws", "docs", "one")
		space(t, r, "ws-2", "docs", "two")
		if _, err := r.CreateSpace(t.Context(), "ws", &agentsv1.AgentFileSpace{Id: "docs", Name: "again"}); !errors.Is(err, agentfile.ErrAlreadyExists) {
			t.Errorf("creating it again: %v, want ErrAlreadyExists", err)
		}
		write(t, r, "ws", "docs", "/a", "one")
		write(t, r, "ws-2", "docs", "/a", "two")
		read(t, r, "ws", "docs", "/a", 0, "one")
		if err := r.DeleteSpace(t.Context(), "ws", "docs"); err != nil {
			t.Fatalf("DeleteSpace: %v", err)
		}
		read(t, r, "ws-2", "docs", "/a", 0, "two")
	})

	t.Run("EveryWriteIsAVersion", func(t *testing.T) {
		r := factory(t)
		space(t, r, "ws", "docs", "Docs")
		first, err := r.WriteFile(t.Context(), "ws", "docs", " notes/../a.md ", "one", "", map[string]string{"author": "x"})
		if err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		want := &agentsv1.AgentFile{
			Id: first.GetId(), WorkspaceId: "ws", SpaceId: "docs", Path: "/a.md", ContentType: defaultType, SizeBytes: 3, Version: 1,
			Metadata: map[string]string{"author": "x"}, CreatedAt: first.GetCreatedAt(), UpdatedAt: first.GetUpdatedAt(),
		}
		if first.GetId() == "" || first.GetCreatedAt() == nil || first.GetUpdatedAt() == nil || !proto.Equal(first, want) {
			t.Errorf("WriteFile = %v, want %v", first, want)
		}
		second, err := r.WriteFile(t.Context(), "ws", "docs", "a.md", "第二版", "text/markdown", nil)
		if err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if second.GetId() != first.GetId() || second.GetVersion() != 2 || second.GetSizeBytes() != 9 || second.GetContentType() != "text/markdown" ||
			len(second.GetMetadata()) != 0 || !proto.Equal(second.GetCreatedAt(), first.GetCreatedAt()) {
			t.Errorf("the second WriteFile = %v", second)
		}
		if got, err := r.GetFile(t.Context(), "ws", "docs", "/a.md"); err != nil || !proto.Equal(got, second) {
			t.Errorf("GetFile = %v, %v, want %v", got, err, second)
		}
		for _, version := range []int64{0, 2} {
			if f := read(t, r, "ws", "docs", "/a.md", version, "第二版"); !proto.Equal(f, second) {
				t.Errorf("ReadFile version %d = %v, want %v", version, f, second)
			}
		}
		if f := read(t, r, "ws", "docs", "/a.md", 1, "one"); f.GetVersion() != 1 || f.GetSizeBytes() != 3 || f.GetContentType() != defaultType {
			t.Errorf("ReadFile version 1 = %v", f)
		}
		_, _, err = r.ReadFile(t.Context(), "ws", "docs", "/a.md", 3)
		notFound(t, "a version to come", err)
	})

	t.Run("ConcurrentWritesAreAllKept", func(t *testing.T) {
		r := factory(t)
		space(t, r, "ws", "docs", "Docs")
		const writers = 8
		var mu sync.Mutex
		byVersion := map[int64]string{}
		var wg sync.WaitGroup
		for i := range writers {
			wg.Go(func() {
				content := fmt.Sprintf("writer %d", i)
				f, err := r.WriteFile(t.Context(), "ws", "docs", "/a", content, "", nil)
				if err != nil {
					t.Errorf("WriteFile: %v", err)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				byVersion[f.GetVersion()] = content
			})
		}
		wg.Wait()
		if len(byVersion) != writers {
			t.Errorf("%d writes got %d versions", writers, len(byVersion))
		}
		for version, content := range byVersion {
			read(t, r, "ws", "docs", "/a", version, content)
		}
		read(t, r, "ws", "docs", "/a", 0, byVersion[writers])
	})

	t.Run("FilesAreListedByPathPrefix", func(t *testing.T) {
		r := factory(t)
		space(t, r, "ws", "docs", "Docs")
		space(t, r, "ws", "other", "Other")
		write(t, r, "ws", "other", "/a/elsewhere", "")
		for _, p := range []string{"/b", "/a/x", "/a", "/a%/x", "/ab/x", "/a/B", "/a_/x"} {
			write(t, r, "ws", "docs", p, "")
		}
		for prefix, want := range map[string][]string{
			"":     {"/a", "/a%/x", "/a/B", "/a/x", "/a_/x", "/ab/x", "/b"},
			"/":    {"/a", "/a%/x", "/a/B", "/a/x", "/a_/x", "/ab/x", "/b"},
			"a/":   {"/a", "/a/B", "/a/x"},
			"/a%":  {"/a%/x"},
			"/a_":  {"/a_/x"},
			"/a/x": {"/a/x"},
			"/c":   {},
		} {
			files, err := r.ListFiles(t.Context(), "ws", "docs", prefix)
			if err != nil || !slices.Equal(paths(files), want) {
				t.Errorf("ListFiles %q = %q, %v, want %q", prefix, paths(files), err, want)
			}
		}
		files, err := r.ListFiles(t.Context(), "ws", "docs", "/a/x")
		if err != nil || len(files) != 1 {
			t.Fatalf("ListFiles = %v, %v", files, err)
		}
		if got, err := r.GetFile(t.Context(), "ws", "docs", "/a/x"); err != nil || !proto.Equal(files[0], got) {
			t.Errorf("ListFiles returned %v, GetFile %v, %v", files[0], got, err)
		}
	})

	t.Run("SearchLooksAtTheLatestVersions", func(t *testing.T) {
		r := factory(t)
		space(t, r, "ws", "docs", "Docs")
		write(t, r, "ws", "docs", "/c", strings.Repeat("中文", 50)+"Needle"+strings.Repeat("内容", 50))
		write(t, r, "ws", "docs", "/a", "a needle")
		write(t, r, "ws", "docs", "/b", "needle, once")
		write(t, r, "ws", "docs", "/b", "nothing now")
		write(t, r, "ws", "docs", "/d", "NEEDLE")
		search := func(query string, limit int) []*agentsv1.AgentFileSearchResult {
			t.Helper()
			results, err := r.SearchFiles(t.Context(), "ws", "docs", query, limit)
			if err != nil {
				t.Fatalf("SearchFiles %q: %v", query, err)
			}
			return results
		}
		found := func(results []*agentsv1.AgentFileSearchResult) []string {
			var files []*agentsv1.AgentFile
			for _, res := range results {
				files = append(files, res.GetFile())
			}
			return paths(files)
		}
		results := search(" nEEdle ", 0)
		if !slices.Equal(found(results), []string{"/a", "/c", "/d"}) {
			t.Fatalf("SearchFiles = %q", found(results))
		}
		if got := results[0].GetSnippets(); !slices.Equal(got, []string{"a needle"}) {
			t.Errorf("snippets = %q", got)
		}
		if _, err := proto.Marshal(&agentsv1.SearchAgentFilesResponse{Results: results}); err != nil {
			t.Errorf("the results cannot be sent: %v", err)
		}
		if got := found(search("needle", 2)); !slices.Equal(got, []string{"/a", "/c"}) {
			t.Errorf("SearchFiles with limit 2 = %q", got)
		}
		if got := search("  ", 0); len(got) != 0 {
			t.Errorf("SearchFiles without a query = %v", got)
		}
		_, err := r.SearchFiles(t.Context(), "ws", "none", "needle", 0)
		notFound(t, "SearchFiles in a missing space", err)
	})

	t.Run("ADeletedFileStartsOver", func(t *testing.T) {
		r := factory(t)
		space(t, r, "ws", "docs", "Docs")
		first := write(t, r, "ws", "docs", "/a", "one")
		write(t, r, "ws", "docs", "/a", "two")
		write(t, r, "ws", "docs", "/b", "kept")
		if err := r.DeleteFile(t.Context(), "ws", "docs", "a"); err != nil {
			t.Fatalf("DeleteFile: %v", err)
		}
		_, err := r.GetFile(t.Context(), "ws", "docs", "/a")
		notFound(t, "GetFile after DeleteFile", err)
		_, _, err = r.ReadFile(t.Context(), "ws", "docs", "/a", 1)
		notFound(t, "ReadFile after DeleteFile", err)
		read(t, r, "ws", "docs", "/b", 0, "kept")
		if again := write(t, r, "ws", "docs", "/a", "again"); again.GetVersion() != 1 || again.GetId() == first.GetId() {
			t.Errorf("a file written after deletion = %v", again)
		}
		_, _, err = r.ReadFile(t.Context(), "ws", "docs", "/a", 2)
		notFound(t, "a version from before the deletion", err)
	})

	t.Run("ADeletedSpaceTakesItsFilesAlong", func(t *testing.T) {
		r := factory(t)
		space(t, r, "ws", "docs", "Docs")
		write(t, r, "ws", "docs", "/a", "one")
		if err := r.DeleteSpace(t.Context(), "ws", "docs"); err != nil {
			t.Fatalf("DeleteSpace: %v", err)
		}
		space(t, r, "ws", "docs", "Docs")
		if files, err := r.ListFiles(t.Context(), "ws", "docs", ""); err != nil || len(files) != 0 {
			t.Errorf("ListFiles in a space created again = %v, %v", files, err)
		}
	})

	t.Run("MissingSpacesAndFiles", func(t *testing.T) {
		r := factory(t)
		space(t, r, "ws", "docs", "Docs")
		write(t, r, "ws", "docs", "/a", "one")
		for _, where := range [][2]string{{"ws", "none"}, {"ws-2", "docs"}} {
			ws, id := where[0], where[1]
			_, err := r.GetSpace(t.Context(), ws, id)
			notFound(t, "GetSpace", err)
			_, err = r.UpdateSpace(t.Context(), ws, &agentsv1.AgentFileSpace{Id: id, Name: "x"})
			notFound(t, "UpdateSpace", err)
			notFound(t, "DeleteSpace", r.DeleteSpace(t.Context(), ws, id))
			_, err = r.ListFiles(t.Context(), ws, id, "")
			notFound(t, "ListFiles", err)
			_, err = r.GetFile(t.Context(), ws, id, "/a")
			notFound(t, "GetFile", err)
			_, err = r.WriteFile(t.Context(), ws, id, "/a", "", "", nil)
			notFound(t, "WriteFile", err)
			notFound(t, "DeleteFile", r.DeleteFile(t.Context(), ws, id, "/a"))
		}
		notFound(t, "DeleteFile of a missing file", r.DeleteFile(t.Context(), "ws", "docs", "/b"))
		read(t, r, "ws", "docs", "/a", 0, "one")
	})

	t.Run("InvalidPaths", func(t *testing.T) {
		r := factory(t)
		space(t, r, "ws", "docs", "Docs")
		for _, p := range []string{"", "/", "a\x00b"} {
			if _, err := r.WriteFile(t.Context(), "ws", "docs", p, "", "", nil); !errors.Is(err, agentfile.ErrInvalidPath) {
				t.Errorf("WriteFile %q: %v, want ErrInvalidPath", p, err)
			}
		}
	})
}
