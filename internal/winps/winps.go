// Package winps runs Windows PowerShell scripts for the few things Windows
// only exposes there (Store apps, Defender, Plug and Play drivers). The
// scripts are fixed text written in ATLAS; nothing the user types is put
// into them except values passed through Quote.
package winps

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// prelude makes the output UTF-8 and quiet.
const prelude = "$ProgressPreference='SilentlyContinue';[Console]::OutputEncoding=[Text.Encoding]::UTF8;"

// Run runs script and returns its standard output.
func Run(ctx context.Context, script string) ([]byte, error) {
	path, err := exec.LookPath("powershell.exe")
	if err != nil {
		return nil, errors.New("Windows PowerShell isn't available")
	}
	cmd := exec.CommandContext(ctx, path, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", prelude+script)
	cmd.WaitDelay = 2 * time.Second
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return out.Bytes(), ctx.Err()
		}
		msg := strings.TrimSpace(errb.String())
		if i := strings.IndexByte(msg, '\n'); i > 0 {
			msg = strings.TrimSpace(msg[:i])
		}
		if msg == "" {
			msg = err.Error()
		}
		return out.Bytes(), fmt.Errorf("PowerShell: %s", msg)
	}
	return out.Bytes(), nil
}

// JSON runs script, which must print JSON, and decodes it into v.
func JSON(ctx context.Context, script string, v any) error {
	out, err := Run(ctx, script)
	if err != nil {
		return err
	}
	out = bytes.TrimSpace(bytes.TrimPrefix(out, []byte("\xef\xbb\xbf")))
	if len(out) == 0 {
		return nil
	}
	return json.Unmarshal(out, v)
}

// Quote makes s a single-quoted PowerShell string.
func Quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// Open opens a URI or file with its default handler (ms-settings: pages,
// devmgmt.msc, a folder…). It changes nothing.
func Open(target string) error {
	cmd := exec.Command("explorer.exe", target)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // explorer exits 1 even when it worked
	return nil
}

// Lines runs script and calls line for each line it prints, as it prints
// it (for long jobs that report progress).
func Lines(ctx context.Context, script string, line func(string)) error {
	path, err := exec.LookPath("powershell.exe")
	if err != nil {
		return errors.New("Windows PowerShell isn't available")
	}
	cmd := exec.CommandContext(ctx, path, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", prelude+script)
	cmd.WaitDelay = 2 * time.Second
	var errb bytes.Buffer
	cmd.Stderr = &errb
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line(strings.TrimPrefix(sc.Text(), "\ufeff"))
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := strings.TrimSpace(errb.String())
		if i := strings.IndexByte(msg, '\n'); i > 0 {
			msg = strings.TrimSpace(msg[:i])
		}
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("PowerShell: %s", msg)
	}
	return nil
}
