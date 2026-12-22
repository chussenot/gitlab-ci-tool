package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
	"github.com/chussenot/gitlab-ci-tool/internal/source/online"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// runLock is `lock [FILE]`: run the analysis up to include expansion, serve
// every external request from the lockfile, the template bundle or, with
// --allow-network, the network, and write .gitlab-ci-tool.lock and its store
// (the lockfile spec of add-inputs-includes-lockfile).
//
// Exit codes: 0 every request is locked; 1 a certain GitLab error stops
// include expansion before every request is known (an existing lockfile and
// its store are left as they are, but for entries no request can match); 2 a
// request stays unresolved (likewise; without a lockfile, what was resolved is
// written), the analysis is incomplete (earlier pins of requests not seen are
// kept), or --locked meets a stale lockfile (nothing at all is written: an
// error names each entry no request can match); 3 usage or internal error.
func runLock(inv *invocation) (int, error) {
	fs := newFlagSet("lock")
	c := &config{cmd: "lock"}
	c.register(fs)
	var allowNetwork, allowPrivate, insecureHTTP, update bool
	var tokenEnv string
	fs.BoolVar(&allowNetwork, "allow-network", false, "resolve through the network")
	fs.BoolVar(&allowPrivate, "allow-private-network", false, "allow non-public addresses")
	fs.BoolVar(&insecureHTTP, "insecure-http", false, "call the GitLab server over http://, on a local address")
	fs.BoolVar(&update, "update", false, "resolve every request again")
	fs.StringVar(&tokenEnv, "token-env", "GITLAB_TOKEN", "environment variable holding the GitLab token")
	pos, help, err := parse(fs, inv.args)
	if err != nil {
		return 0, err
	}
	if help {
		fmt.Fprint(inv.stdout, usageText)
		return 0, nil
	}
	switch {
	case c.offline && allowNetwork:
		return 0, briefUsagef("lock", "--offline and --allow-network conflict: one forbids the network, the other allows it")
	case insecureHTTP && (!allowNetwork || !allowPrivate):
		return 0, briefUsagef("lock", "--insecure-http needs --allow-network and --allow-private-network: it sends the token unencrypted, to a local address only")
	case tokenEnv == "":
		return 0, briefUsagef("lock", "--token-env: want the name of an environment variable")
	}
	format, err := c.checkFormat([]string{"text", "json"}, nil)
	if err != nil {
		return 0, err
	}
	now := inv.env.Now
	if now == nil {
		now = time.Now
	}
	var sess *lock.Session
	var dropped []string // the keys of the old entries no request can match
	c.newSource = func(lf *lock.File, ectx evalctx.Context, prof gitlabversion.Profile) lock.Source {
		var old *lock.File
		old, dropped = dropMasked(lf, inv.secrets.holds)
		sess = &lock.Session{Dir: c.dir, Old: old, Now: now, Keep: lf != nil && !update && c.stale(lf) == "", Masked: inv.secrets.holds}
		if allowNetwork {
			sess.Resolver = online.New(online.Options{ServerFQDN: ectx.ServerFQDN, Token: os.Getenv(tokenEnv),
				AllowPrivate: allowPrivate, InsecureHTTP: insecureHTTP, MaxBytes: prof.MaxYAMLSizeBytes, Transport: inv.env.Transport})
		}
		return sess
	}
	s, err := c.run(inv, pos, prov.StageIncluded)
	if err != nil {
		return 0, err
	}
	// report prints the outcome: now is the lockfile left on disk (nil: none).
	report := func(code int, now *lock.File, written bool, summary string) (int, error) {
		if format == "json" {
			data, err := json.MarshalIndent(newLockData(s.lockFile, now, dropped, sess.Errors(), code, written, summary), "", "  ")
			if err != nil {
				return 0, failf("lock: %v", err)
			}
			envelope(inv, s, "lock", data)
			return code, nil
		}
		emitDiagnostics(inv, s)
		if written {
			for _, k := range dropped {
				fmt.Fprintf(inv.stdout, "%s: dropped an entry no request can match: %s\n", lock.FileName, k)
			}
		}
		fmt.Fprintf(inv.stdout, "%s: %s\n", lock.FileName, summary)
		return code, nil
	}
	// keepOld is the outcome of a run that must not cost an existing pin: the
	// lockfile and store stay, but for the entries no request can match
	// (dropMasked), which are no pins and may hold a masked value.
	keepOld := func(code int, why string) (int, error) {
		if len(dropped) == 0 {
			if s.lockFile != nil {
				why += "; the existing entries and store objects are kept"
			}
			return report(code, s.lockFile, false, "not written: "+why)
		}
		f := *sess.Old
		f.Tool, f.GeneratedAt = version(inv), now().UTC().Format(time.RFC3339)
		kept := inv.secrets.scrubLock(&f)
		written, err := lock.Write(c.dir, kept, s.lockFile, nil)
		if err != nil {
			return 0, failf("writing %s: %v", lock.FileName, err)
		}
		return report(code, kept, written, why+"; the other entries and store objects are kept")
	}
	// --locked: a stale lockfile or template entry is an error, as for
	// check; lock writes nothing rather than resolve it again.
	refused := ""
	if c.locked {
		refused = c.stale(s.lockFile)
	}
	// The include stage reads templates from the bundle itself; their
	// entries record the bundle's digest for drift.
	for _, d := range s.res.Registry.Docs() {
		if d.Kind != source.KindTemplate {
			continue
		}
		req := lock.Template(d.Location)
		if e := s.lockFile.Entry(req.Key()); c.locked && refused == "" && e != nil && lock.TemplateStale(e) {
			refused = fmt.Sprintf("%s: the bundled template differs from the one locked (%s)", e.Key, e.Digest)
		}
		if _, _, err := sess.Get(inv.ctx, req); err != nil {
			s.res.Diags.Add(lockErrorDiag(err))
		}
	}
	if refused != "" {
		s.res.Diags.Add(diag.New(diag.SRCLockStaleRefused, prov.Path{}, nil).WithStage(prov.StageIncluded).
			WithMessagef("%s; run gitlab-ci-tool lock without --locked to resolve it again", refused))
		for _, k := range dropped {
			s.res.Diags.Add(diag.New(diag.SRCLockStaleRefused, prov.Path{}, nil).WithStage(prov.StageIncluded).
				WithMessagef("%s: no request can match this entry, which may hold a masked value, and --locked leaves it and its store object on disk; run gitlab-ci-tool lock without --locked to remove them", k))
		}
		return report(diag.ExitIncomplete, s.lockFile, false, "not written: stale under --locked")
	}
	certain, incomplete := false, false
	for _, d := range s.res.Diags.All() {
		if d.Stage > prov.StageIncluded {
			continue
		}
		certain = certain || d.Reported && d.Certain && d.IsError()
		incomplete = incomplete || d.Code.Info().Incomplete
	}
	// A recorded failure outcome is itself a certain GitLab error, and is
	// what lock is for: it only stops lock when no entry explains it.
	if certain && sess.Failures() == 0 {
		return keepOld(diag.ExitInvalid, "the configuration has an error")
	}
	// A request that could not be resolved again (no network, a transport
	// error) must not cost an existing pin: prune only after a run that
	// resolved every request.
	if n := sess.Unresolved(); n > 0 && s.lockFile != nil {
		return keepOld(diag.ExitIncomplete, fmt.Sprintf("%d requests could not be resolved", n))
	}
	code := diag.ExitValid
	if incomplete || sess.Unresolved() > 0 {
		code = diag.ExitIncomplete
	}
	f := inv.secrets.scrubLock(sess.File(lock.File{Tool: version(inv), GitLab: lock.GitLab{Version: gitlabversion.Current.Version,
		Edition: gitlabversion.Current.Edition, Commit: gitlabversion.Current.Commit},
		ContextDigest: c.contextDigest, GeneratedAt: now().UTC().Format(time.RFC3339)}, code != diag.ExitValid && sess.Keep))
	written, err := lock.Write(c.dir, f, s.lockFile, sess.Objects())
	if err != nil {
		return 0, failf("writing %s: %v", lock.FileName, err)
	}
	state := "unchanged"
	if written {
		state = "written"
	}
	return report(code, f, written, fmt.Sprintf("%d entries, %s", len(f.Entries), state))
}

