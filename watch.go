package gviper

import (
	"context"
	"path/filepath"

	"github.com/ace-zhaoy/errors"
	"github.com/fsnotify/fsnotify"
)

type fileWatch struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Watch starts monitoring the registered files. Calling it again only starts
// watchers for files that are not already being watched.
func (c *Config) Watch() {
	for _, cp := range c.registered() {
		if err := c.startWatch(cp); err != nil {
			c.notify(cp.configName, errors.Wrap(err, "watch config [%s] failed", cp.configName))
		}
	}
}

func (c *Config) startWatch(cp *configParam) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if cp.watch != nil {
		return nil
	}
	filename, err := filepath.Abs(cp.configFile)
	if err != nil {
		return err
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	if err := w.Add(filepath.Dir(filename)); err != nil {
		w.Close()
		return err
	}
	// A symlink switch in the directory can change the configuration without
	// producing an event for the registered filename itself.
	target, _ := filepath.EvalSymlinks(filename)
	ctx, cancel := context.WithCancel(context.Background())
	state := &fileWatch{cancel: cancel, done: make(chan struct{})}
	cp.watch = state
	go func() {
		defer func() {
			cancel()
			w.Close()
			c.mu.Lock()
			cp.watch = nil
			close(state.done)
			c.mu.Unlock()
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case err, ok := <-w.Errors:
				if !ok {
					return
				}
				c.notify(cp.configName, errors.Wrap(err, "watch config [%s] failed", cp.configName))
			case e, ok := <-w.Events:
				if !ok {
					return
				}
				resolved, err := filepath.EvalSymlinks(filename)
				retargeted := err == nil && resolved != target
				if err == nil {
					target = resolved
				}
				if !retargeted && (e.Name != filename && e.Name != target ||
					e.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Remove|fsnotify.Rename) == 0) {
					continue
				}
				if err := c.load(cp, filename); err != nil {
					c.notify(cp.configName, err)
				}
			}
		}
	}()
	return nil
}

// StopWatching releases the watchers and waits for in-flight callbacks.
// Call it outside listeners and notifications.
func (c *Config) StopWatching() {
	c.mu.RLock()
	var watches []*fileWatch
	for _, cp := range c.configs {
		if w := cp.watch; w != nil {
			w.cancel()
			watches = append(watches, w)
		}
	}
	c.mu.RUnlock()
	for _, w := range watches {
		<-w.done
	}
}
