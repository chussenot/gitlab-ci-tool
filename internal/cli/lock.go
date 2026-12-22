package cli

import (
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
// include expansion before every request is known (nothing is written); 2 a
// request stays unresolved (an existing lockfile and its store are left as
// they are, but for entries no request can match; without one, what was resolved is written), the analysis is
// incomplete (earlier pins of requests not seen are kept), or --locked meets
// a stale lockfile (nothing is written); 3 usage or internal error.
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
	if _, err := c.checkFormat([]string{"text"}, nil); err != nil {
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
		emitDiagnostics(inv, s)
		fmt.Fprintf(inv.stdout, "%s: not written: stale under --locked\n", lock.FileName)
		return diag.ExitIncomplete, nil
	}
	emitDiagnostics(inv, s)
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
		fmt.Fprintf(inv.stdout, "%s: not written: the configuration has an error\n", lock.FileName)
		return diag.ExitInvalid, nil
	}
	// A request that could not be resolved again (no network, a transport
	// error) must not cost an existing pin: prune only after a run that
	// resolved every request. An entry whose key an earlier build masked is no
	// pin: it goes, and nothing else does.
	if n := sess.Unresolved(); n > 0 && s.lockFile != nil {
		if slices.ContainsFunc(s.lockFile.Entries, maskedKey) {
			f := *sess.Old
			f.Tool, f.GeneratedAt = version(inv), now().UTC().Format(time.RFC3339)
			if _, err := lock.Write(c.dir, inv.secrets.scrubLock(&f), s.lockFile, nil); err != nil {
				return 0, failf("writing %s: %v", lock.FileName, err)
			}
			printDropped(inv, dropped)
			fmt.Fprintf(inv.stdout, "%s: %d requests could not be resolved; the other entries and store objects are kept\n", lock.FileName, n)
			return diag.ExitIncomplete, nil
		}
		fmt.Fprintf(inv.stdout, "%s: not written: %d requests could not be resolved; the existing entries and store objects are kept\n", lock.FileName, n)
		return diag.ExitIncomplete, nil
	}
	code := diag.ExitValid
	if incomplete || sess.Unresolved() > 0 {
		code = diag.ExitIncomplete
	}
	f := sess.File(lock.File{Tool: version(inv), GitLab: lock.GitLab{Version: gitlabversion.Current.Version,
		Edition: gitlabversion.Current.Edition, Commit: gitlabversion.Current.Commit},
		ContextDigest: c.contextDigest, GeneratedAt: now().UTC().Format(time.RFC3339)}, code != diag.ExitValid && sess.Keep)
	written, err := lock.Write(c.dir, inv.secrets.scrubLock(f), s.lockFile, sess.Objects())
	if err != nil {
		return 0, failf("writing %s: %v", lock.FileName, err)
	}
	printDropped(inv, dropped)
	state := "unchanged"
	if written {
		state = "written"
	}
	fmt.Fprintf(inv.stdout, "%s: %d entries, %s\n", lock.FileName, len(f.Entries), state)
	return code, nil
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

func printDropped(inv *invocation, keys []string) {
	for _, k := range keys {
		fmt.Fprintf(inv.stdout, "%s: dropped an entry no request can match: %s\n", lock.FileName, k)
	}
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
