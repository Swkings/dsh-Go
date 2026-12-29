package tavern

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"
)

type directorJob struct {
	memoryRevision uint64
	ctx            context.Context
	cancel         context.CancelFunc
	done           chan struct{}
	err            error
	cardID         string
	source         int
	hash           string
	packHash       [32]byte
	input          directorInput
	model          Channel
}

// A queue belongs to one chat. A cancelled queue cannot publish into a
// reimport at the same path, even if the model ignores cancellation.
func (l *Library) stopDirector(path string) {
	for _, job := range l.directors[path] {
		job.cancel()
	}
	delete(l.directors, path)
}

func (l *Library) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	l.clearScriptContext()
	for path := range l.directors {
		l.stopDirector(path)
	}
}

func (l *Library) enqueueDirector(ctx context.Context, path, cardID string, t tree, model Channel) (*directorJob, error) {
	if l.closed {
		return nil, context.Canceled
	}
	queue := l.directors[path]
	if len(queue) >= 32 {
		return nil, errShelfBusy
	}
	leaf := t.leaf()
	input, hash, err := l.directorSource(path, t, leaf)
	if err != nil {
		return nil, err
	}
	packHash := input.packs.digest()
	input.packs = nil
	ctx, cancel := context.WithCancel(ctx)
	job := &directorJob{
		ctx: ctx, cancel: cancel, done: make(chan struct{}),
		cardID: cardID, source: leaf, hash: hash, packHash: packHash, input: input, model: model,
	}
	if l.directors == nil {
		l.directors = make(map[string][]*directorJob)
	}
	l.directors[path] = append(queue, job)
	if len(queue) == 0 {
		go l.executeDirector(path, job)
	}
	return job, nil
}

func (l *Library) prepareDirector(path string, job *directorJob) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := job.ctx.Err(); err != nil {
		return err
	}
	t, err := readTree(path)
	if err != nil {
		return err
	}
	// Never send an obsolete capture after an edit, a deletion or a branch change.
	packs, eligible := l.eligibleDirector(path, t, t.leaf(), &directorPlan{Source: job.source, Hash: job.hash})
	if !eligible {
		return context.Canceled
	}
	_, books, err := l.loadBooks(job.cardID, t, false)
	if err != nil {
		return err
	}
	strategy := defaultWorldSettings().Strategy
	if cfg := t[0].WorldConfig; cfg != nil {
		strategy = cfg.Settings.Strategy
	}
	bound, err := packs.books(l)
	if err != nil {
		return err
	}
	books, err = mergePackBooks(books, bound)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	books = t[0].Memories.withBook(books, now)
	books = t.withRemembered(books, job.source, now)
	job.memoryRevision = t[0].Memories.revision()
	job.input.Catalog = directorCatalog(books, strategy)
	record, err := readDirector(path)
	if err != nil {
		return err
	}
	if _, ok := l.eligibleDirector(path, t, job.source, record.Latest); ok {
		job.input.Previous = record.Latest.Output.Notes
	}
	return nil
}

func (l *Library) executeDirector(path string, job *directorJob) {
	defer close(job.done)
	defer job.cancel()
	var output *DirectOutput
	err := l.prepareDirector(path, job)
	if err == nil {
		output, err = job.model.direct(job.ctx, job.input, job.input.Persona.Name)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	queue := l.directors[path]
	if len(queue) == 0 || queue[0] != job {
		job.err = context.Canceled
		return
	}
	if len(queue) == 1 {
		delete(l.directors, path)
	} else {
		l.directors[path] = queue[1:]
		go l.executeDirector(path, queue[1])
	}
	if job.ctx.Err() != nil || errors.Is(err, context.Canceled) {
		job.err = context.Canceled
		return
	}
	current, check := l.directorPacks(path)
	if check != nil {
		job.err = check
		return
	}
	if current.digest() != job.packHash {
		job.err = context.Canceled
		return
	}
	var plan *directorPlan
	if err == nil {
		plan = &directorPlan{
			ID: rand.Text(), Source: job.source, Hash: job.hash, UpdatedAt: time.Now().UnixMilli(),
			Output: output, Allowed: directorAllowed(output, job.input.Catalog), MemoryRevision: job.memoryRevision,
		}
		plan.EventDigest = plan.eventDigest(job.input.registry)
	}
	job.err = l.publishDirector(path, job.source, plan, err)
}

// A failed helper neither invalidates a prior plan nor changes the result
// of the already committed main reply. Never persist provider error text.
func (l *Library) publishDirector(path string, source int, plan *directorPlan, failure error) (result error) {
	// Report a failed background save on the next panel read, even when
	// the previous, valid plan is still readable.
	defer func() {
		if result == nil {
			delete(l.directorSaveErrors, path)
			return
		}
		if l.directorSaveErrors == nil {
			l.directorSaveErrors = map[string]bool{}
		}
		l.directorSaveErrors[path] = true
	}()
	record, err := readDirector(path)
	if err != nil {
		return err
	}
	if failure == nil {
		record.Latest = plan
		record.Failure = ""
		record.Runs = append(record.Runs, AgentRun{Kind: "director.success", At: plan.UpdatedAt, Node: source, Committed: true})
	} else {
		record.Runs = append(record.Runs, AgentRun{Kind: "director.failure", At: time.Now().UnixMilli(), Node: source, Issues: 1})
		record.Failure = "tavern/director-failed"
		if strings.HasPrefix(failure.Error(), "tavern/") {
			record.Failure = failure.Error()
		}
	}
	if save(path+".director", encoded(record)) != nil {
		return errShelfStorage
	}
	return nil
}