// lockData is the data of lock --format json. The entry lists hold keys, in
// key order, and compare the lockfile found with the one left on disk.
type lockData struct {
	ExitCode int    `json:"exit_code"`
	Lockfile string `json:"lockfile"`
	Written  bool   `json:"written"`
	// Summary is the text format's last line, without the file name.
	Summary string   `json:"summary"`
	Added   []string `json:"added"`
	// Updated were resolved again, to something else.
	Updated []string `json:"updated"`
	Kept    []string `json:"kept"`
	// Pruned were used by no request; Dropped can match none (dropMasked).
	Pruned     []string         `json:"pruned"`
	Dropped    []string         `json:"dropped"`
	Unresolved []lockUnresolved `json:"unresolved"`
}

// lockUnresolved is a request that ended in an error: no entry records it.
type lockUnresolved struct {
	Key    string    `json:"key"`
	Code   diag.Code `json:"code"`
	Reason string    `json:"reason"`
}

func newLockData(old, now *lock.File, dropped []string, errs map[string]error, code int, written bool, summary string) lockData {
	d := lockData{ExitCode: code, Lockfile: lock.FileName, Written: written, Summary: summary, Added: []string{}, Updated: []string{},
		Kept: []string{}, Pruned: []string{}, Dropped: []string{}, Unresolved: []lockUnresolved{}}
	if now != nil {
		for _, e := range now.Entries {
			switch o := old.Entry(e.Key); {
			case o == nil:
				d.Added = append(d.Added, e.Key)
			case (&lock.File{Entries: []*lock.Entry{o}}).Equal(&lock.File{Entries: []*lock.Entry{e}}):
				d.Kept = append(d.Kept, e.Key)
			default:
				d.Updated = append(d.Updated, e.Key)
			}
		}
	}
	if old != nil {
		for _, e := range old.Entries {
			switch {
			case now.Entry(e.Key) != nil:
			case slices.Contains(dropped, e.Key):
				d.Dropped = append(d.Dropped, e.Key)
			default:
				d.Pruned = append(d.Pruned, e.Key)
			}
		}
	}
	for _, k := range sortedKeys(errs) {
		ld := lockErrorDiag(errs[k])
		d.Unresolved = append(d.Unresolved, lockUnresolved{Key: k, Code: ld.Code, Reason: strings.TrimPrefix(ld.Message, k+": ")})
	}
	return d
}

