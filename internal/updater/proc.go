package updater

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// Command runs a program and returns its exit code and output.
type Command func(ctx context.Context, name string, args ...string) (int, string, error)

// Streamer runs a program and hands over its output in pieces split on \r
// and \n (winget draws its bars with \r).
type Streamer func(ctx context.Context, onText func(string), name string, args ...string) (int, string, error)

var splitRE = regexp.MustCompile(`[\r\n]`)

// execCommand runs a program with no window and waits for it.
func execCommand(ctx context.Context, name string, args ...string) (int, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	hide(cmd)
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), string(out), nil
	}
	if err != nil {
		return -1, string(out), err
	}
	return 0, string(out), nil
}

// execStream is StellarHub's _stream: the command's end, not the end of
// its output, ends the wait, because an installer winget starts can leave
// a process running that holds the output open. Cancelling kills the
// command and what it started.
func execStream(ctx context.Context, onText func(string), name string, args ...string) (int, string, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return -1, "", err
	}
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = w, w, nil
	hide(cmd)
	if err := cmd.Start(); err != nil {
		r.Close()
		w.Close()
		return -1, "", err
	}
	w.Close()
	chunks := make(chan []byte, 64)
	go func() {
		defer close(chunks)
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				chunks <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				return
			}
		}
	}()
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	var out []string
	pending := ""
	feed := func(b []byte) {
		pending += string(b)
		parts := splitRE.Split(pending, -1)
		pending = parts[len(parts)-1]
		for _, s := range parts[:len(parts)-1] {
			out = append(out, s)
			if onText != nil && strings.TrimSpace(s) != "" {
				onText(s)
			}
		}
	}
	var ended <-chan time.Time
	var werr error
	done := false
	cancelled := false
loop:
	for {
		select {
		case <-ctx.Done():
			killTree(cmd)
			cancelled = true
			break loop
		case b, ok := <-chunks:
			if !ok {
				break loop
			}
			feed(b)
		case werr = <-exited:
			done = true
			exited = nil
			ended = time.After(1500 * time.Millisecond)
		case <-ended:
			break loop // the command is over; someone else holds its output open
		}
	}
	r.Close()
	if pending != "" {
		out = append(out, pending)
		if onText != nil && strings.TrimSpace(pending) != "" {
			onText(pending)
		}
	}
	if !done {
		select {
		case werr = <-exited:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
		}
	}
	text := strings.Join(out, "\n")
	if cancelled {
		return -1, text, ctx.Err()
	}
	var ee *exec.ExitError
	if errors.As(werr, &ee) {
		return ee.ExitCode(), text, nil
	}
	if werr != nil {
		return -1, text, werr
	}
	return 0, text, nil
}
