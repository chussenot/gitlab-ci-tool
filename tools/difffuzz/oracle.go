package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// recording is what the oracle made of one input: the archive with GitLab's
// answer in it, or why there is none and where that was raised.
type recording struct {
	archive string
	refused string
	frame   string // <file>:<line>, of GitLab's checkout or under tools/oracle; "" when unknown
}

// oracle records a batch of archives in one process.
type oracle struct {
	command []string // record --this-ruby <dir> is added
	dir     string   // the batch's directory, inside the working directory: a container mounts it
	timeout time.Duration
}

// The oracle's line about a case it could not answer, and about one it recorded.
var (
	refusal  = regexp.MustCompile(`^error +(.+?\.txtar)(?: \((\S+:[0-9]+)\))?: (.*)$`)
	recorded = regexp.MustCompile(`^\S+ +(?:valid|invalid) +[0-9]+ ms +(.+\.txtar)$`)
)

// record gives the recordings of the archives, in their order. An archive that
// ends the oracle's process (a stack overflow, a hang) is refused, and those
// after it are recorded by another process.
func (o oracle) record(archives []string) ([]recording, error) {
	out := make([]recording, len(archives))
	silent := 0 // processes in a row that said nothing of any archive
	for from := 0; from < len(archives); {
		if err := os.RemoveAll(o.dir); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(o.dir, 0o755); err != nil {
			return nil, err
		}
		file := func(i int) string { return filepath.Join(o.dir, fmt.Sprintf("%06d.txtar", i)) }
		for i := from; i < len(archives); i++ {
			if err := os.WriteFile(file(i), []byte(archives[i]), 0o644); err != nil {
				return nil, err
			}
		}
		log, started, runErr := o.run()
		if !started {
			return nil, runErr
		}
		refused, named := map[string]recording{}, map[string]bool{}
		for line := range strings.SplitSeq(log, "\n") {
			if m := refusal.FindStringSubmatch(line); m != nil {
				refused[filepath.Base(m[1])] = recording{refused: m[3], frame: m[2]}
			} else if m := recorded.FindStringSubmatch(line); m != nil {
				named[filepath.Base(m[1])] = true
			}
		}
		next := len(archives)
		for i := from; i < len(archives); i++ {
			name := filepath.Base(file(i))
			if why, ok := refused[name]; ok {
				out[i] = why
				continue
			}
			if !named[name] {
				if runErr == nil {
					return nil, fmt.Errorf("the oracle says nothing about %s and exits 0:\n%s", name, log)
				}
				out[i].refused = "the oracle's process ended: " + lastLine(log, runErr)
				next = i + 1
				break
			}
			data, err := os.ReadFile(file(i))
			if err != nil {
				return nil, err
			}
			out[i].archive = string(data)
		}
		// One silent process is a crash on its first input; three in a row are an
		// oracle that is not set up.
		if silent++; len(named)+len(refused) > 0 {
			silent = 0
		} else if silent == 3 {
			return nil, fmt.Errorf("the oracle records nothing (%w):\n%s", runErr, log)
		}
		from = next
	}
	return out, os.RemoveAll(o.dir)
}

func (o oracle) run() (log string, started bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), o.timeout)
	defer cancel()
	args := append(append([]string{}, o.command[1:]...), "record", "--this-ruby", filepath.ToSlash(o.dir))
	cmd := exec.CommandContext(ctx, o.command[0], args...)
	cmd.WaitDelay = 5 * time.Second
	b, err := cmd.CombinedOutput()
	return string(b), cmd.ProcessState != nil, err
}

func lastLine(log string, err error) string {
	for _, l := range strings.Split(log, "\n") {
		if strings.Contains(l, "Error") || strings.Contains(l, "stack level") {
			return strings.TrimSpace(l)
		}
	}
	return err.Error()
}
