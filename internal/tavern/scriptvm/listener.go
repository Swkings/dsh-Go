package scriptvm

import "context"

// Listener keeps just one guest heap. Its entry point takes fresh snapshots,
// never button names, calls from guest code or a host event subscription.
type Listener struct {
	vm Panel
}

func (l *Listener) Close() { l.vm.Close() }

func StartListener(ctx context.Context, in Input) (*Listener, Result, error) {
	l := new(Listener)
	out, err := l.dispatch(ctx, in, true)
	if err != nil {
		return nil, Result{}, err
	}
	return l, out, nil
}

func (l *Listener) Dispatch(ctx context.Context, in Input) (Result, error) {
	return l.dispatch(ctx, in, false)
}

func (l *Listener) dispatch(ctx context.Context, in Input, start bool) (Result, error) {
	if in.MessageReceived == in.MessageSent || in.Button != "" || !start && l.vm.module == nil {
		l.Close()
		return Result{}, errFailed
	}
	var source, snapshot string
	var err error
	if start {
		source, err = scriptSource(in, nil, true)
	} else {
		snapshot, err = scriptData(in, nil, true)
	}
	if err != nil {
		l.Close()
		return Result{}, err
	}
	result, err := l.vm.invoke(ctx, source, snapshot, true)
	if in.MessageSent && err == errNoListener {
		return Result{}, errNoSentListener
	}
	return result, err
}
