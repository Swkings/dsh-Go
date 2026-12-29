package mobile

import "context"

// DocumentOpener downloads only into a private staging file. The caller
// supplies a display name and a writer, never a local source path.
type DocumentOpener func(context.Context, string, bool, func(string) error) error

type documentRequest struct {
	ctx  context.Context
	done chan bool
}

func documentOpener(cache func() string, show func(*documentRequest, string, bool) func()) DocumentOpener {
	return func(ctx context.Context, name string, chooser bool, write func(string) error) error {
		_, err := StageExport(cache(), name, write, func(path string) (bool, error) {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			r := &documentRequest{ctx: ctx, done: make(chan bool, 1)}
			cancel := show(r, path, chooser)
			select {
			case ok := <-r.done:
				if !ok {
					return false, errDialog
				}
				return true, nil
			case <-ctx.Done():
				cancel()
				// UIKit may still be reading. Keep the file and the picker
				// lock until the original controller reports dismissal.
				<-r.done
				return false, ctx.Err()
			}
		})
		return err
	}
}
