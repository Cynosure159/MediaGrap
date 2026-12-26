package library

import (
	"context"
	"io/fs"
)

type directorySnapshotResult struct {
	snapshot directorySnapshot
	err      error
}

// directorySnapshotCache is scoped to one catalog/detail request. It keeps a
// directory listing shared by sidecar attribution and artwork discovery while
// allowing the next request to observe external filesystem changes.
type directorySnapshotCache struct {
	ctx     context.Context
	readDir func(string) ([]fs.DirEntry, error)
	results map[string]directorySnapshotResult
}

func newDirectorySnapshotCache(ctx context.Context, readDir func(string) ([]fs.DirEntry, error)) *directorySnapshotCache {
	return &directorySnapshotCache{ctx: ctx, readDir: readDir, results: make(map[string]directorySnapshotResult)}
}

func (c *directorySnapshotCache) snapshot(path string) (directorySnapshot, error) {
	if result, ok := c.results[path]; ok {
		return result.snapshot, result.err
	}
	if err := c.ctx.Err(); err != nil {
		return directorySnapshot{}, err
	}
	entries, err := c.readDir(path)
	if err != nil {
		c.results[path] = directorySnapshotResult{err: err}
		return directorySnapshot{}, err
	}
	result := directorySnapshotResult{snapshot: newDirectorySnapshot(entries)}
	c.results[path] = result
	return result.snapshot, nil
}