// maskedKey reports an entry whose key holds the MaskSecret form of a masked
// value, as an earlier build wrote it: no request can match it.
func maskedKey(e *lock.Entry) bool { return strings.Contains(e.Key, vars.MaskedString) }

// dropMasked returns f without the entries no request can match, those with
// a maskedKey and those that hold a masked value, and the keys dropped.
func dropMasked(f *lock.File, holds func(*lock.Entry) bool) (*lock.File, []string) {
	if f == nil {
		return nil, nil
	}
	c := *f
	c.Entries = nil
	var dropped []string
	for _, e := range f.Entries {
		if maskedKey(e) || holds(e) {
			dropped = append(dropped, e.Key)
		} else {
			c.Entries = append(c.Entries, e)
		}
	}
	return &c, dropped
}

// lockErrorDiag is the SRC diagnostic of a failed lock.Source Get.
func lockErrorDiag(err error) diag.Diagnostic {
	code := diag.SRCFetch
	var le *lock.Error
	if errors.As(err, &le) {
		code = le.Code()
	}
	return diag.New(code, prov.Path{}, nil).WithStage(prov.StageIncluded).WithMessage(err.Error())
}

func version(inv *invocation) string {
	if inv.env.Version == "" {
		return "dev"
	}
	return inv.env.Version
}
