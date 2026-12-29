package postgres

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"butterfly.orx.me/core/log"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/ent"
	"go.orx.me/apps/butter/internal/ent/schema"
	entblob "go.orx.me/apps/butter/internal/ent/sessionblob"
	"go.orx.me/apps/butter/internal/objectstore"
)

// Binary parts of an event, such as images, are kept in the object store. The
// two stores share no transaction, so adk_blobs tracks every object:
//
//	before the upload    a row that expires after uploadGrace
//	with the event       the row stops expiring
//	with the deletion    the row expires at once
//
// The cleanup task deletes the objects of expired rows, then the rows. Whatever
// step a process dies at, an object without an event is therefore deleted.
const (
	// inlineLimit is the largest binary part kept in the event itself.
	inlineLimit = 16 << 10
	// uploadGrace is how long storing an event may take after its upload began.
	uploadGrace = time.Hour
	// transfers is how many objects one call moves at a time.
	transfers = 4
	// cacheBytes bounds the objects kept in memory. A turn loads its session
	// several times over.
	cacheBytes = 64 << 20
)

// unavailable stands in for a part whose object is gone.
const unavailable = "[attachment no longer available]"

type blob struct {
	ref      schema.BlobRef
	mimeType string
	data     []byte
}

// detachBlobs returns evt as it is stored, without its large binary parts, and
// those parts. It does not change evt.
func detachBlobs(evt *session.Event) (*session.Event, []blob) {
	if evt.Content == nil {
		return evt, nil
	}
	var blobs []blob
	parts := slices.Clone(evt.Content.Parts)
	for i, part := range parts {
		if part == nil {
			continue
		}
		if d := part.InlineData; d != nil && len(d.Data) > inlineLimit {
			blobs = append(blobs, blob{schema.BlobRef{ID: uuid.NewString(), Part: i}, d.MIMEType, d.Data})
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
			if rp == nil || rp.InlineData == nil || len(rp.InlineData.Data) <= inlineLimit {
				continue
			}
			if response == nil {
				response = slices.Clone(part.FunctionResponse.Parts)
			}
			blobs = append(blobs, blob{schema.BlobRef{ID: uuid.NewString(), Part: i, ResponsePart: &j}, rp.InlineData.MIMEType, rp.InlineData.Data})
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
	if len(blobs) == 0 {
		return evt, nil
	}
	stored, content := *evt, *evt.Content
	content.Parts = parts
	stored.Content = &content
	return &stored, blobs
}

// attachBlobs puts the data back into a loaded event. nil data means the object
// is gone.
func attachBlobs(evt *session.Event, refs []schema.BlobRef, data map[string][]byte) error {
	for _, ref := range refs {
		if evt.Content == nil || ref.Part >= len(evt.Content.Parts) {
			return fmt.Errorf("blob %s belongs to part %d, which does not exist", ref.ID, ref.Part)
		}
		part := evt.Content.Parts[ref.Part]
		if ref.ResponsePart == nil {
			if data[ref.ID] == nil {
				evt.Content.Parts[ref.Part] = &genai.Part{Text: unavailable}
			} else if part.InlineData != nil {
				part.InlineData.Data = data[ref.ID]
			}
			continue
		}
		if part.FunctionResponse == nil || *ref.ResponsePart >= len(part.FunctionResponse.Parts) {
			return fmt.Errorf("blob %s belongs to function response part %d/%d, which does not exist", ref.ID, ref.Part, *ref.ResponsePart)
		}
		if data[ref.ID] == nil {
			part.FunctionResponse.Parts[*ref.ResponsePart] = nil
		} else if rp := part.FunctionResponse.Parts[*ref.ResponsePart]; rp.InlineData != nil {
			rp.InlineData.Data = data[ref.ID]
		}
	}
	for _, ref := range refs {
		if ref.ResponsePart != nil {
			r := evt.Content.Parts[ref.Part].FunctionResponse
			r.Parts = slices.DeleteFunc(r.Parts, func(p *genai.FunctionResponsePart) bool { return p == nil })
		}
	}
	return nil
}

// upload stores the blobs of an event about to be appended.
func (s *Store) upload(ctx context.Context, k key, blobs []blob) error {
	rows := make([]*ent.SessionBlobCreate, 0, len(blobs))
	for _, b := range blobs {
		rows = append(rows, s.client.SessionBlob.Create().
			SetID(b.ref.ID).SetWorkspaceID(k.workspaceID).SetAppName(k.appName).SetSessionID(k.sessionID).SetSize(len(b.data)).
			SetDeleteAfter(time.Now().Add(uploadGrace)))
	}
	if err := s.client.SessionBlob.CreateBulk(rows...).Exec(ctx); err != nil {
		return fmt.Errorf("registering attachments: %w", err)
	}
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(transfers)
	for _, b := range blobs {
		g.Go(func() error {
			if err := s.objects.Put(ctx, b.ref.ID, b.mimeType, b.data); err != nil {
				return fmt.Errorf("storing an attachment: %w", err)
			}
			s.cache.put(b.ref.ID, b.data)
			return nil
		})
	}
	return g.Wait()
}

// claim keeps uploaded blobs, in the transaction that stores their event.
func claim(ctx context.Context, tx *ent.Tx, blobs []blob) error {
	ids := make([]string, 0, len(blobs))
	for _, b := range blobs {
		ids = append(ids, b.ref.ID)
	}
	n, err := tx.SessionBlob.Update().Where(entblob.IDIn(ids...)).ClearDeleteAfter().Save(ctx)
	if err != nil {
		return err
	}
	if n != len(ids) {
		return errors.New("its attachments were cleaned up: storing the event took too long")
	}
	return nil
}

// download fetches the objects refs name. One that is gone has no entry; any
// other failure is an error, so a passing outage does not look like missing
// images.
func (s *Store) download(ctx context.Context, refs []schema.BlobRef) (map[string][]byte, error) {
	var mu sync.Mutex
	data := make(map[string][]byte, len(refs))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(transfers)
	for _, ref := range refs {
		if cached, ok := s.cache.get(ref.ID); ok {
			mu.Lock()
			data[ref.ID] = cached
			mu.Unlock()
			continue
		}
		g.Go(func() error {
			got, err := s.objects.Get(gctx, ref.ID)
			if errors.Is(err, objectstore.ErrNotFound) {
				log.FromContext(ctx).Error("a session attachment is missing from the object store", "blob_id", ref.ID)
				return nil
			}
			if err != nil {
				return err
			}
			s.cache.put(ref.ID, got)
			mu.Lock()
			data[ref.ID] = got
			mu.Unlock()
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("loading attachments: %w", err)
	}
	return data, nil
}

// blobCache keeps the most recently used objects, up to a number of bytes. An
// object never changes, so an entry is never stale. Entries are shared and must
// not be modified.
type blobCache struct {
	mu    sync.Mutex
	max   int
	size  int
	order *list.List // of cached, most recent first
	byID  map[string]*list.Element
}

type cached struct {
	id   string
	data []byte
}

func newBlobCache(limit int) *blobCache {
	return &blobCache{max: limit, order: list.New(), byID: map[string]*list.Element{}}
}

func (c *blobCache) get(id string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.byID[id]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(e)
	return e.Value.(cached).data, true
}

func (c *blobCache) put(id string, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.byID[id]; ok || len(data) > c.max {
		return
	}
	c.byID[id] = c.order.PushFront(cached{id, data})
	c.size += len(data)
	for c.size > c.max {
		oldest := c.order.Back()
		entry := c.order.Remove(oldest).(cached)
		delete(c.byID, entry.id)
		c.size -= len(entry.data)
	}
}
